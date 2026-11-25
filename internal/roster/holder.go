package roster

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

const (
	// AdminsContext signs roster versions.
	AdminsContext = "incentru-admins:v1"
	// ApprovalContext signs approvals of a member's device.
	ApprovalContext = "incentru-device-approval:v1"
	// DevicePrefix starts the id of a person's device.
	DevicePrefix = "device-"
	// RecoveryPrefix starts the id of a recovery kit.
	RecoveryPrefix = "recovery-"
)

var (
	idRE     = regexp.MustCompile(`^(device|recovery)-[0-9a-f]{32}$`)
	base64RE = regexp.MustCompile(`^[A-Za-z0-9+/]*={0,2}$`)
	// spkiPrefix is the DER of an uncompressed P-256 SubjectPublicKeyInfo up to the point.
	spkiPrefix, _ = hex.DecodeString("3059301306072a8648ce3d020106082a8648ce3d030107034200")
)

// Base64 decodes standard, padded base64 as the console does: it refuses the line breaks and
// other bytes encoding/base64 skips.
func Base64(s string) ([]byte, error) {
	if !base64RE.MatchString(s) || len(s)%4 != 0 {
		return nil, errors.New("not standard base64")
	}
	return base64.StdEncoding.DecodeString(s)
}

// spki decodes a base64 key that must be an uncompressed P-256 SubjectPublicKeyInfo.
func spki(b64, which string) ([]byte, error) {
	der, err := Base64(b64)
	if err != nil {
		return nil, fmt.Errorf("the %s key is not base64", which)
	}
	if len(der) != 91 || !bytes.Equal(der[:26], spkiPrefix) || der[26] != 4 {
		return nil, fmt.Errorf("the %s key is not an uncompressed P-256 SPKI", which)
	}
	return der, nil
}

// holderFingerprint is the first 32 hex of SHA-256(encryption SPKI ‖ signing SPKI).
func holderFingerprint(encryption, signing []byte) string {
	h := sha256.New()
	h.Write(encryption)
	h.Write(signing)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// checkHolder checks a holder's id against its keys and that both keys are points on P-256. It
// returns the two keys' DER.
func checkHolder(id, encryptionKey, signingKey string) (enc, sig []byte, err error) {
	if !idRE.MatchString(id) {
		return nil, nil, fmt.Errorf("%q is not a holder id", id)
	}
	prefix := RecoveryPrefix
	if strings.HasPrefix(id, DevicePrefix) {
		prefix = DevicePrefix
	}
	if enc, err = spki(encryptionKey, "encryption"); err != nil {
		return nil, nil, err
	}
	if sig, err = spki(signingKey, "signing"); err != nil {
		return nil, nil, err
	}
	if prefix+holderFingerprint(enc, sig) != id {
		return nil, nil, fmt.Errorf("%s doesn't match its keys", id)
	}
	if _, err := ecdh.P256().NewPublicKey(enc[26:]); err != nil {
		return nil, nil, fmt.Errorf("a key of %s isn't a point on P-256", id)
	}
	if _, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), sig[26:]); err != nil {
		return nil, nil, fmt.Errorf("a key of %s isn't a point on P-256", id)
	}
	return enc, sig, nil
}

// signedMessage is what a signature covers: context ‖ "\n" ‖ statement.
func signedMessage(context string, statement []byte) []byte {
	out := make([]byte, 0, len(context)+1+len(statement))
	out = append(out, context...)
	out = append(out, '\n')
	return append(out, statement...)
}

// verifySignature checks a raw r‖s ECDSA P-256 / SHA-256 signature. signingKey is a holder's
// checked SPKI DER. High s is accepted, as WebCrypto does.
func verifySignature(signingKey []byte, context string, statement, signature []byte) bool {
	if len(signature) != 64 || len(signingKey) != 91 {
		return false
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), signingKey[26:])
	if err != nil {
		return false
	}
	r := new(big.Int).SetBytes(signature[:32])
	s := new(big.Int).SetBytes(signature[32:])
	digest := sha256.Sum256(signedMessage(context, statement))
	return ecdsa.Verify(pub, digest[:], r, s)
}
