package roster

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/strictjson"
)

// SetupKeyContext signs an administrator's statement about a setup key they made in the
// console: whoever enrols with that key is admitted to the org key.
const SetupKeyContext = "incentru-setup-key:v1"

// maxKeyID is the longest setup key id, as the setup key itself allows.
const maxKeyID = 128

// SetupKey is a setup key an administrator signed for. The console made its secret and kept
// it, so a node that proves it holds the secret (its enrolment proof verifies with PublicKey)
// is one the administrator admitted.
type SetupKey struct {
	ID        string
	Org       string
	PublicKey ed25519.PublicKey
	// Tags are the tags the key gives a node; Locks the locks it adds, as the setup key's JSON
	// ("{}" for none).
	Tags  []string
	Locks json.RawMessage
	// Expires is when the key stops admitting nodes; zero when it never does.
	Expires time.Time
}

// VerifySetupKey verifies an administrator's setup key statement against head and returns the
// key. The signer must be an administrator device of head, so a removed administrator's setup
// keys stop counting. Callers pass the current head every time and check Expires themselves.
func (head *Version) VerifySetupKey(statement []byte, signer string, signature []byte) (SetupKey, error) {
	if !strings.HasPrefix(signer, DevicePrefix) {
		return SetupKey{}, errors.New("only an administrator's device signs a setup key")
	}
	h, ok := head.holder(signer)
	if !ok {
		return SetupKey{}, fmt.Errorf("%s isn't an administrator any more", signer)
	}
	if !verifySignature(h.SigningKey, SetupKeyContext, statement, signature) {
		return SetupKey{}, errors.New("the setup key's signature doesn't verify")
	}
	k, err := parseSetupKey(statement)
	if err != nil {
		return SetupKey{}, err
	}
	if k.Org != head.Org {
		return SetupKey{}, errors.New("the setup key is for another organisation")
	}
	return k, nil
}

// parseSetupKey reads {"v":1,"org","key_id","public_key","tags":[…],"locks":{…},"created_at",
// "expires_at"?}. public_key is the 32-byte Ed25519 key in standard base64; expires_at, when
// present, is an RFC 3339 time.
func parseSetupKey(statement []byte) (SetupKey, error) {
	const what = "setup key"
	if len(statement) > MaxStatement {
		return SetupKey{}, errors.New("the setup key is too large")
	}
	o, err := strictjson.Parse(statement, what)
	if err != nil {
		return SetupKey{}, err
	}
	if err := strictjson.OnlyFields(o, what, "v", "org", "key_id", "public_key", "tags", "locks", "created_at", "expires_at"); err != nil {
		return SetupKey{}, err
	}
	if !strictjson.IsOne(o, "v") {
		return SetupKey{}, errors.New("the setup key is not v1")
	}
	var f [4]string
	for i, key := range []string{"org", "key_id", "public_key", "created_at"} {
		if f[i], err = strictjson.Str(o, key, what); err != nil {
			return SetupKey{}, err
		}
	}
	k := SetupKey{Org: f[0], ID: f[1]}
	if k.Org == "" {
		return SetupKey{}, errors.New("the setup key has no org")
	}
	if k.ID == "" || len(k.ID) > maxKeyID {
		return SetupKey{}, errors.New("the setup key has no usable key id")
	}
	pub, err := Base64(f[2])
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return SetupKey{}, errors.New("the setup key's public key is not 32 bytes of base64")
	}
	k.PublicKey = pub
	tags, ok := o["tags"].([]any)
	if !ok {
		return SetupKey{}, errors.New("the setup key's tags are not a list")
	}
	for _, t := range tags {
		s, ok := t.(string)
		if !ok {
			return SetupKey{}, errors.New("the setup key has a tag that is not a string")
		}
		k.Tags = append(k.Tags, s)
	}
	locks, ok := o["locks"].(strictjson.Object)
	if !ok {
		return SetupKey{}, errors.New("the setup key's locks are not an object")
	}
	if k.Locks, err = json.Marshal(locks); err != nil {
		return SetupKey{}, errors.New("the setup key's locks can't be read")
	}
	if _, present := o["expires_at"]; present {
		s, err := strictjson.Str(o, "expires_at", what)
		if err != nil {
			return SetupKey{}, err
		}
		if k.Expires, err = time.Parse(time.RFC3339, s); err != nil {
			return SetupKey{}, errors.New("the setup key's expires_at is not an RFC 3339 time")
		}
	}
	return k, nil
}
