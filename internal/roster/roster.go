// Package roster verifies the administrators' keys and their approvals of members' devices on
// the node (contracts/member-trust.md, v1, in the control plane's repository).
//
// The administrators' keys form a signed, hash-chained list, the roster. A node is pinned to one
// version of it, by the setup key's `admins` field or by its owner, never by the control plane.
// From that version it verifies each later version the control plane sends, keeps the newest as
// its head and never moves back. Approvals of a member's device count only while their signer is
// an administrator device in the head.
//
// The checks follow the console's console-ui/lib/member-trust.ts line for line, and the
// contract's vectors (testdata/member-trust.json) run against them.
package roster

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/InCentru/incentru/internal/strictjson"
)

const (
	maxAdmins = 20
	// MaxVersions is the most versions one AdminKeys may carry.
	MaxVersions = 1000
	// MaxStatement is the largest statement accepted, in bytes.
	MaxStatement = 64 << 10
)

var (
	// ErrFork means two different versions share a seq: one of them was not made by the
	// administrators the node trusts.
	ErrFork = errors.New("the administrators' keys fork")
	// ErrNoPin means the chain does not contain the version the node is pinned to.
	ErrNoPin = errors.New("the administrators' keys don't include the pinned version")
	// ErrNoHead means the chain does not contain the newest version the node verified.
	ErrNoHead = errors.New("the administrators' keys omit the newest version this node verified")
	// ErrOtherOrg means the pinned version belongs to another organisation.
	ErrOtherOrg = errors.New("the administrators' keys are another organisation's")
)

var fingerprintRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ValidFingerprint reports whether s is an administrators' fingerprint: 32 lowercase hex.
func ValidFingerprint(s string) bool { return fingerprintRE.MatchString(s) }

// Code is the administrators' code people compare: the fingerprint's first 16 hex characters in
// groups of 4, e.g. 6e75-6362-9896-b556.
func Code(fp string) string {
	if len(fp) > 16 {
		fp = fp[:16]
	}
	var parts []string
	for len(fp) > 4 {
		parts = append(parts, fp[:4])
		fp = fp[4:]
	}
	if fp != "" {
		parts = append(parts, fp)
	}
	return strings.Join(parts, "-")
}

// Signature is one holder's signature: raw r‖s.
type Signature struct {
	Signer    string
	Signature []byte
}

// Signed is a statement with its signatures.
type Signed struct {
	Statement  []byte
	Signatures []Signature
}

// Holder is an entry of a roster version: an administrator's device, or the recovery kit (no
// User). Keys are SubjectPublicKeyInfo DER.
type Holder struct {
	ID            string
	User          string
	EncryptionKey []byte
	SigningKey    []byte
}

// Version is a parsed roster version.
type Version struct {
	// Statement is the exact signed bytes.
	Statement []byte
	// Digest is the lowercase hex SHA-256 of Statement.
	Digest string
	Org    string
	Seq    int64
	Prev   string
	Admins []Holder
}

// Fingerprint is the version's administrators' fingerprint: the digest's first 32 hex.
func (v *Version) Fingerprint() string { return v.Digest[:32] }

// Kit returns the recovery kit the version lists, if any.
func (v *Version) Kit() (Holder, bool) {
	for _, h := range v.Admins {
		if strings.HasPrefix(h.ID, RecoveryPrefix) {
			return h, true
		}
	}
	return Holder{}, false
}

func (v *Version) holder(id string) (Holder, bool) {
	for _, h := range v.Admins {
		if h.ID == id {
			return h, true
		}
	}
	return Holder{}, false
}

// soleAdministrator reports whether every administrator device of v belongs to the same person.
func (v *Version) soleAdministrator() bool {
	users := map[string]bool{}
	for _, h := range v.Admins {
		if strings.HasPrefix(h.ID, DevicePrefix) {
			users[h.User] = true
		}
	}
	return len(users) == 1
}

// ParseVersion parses a roster version strictly. It checks its structure and its entries' keys,
// not its signatures.
func ParseVersion(statement []byte) (*Version, error) {
	const what = "roster version"
	if len(statement) > MaxStatement {
		return nil, errors.New("the roster version is too large")
	}
	o, err := strictjson.Parse(statement, what)
	if err != nil {
		return nil, err
	}
	if err := strictjson.OnlyFields(o, what, "v", "org", "seq", "prev", "admins", "made_at"); err != nil {
		return nil, err
	}
	if !strictjson.IsOne(o, "v") {
		return nil, errors.New("the roster version is not v1")
	}
	seq, ok := strictjson.Integer(o, "seq")
	if !ok || seq < 1 {
		return nil, errors.New("the roster version's seq is not a positive integer")
	}
	org, err := strictjson.Str(o, "org", what)
	if err != nil {
		return nil, err
	}
	prev, err := strictjson.Str(o, "prev", what)
	if err != nil {
		return nil, err
	}
	if _, err := strictjson.Str(o, "made_at", what); err != nil {
		return nil, err
	}
	list, ok := o["admins"].([]any)
	if !ok {
		return nil, errors.New("the roster's admins is not a list")
	}
	if len(list) < 1 || len(list) > maxAdmins {
		return nil, fmt.Errorf("a roster lists 1 to %d administrators", maxAdmins)
	}
	v := &Version{Statement: statement, Org: org, Seq: seq, Prev: prev}
	ids := map[string]bool{}
	devices, kits := 0, 0
	for _, raw := range list {
		e, ok := raw.(strictjson.Object)
		if !ok {
			return nil, errors.New("a roster entry is not an object")
		}
		const what = "roster entry"
		id, err := strictjson.Str(e, "id", what)
		if err != nil {
			return nil, err
		}
		isDevice := strings.HasPrefix(id, DevicePrefix)
		if isDevice {
			err = strictjson.OnlyFields(e, what, "id", "user", "encryption_public_key", "signing_public_key")
		} else {
			err = strictjson.OnlyFields(e, what, "id", "encryption_public_key", "signing_public_key")
		}
		if err != nil {
			return nil, err
		}
		encKey, err := strictjson.Str(e, "encryption_public_key", what)
		if err != nil {
			return nil, err
		}
		sigKey, err := strictjson.Str(e, "signing_public_key", what)
		if err != nil {
			return nil, err
		}
		h := Holder{ID: id}
		if isDevice {
			if h.User, err = strictjson.Str(e, "user", what); err != nil {
				return nil, err
			}
			if h.User == "" {
				return nil, fmt.Errorf("%s has no user", id)
			}
			devices++
		} else {
			kits++
		}
		if h.EncryptionKey, h.SigningKey, err = checkHolder(id, encKey, sigKey); err != nil {
			return nil, err
		}
		if ids[id] {
			return nil, fmt.Errorf("%s is listed twice", id)
		}
		ids[id] = true
		v.Admins = append(v.Admins, h)
	}
	if devices < 1 {
		return nil, errors.New("a roster lists at least one administrator device")
	}
	if kits > 1 {
		return nil, errors.New("a roster lists at most one recovery kit")
	}
	sum := sha256.Sum256(statement)
	v.Digest = hex.EncodeToString(sum[:])
	return v, nil
}

// verifyNext verifies one version given the verified version before it, or nil for version 1
// (TS verifyVersion).
func verifyNext(prev *Version, s Signed) (*Version, error) {
	signers := make([]string, len(s.Signatures))
	seen := map[string]bool{}
	for i, sig := range s.Signatures {
		if seen[sig.Signer] {
			return nil, errors.New("a holder signed the version twice")
		}
		seen[sig.Signer] = true
		signers[i] = sig.Signer
	}
	// Who may sign: version 1's own entries, or the previous version's, plus a recovery kit this
	// version adds (it proves it holds its keys; it doesn't authorise the version). Keys come
	// from the previous, verified version, or from this statement for holders that must sign it,
	// so a forged entry can't sign for itself.
	v, err := ParseVersion(s.Statement)
	if err != nil {
		return nil, err
	}
	keyOf := map[string][]byte{}
	var addedKit string
	if prev == nil {
		for _, h := range v.Admins {
			keyOf[h.ID] = h.SigningKey
		}
	} else {
		for _, h := range prev.Admins {
			keyOf[h.ID] = h.SigningKey
		}
		for _, h := range v.Admins {
			if strings.HasPrefix(h.ID, RecoveryPrefix) && keyOf[h.ID] == nil {
				addedKit = h.ID
				keyOf[h.ID] = h.SigningKey
				break
			}
		}
	}
	for _, sig := range s.Signatures {
		key := keyOf[sig.Signer]
		if key == nil {
			if prev == nil {
				return nil, fmt.Errorf("%s signed version 1 but isn't listed in it", sig.Signer)
			}
			return nil, fmt.Errorf("%s isn't an administrator in version %d", sig.Signer, prev.Seq)
		}
		if !verifySignature(key, AdminsContext, s.Statement, sig.Signature) {
			return nil, fmt.Errorf("the signature of %s doesn't verify", sig.Signer)
		}
	}
	if prev == nil {
		if v.Seq != 1 || v.Prev != "" {
			return nil, errors.New("version 1 has seq 1 and no prev")
		}
		listed := make([]string, len(v.Admins))
		for i, h := range v.Admins {
			listed[i] = h.ID
		}
		sorted := append([]string(nil), signers...)
		sort.Strings(listed)
		sort.Strings(sorted)
		if strings.Join(listed, ",") != strings.Join(sorted, ",") {
			return nil, errors.New("version 1 must be signed by every holder it lists")
		}
		return v, nil
	}
	if v.Org != prev.Org {
		return nil, errors.New("the roster changed organisation")
	}
	if v.Seq != prev.Seq+1 {
		return nil, fmt.Errorf("version %d doesn't follow version %d", v.Seq, prev.Seq)
	}
	if v.Prev != prev.Digest {
		return nil, fmt.Errorf("version %d doesn't link to version %d", v.Seq, prev.Seq)
	}
	if len(signers) < 1 {
		return nil, fmt.Errorf("version %d isn't signed", v.Seq)
	}
	if addedKit != "" && !seen[addedKit] {
		return nil, fmt.Errorf("version %d adds a recovery kit that didn't sign it", v.Seq)
	}
	var authorising []string
	for _, s := range signers {
		if s != addedKit {
			authorising = append(authorising, s)
		}
	}
	if len(authorising) < 1 {
		return nil, fmt.Errorf("no administrator of version %d signed version %d", prev.Seq, v.Seq)
	}
	for _, s := range authorising {
		if strings.HasPrefix(s, RecoveryPrefix) && !prev.soleAdministrator() {
			return nil, errors.New("the recovery kit signs only for a sole administrator")
		}
	}
	return v, nil
}

// VerifyChain verifies a whole chain from version 1 and returns its versions in order, as a
// verifier without a pin does (the console). The node uses Walk.
func VerifyChain(chain []Signed) ([]*Version, error) {
	var out []*Version
	var prev *Version
	for _, s := range chain {
		v, err := verifyNext(prev, s)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		prev = v
	}
	return out, nil
}

// Walk verifies the versions the control plane sent from the pinned version onwards and returns
// them, oldest first; the last is the new head. org is the node's own organisation. head is the
// newest version the node verified before, or nil: the chain must contain it unchanged, so the
// head never moves back and a fork from it is refused (ErrFork).
//
// The pinned version is trusted by its fingerprint. Version 1 is still checked as version 1 (all
// its entries sign it); a later pinned version is parsed strictly but its signatures are not
// checked, since the pin names its exact bytes.
func Walk(chain []Signed, pin string, head *Version, org string) ([]*Version, error) {
	if !ValidFingerprint(pin) {
		return nil, errors.New("the pin is not an administrators' fingerprint")
	}
	if len(chain) > MaxVersions {
		return nil, fmt.Errorf("the administrators' keys have more than %d versions", MaxVersions)
	}
	type entry struct {
		signed Signed
		parsed *Version
	}
	bySeq := map[int64]entry{}
	for _, s := range chain {
		v, err := ParseVersion(s.Statement)
		if err != nil {
			return nil, err
		}
		if e, ok := bySeq[v.Seq]; ok {
			if e.parsed.Digest != v.Digest {
				return nil, fmt.Errorf("%w: two versions %d (%s and %s)", ErrFork, v.Seq, e.parsed.Fingerprint(), v.Fingerprint())
			}
			continue // the same version twice
		}
		bySeq[v.Seq] = entry{s, v}
	}
	var start *entry
	for _, e := range bySeq {
		if e.parsed.Fingerprint() == pin {
			e := e
			start = &e
			break
		}
	}
	if start == nil {
		return nil, ErrNoPin
	}
	if start.parsed.Org != org {
		return nil, ErrOtherOrg
	}
	first := start.parsed
	if first.Seq == 1 {
		v, err := verifyNext(nil, start.signed)
		if err != nil {
			return nil, err
		}
		first = v
	}
	out := []*Version{first}
	for prev := first; ; {
		e, ok := bySeq[prev.Seq+1]
		if !ok {
			break
		}
		v, err := verifyNext(prev, e.signed)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		prev = v
	}
	last := out[len(out)-1]
	for seq := range bySeq {
		if seq > last.Seq {
			return nil, fmt.Errorf("version %d doesn't follow version %d", seq, last.Seq)
		}
	}
	if head != nil {
		e, ok := bySeq[head.Seq]
		if !ok || head.Seq < first.Seq {
			return nil, ErrNoHead
		}
		if e.parsed.Digest != head.Digest {
			return nil, fmt.Errorf("%w: version %d is %s here, %s on this node", ErrFork, head.Seq, e.parsed.Fingerprint(), head.Fingerprint())
		}
	}
	return out, nil
}
