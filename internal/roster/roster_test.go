package roster

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/strictjson"
)

type vecSigned struct {
	Statement  string `json:"statement"`
	Signatures []struct {
		Signer    string `json:"signer"`
		Signature string `json:"signature"`
	} `json:"signatures"`
}

type vecApproval struct {
	Statement string `json:"statement"`
	Signer    string `json:"signer"`
	Signature string `json:"signature"`
}

type vectors struct {
	Org     string `json:"org"`
	Holders []struct {
		Name                string `json:"name"`
		ID                  string `json:"id"`
		User                string `json:"user"`
		EncryptionPublicKey string `json:"encryption_public_key"`
		SigningPublicKey    string `json:"signing_public_key"`
	} `json:"holders"`
	ValidChains []struct {
		Name         string      `json:"name"`
		Chain        []vecSigned `json:"chain"`
		Digests      []string    `json:"digests"`
		Fingerprints []string    `json:"fingerprints"`
	} `json:"valid_chains"`
	InvalidChains []struct {
		Name   string      `json:"name"`
		Reason string      `json:"reason"`
		Chain  []vecSigned `json:"chain"`
	} `json:"invalid_chains"`
	ValidApprovals []struct {
		Name     string      `json:"name"`
		Chain    []vecSigned `json:"chain"`
		Approval vecApproval `json:"approval"`
	} `json:"valid_approvals"`
	InvalidApprovals []struct {
		Name     string      `json:"name"`
		Reason   string      `json:"reason"`
		Chain    []vecSigned `json:"chain"`
		Approval vecApproval `json:"approval"`
	} `json:"invalid_approvals"`
}

func loadVectors(t *testing.T) vectors {
	t.Helper()
	data, err := os.ReadFile("testdata/member-trust.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := Base64(s)
	if err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return b
}

func toSigned(t *testing.T, chain []vecSigned) []Signed {
	t.Helper()
	out := make([]Signed, len(chain))
	for i, v := range chain {
		out[i].Statement = mustB64(t, v.Statement)
		for _, s := range v.Signatures {
			out[i].Signatures = append(out[i].Signatures, Signature{Signer: s.Signer, Signature: mustB64(t, s.Signature)})
		}
	}
	return out
}

func fingerprintOf(statement []byte) string {
	sum := sha256.Sum256(statement)
	return hex.EncodeToString(sum[:])[:32]
}

// headOf walks a vector chain pinned at its first version and returns the head.
func headOf(t *testing.T, org string, chain []vecSigned) *Version {
	t.Helper()
	signed := toSigned(t, chain)
	got, err := Walk(signed, fingerprintOf(signed[0].Statement), nil, org)
	if err != nil {
		t.Fatal(err)
	}
	return got[len(got)-1]
}

func TestHolders(t *testing.T) {
	v := loadVectors(t)
	for _, h := range v.Holders {
		if _, _, err := checkHolder(h.ID, h.EncryptionPublicKey, h.SigningPublicKey); err != nil {
			t.Errorf("%s: %v", h.Name, err)
		}
	}
}

func TestValidChains(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.ValidChains {
		t.Run(c.Name, func(t *testing.T) {
			signed := toSigned(t, c.Chain)
			all, err := VerifyChain(signed)
			if err != nil {
				t.Fatal(err)
			}
			for i, ver := range all {
				if ver.Digest != c.Digests[i] || ver.Fingerprint() != c.Fingerprints[i] {
					t.Errorf("version %d: digest %s", i+1, ver.Digest)
				}
			}
			for _, pinAt := range []int{0, 1} {
				got, err := Walk(signed, c.Fingerprints[pinAt], nil, v.Org)
				if err != nil {
					t.Fatalf("pinned at %d: %v", pinAt+1, err)
				}
				if head := got[len(got)-1]; head.Digest != c.Digests[len(c.Digests)-1] {
					t.Errorf("pinned at %d: head %s", pinAt+1, head.Digest)
				}
				if got[0].Fingerprint() != c.Fingerprints[pinAt] {
					t.Errorf("pinned at %d: starts at %s", pinAt+1, got[0].Fingerprint())
				}
			}
			// The same chain again, with the head stored: the head stays.
			head := all[len(all)-1]
			got, err := Walk(signed, c.Fingerprints[0], head, v.Org)
			if err != nil || got[len(got)-1].Digest != head.Digest {
				t.Fatalf("again: %v", err)
			}
		})
	}
}

func TestInvalidChains(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.InvalidChains {
		t.Run(c.Name, func(t *testing.T) {
			signed := toSigned(t, c.Chain)
			if _, err := VerifyChain(signed); err == nil {
				t.Errorf("VerifyChain accepted it (%s)", c.Reason)
			}
			if _, err := Walk(signed, fingerprintOf(signed[0].Statement), nil, v.Org); err == nil {
				t.Errorf("Walk accepted it (%s)", c.Reason)
			}
		})
	}
}

func TestValidApprovals(t *testing.T) {
	v := loadVectors(t)
	holders := map[string]int{}
	for i, h := range v.Holders {
		holders[h.ID] = i
	}
	for _, a := range v.ValidApprovals {
		t.Run(a.Name, func(t *testing.T) {
			head := headOf(t, v.Org, a.Chain)
			d, err := head.VerifyApproval(mustB64(t, a.Approval.Statement), a.Approval.Signer, mustB64(t, a.Approval.Signature))
			if err != nil {
				t.Fatal(err)
			}
			i, ok := holders[d.ID]
			if !ok {
				t.Fatalf("approved %s, not a holder", d.ID)
			}
			h := v.Holders[i]
			if d.User != h.User || string(d.EncryptionKey) != string(mustB64(t, h.EncryptionPublicKey)) || string(d.SigningKey) != string(mustB64(t, h.SigningPublicKey)) {
				t.Errorf("approved %+v", d)
			}
		})
	}
}

func TestInvalidApprovals(t *testing.T) {
	v := loadVectors(t)
	for _, a := range v.InvalidApprovals {
		t.Run(a.Name, func(t *testing.T) {
			head := headOf(t, v.Org, a.Chain)
			if _, err := head.VerifyApproval(mustB64(t, a.Approval.Statement), a.Approval.Signer, mustB64(t, a.Approval.Signature)); err == nil {
				t.Errorf("accepted (%s)", a.Reason)
			}
		})
	}
}

func TestRosterDevices(t *testing.T) {
	v := loadVectors(t)
	head := headOf(t, v.Org, v.ValidChains[0].Chain[:2]) // A and B
	if d := head.RosterDevices("2"); len(d) != 1 || d[0].ID != v.Holders[1].ID {
		t.Errorf("user 2: %+v", d)
	}
	if d := head.RosterDevices("3"); len(d) != 0 {
		t.Errorf("user 3: %+v", d)
	}
}

func TestWalkRefusals(t *testing.T) {
	v := loadVectors(t)
	one := toSigned(t, v.ValidChains[0].Chain) // v1, v2, v3
	two := toSigned(t, v.ValidChains[1].Chain) // the same v1, another v2
	pin := fingerprintOf(one[0].Statement)
	headV2, err := Walk(one[:2], pin, nil, v.Org)
	if err != nil {
		t.Fatal(err)
	}
	stored := headV2[len(headV2)-1]

	if _, err := Walk(two, pin, stored, v.Org); !errors.Is(err, ErrFork) {
		t.Errorf("fork from the head: %v", err)
	}
	if _, err := Walk(append(append([]Signed{}, one[:2]...), two[1]), pin, nil, v.Org); !errors.Is(err, ErrFork) {
		t.Errorf("two versions 2: %v", err)
	}
	if _, err := Walk(one[:1], pin, stored, v.Org); !errors.Is(err, ErrNoHead) {
		t.Errorf("chain without the head: %v", err)
	}
	if _, err := Walk(one[1:], pin, nil, v.Org); !errors.Is(err, ErrNoPin) {
		t.Errorf("chain without the pin: %v", err)
	}
	if _, err := Walk(one, pin, nil, "8"); !errors.Is(err, ErrOtherOrg) {
		t.Errorf("another org: %v", err)
	}
	// Duplicates of the same version are fine, and the head moves forward.
	got, err := Walk(append(append([]Signed{}, one...), one[1]), pin, stored, v.Org)
	if err != nil || got[len(got)-1].Seq != 3 {
		t.Errorf("forward: %v", err)
	}
}

func TestCode(t *testing.T) {
	if got := Code("6e7563629896b556c92cbe98f692d648"); got != "6e75-6362-9896-b556" {
		t.Errorf("Code = %q", got)
	}
}

func TestStrict(t *testing.T) {
	for _, s := range []string{
		`{"org":"7","org":"8"}`,
		`{"seq":2e0}`,
		`{"seq":2.0}`,
		`{"a":1} x`,
		`{"a":1} {}`,
		`{"a":"\ud800"}`,
		`[1]`,
		"\xef\xbb\xbf{}",
		"{\"a\":\"\xff\"}",
	} {
		if _, err := strictjson.Parse([]byte(s), "test"); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	if _, err := strictjson.Parse([]byte(` {"a":[1,-2,{"b":null}],"c":true} `), "test"); err != nil {
		t.Error(err)
	}
	if _, err := Base64("YWJj\nZA=="); err == nil {
		t.Error("base64 with a line break accepted")
	}
}

func TestStore(t *testing.T) {
	v := loadVectors(t)
	dir := t.TempDir()
	if f, err := Load(dir); err != nil || f.Pin != "" || f.Head != nil {
		t.Fatalf("missing file: %+v %v", f, err)
	}
	head := headOf(t, v.Org, v.ValidChains[0].Chain)
	if err := Save(dir, File{Pin: v.ValidChains[0].Fingerprints[0], Head: head}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", info.Mode(), err)
	}
	f, err := Load(dir)
	if err != nil || f.Pin != v.ValidChains[0].Fingerprints[0] || f.Head.Digest != head.Digest {
		t.Fatalf("round trip: %+v %v", f, err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("damaged file: %v", err)
	}
}
