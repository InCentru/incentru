// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/identity"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/rules"
)

// administrator is an administrator's device made for a test.
type administrator struct {
	id, user string
	entry    map[string]any
	key      *ecdsa.PrivateKey
	enc      *ecdh.PrivateKey // opens what is sealed for the device
}

func newAdministrator(t *testing.T, user string) administrator {
	t.Helper()
	spki := func(k any) []byte {
		der, err := x509.MarshalPKIXPublicKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return der
	}
	enc, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	e, s := spki(enc.PublicKey()), spki(&sig.PublicKey)
	sum := sha256.Sum256(slices.Concat(e, s))
	a := administrator{id: "device-" + hex.EncodeToString(sum[:])[:32], user: user, key: sig, enc: enc}
	a.entry = map[string]any{"id": a.id, "user": user,
		"encryption_public_key": base64.StdEncoding.EncodeToString(e), "signing_public_key": base64.StdEncoding.EncodeToString(s)}
	return a
}

func (a administrator) sign(t *testing.T, context string, statement []byte) *agentv2.StatementSignature {
	t.Helper()
	sum := sha256.Sum256(append([]byte(context+"\n"), statement...))
	r, s, err := ecdsa.Sign(rand.Reader, a.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return &agentv2.StatementSignature{Signer: a.id, Signature: sig}
}

// adminList is a version of the administrators' list, signed by by.
func adminList(t *testing.T, seq int, prev []byte, by administrator, admins ...administrator) *agentv2.SignedStatement {
	t.Helper()
	before := ""
	if prev != nil {
		sum := sha256.Sum256(prev)
		before = hex.EncodeToString(sum[:])
	}
	entries := []any{}
	for _, a := range admins {
		entries = append(entries, a.entry)
	}
	st, err := json.Marshal(map[string]any{"v": 1, "org": "7", "seq": seq, "prev": before, "admins": entries, "made_at": "2026-12-29T09:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	return &agentv2.SignedStatement{Statement: st, Signatures: []*agentv2.StatementSignature{by.sign(t, roster.AdminsContext, st)}}
}

func rulesDoc(t *testing.T, by administrator, context, org string, number int, more string) *agentv2.Rules {
	t.Helper()
	st := fmt.Appendf(nil, `{"v":1,"org":%q,"number":%d,"created_at":"2026-12-29T09:00:00Z"%s}`, org, number, more)
	return &agentv2.Rules{Document: &agentv2.SignedStatement{Statement: st, Signatures: []*agentv2.StatementSignature{by.sign(t, context, st)}}}
}

func rulesStatus(t *testing.T, out chan *agentv2.AgentMessage) *agentv2.RulesStatus {
	t.Helper()
	for {
		select {
		case m := <-out:
			if s := m.GetRulesStatus(); s != nil {
				return s
			}
		default:
			t.Fatal("sent no RulesStatus")
			return nil
		}
	}
}

const priyasRules = `,"people":[{"id":"1","name":"Priya Nair","nodes":["agt_1"]}],` +
	`"systems":[{"id":"dir","name":"Example Directory","integration":"ldap","version":"1.0.0","actions":{"search":"look"}}],` +
	`"rules":[{"id":"r","who":{"person":"1"},"system":"dir","level":"look"}]`

func TestRulesArriveSigned(t *testing.T) {
	ana, tom := newAdministrator(t, "1"), newAdministrator(t, "2")
	first := adminList(t, 1, nil, ana, ana)
	both := adminList(t, 2, first.Statement, ana, ana, tom)
	onlyAna := adminList(t, 3, both.Statement, ana, ana)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := identity.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(identity.State{AgentID: "agt_1", OrgID: "7"}); err != nil {
		t.Fatal(err)
	}
	a, out := newAgent(t, "agt_1", Config{StateDir: dir, Admins: roster.File{Pin: fp(first.Statement)}})
	a.state.OrgID = "7"
	source := rules.NewSource(dir)
	expect := func(what string, number uint64, problem string) {
		t.Helper()
		s := rulesStatus(t, out)
		if s.GetNumber() != number || (problem == "") != (s.GetProblem() == "") || !strings.Contains(s.GetProblem(), problem) {
			t.Errorf("%s: %v", what, s)
		}
	}
	ctx := roster.RulesContext

	a.onRules(rulesDoc(t, tom, ctx, "7", 4, priyasRules))
	expect("rules before the administrators' keys", 0, "not verified")
	if source.Current() != nil {
		t.Error("refused rules are in force")
	}
	a.onAdminKeys(&agentv2.AdminKeys{Versions: []*agentv2.SignedStatement{first}})
	expect("a signer who is not in the list yet", 0, "isn't an administrator")
	a.onAdminKeys(&agentv2.AdminKeys{Versions: []*agentv2.SignedStatement{first, both}})
	expect("the signer is in the list now", 4, "")
	if s := source.Current(); s.Here() != "1" {
		t.Errorf("the rules in force: %+v", s)
	}

	four := rulesDoc(t, tom, ctx, "7", 4, priyasRules)
	a.onRules(four)
	expect("the same document again", 4, "")
	a.onRules(rulesDoc(t, tom, ctx, "7", 4, ""))
	expect("another document with the number", 4, "another document")
	a.onRules(rulesDoc(t, tom, ctx, "7", 3, ""))
	expect("an older document", 4, "older")
	a.onRules(rulesDoc(t, tom, roster.SetupKeyContext, "7", 5, ""))
	expect("signed for something else", 4, "signature")
	a.onRules(rulesDoc(t, tom, ctx, "8", 5, ""))
	expect("another organisation", 4, "another organisation")
	a.onRules(rulesDoc(t, tom, ctx, "7", 5, `,"note":"x"`))
	expect("a part it doesn't know", 4, "unknown field")
	two := rulesDoc(t, tom, ctx, "7", 5, "")
	two.Document.Signatures = append(two.Document.Signatures, two.Document.Signatures[0])
	a.onRules(two)
	expect("two signatures", 4, "exactly one")
	if source.Current().Here() != "1" {
		t.Error("a refused document changed the rules")
	}

	// The signer leaves: what they signed stays, also when it arrives again, but nothing new counts.
	a.rules.waiting = nil
	a.onAdminKeys(&agentv2.AdminKeys{Versions: []*agentv2.SignedStatement{first, both, onlyAna}})
	a.onRules(four)
	expect("the signer left", 4, "")
	a.onRules(rulesDoc(t, tom, ctx, "7", 6, ""))
	expect("new rules of somebody who left", 4, "isn't an administrator")
	a.onRules(&agentv2.Rules{})
	if len(out) != 0 || source.Current().Here() != "1" {
		t.Error("an absent document did something")
	}
	if !source.Manages(rules.Caller{Person: "1"}) || source.Manages(rules.Caller{Person: "2"}) || source.Manages(rules.Caller{}) {
		t.Error("the wrong people manage")
	}

	// A restart, a damaged file, and the end of the rules.
	if s := rules.NewSource(dir).Current(); s.Here() != "1" || a.hello().GetRules().GetNumber() != 4 {
		t.Error("a restart loses the rules")
	}
	path := filepath.Join(dir, rules.FileName)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The same rules with one letter changed.
	st := base64.StdEncoding.EncodeToString(four.Document.Statement)
	forged := base64.StdEncoding.EncodeToString([]byte(strings.Replace(string(four.Document.Statement), "look", "look ", 1)))
	for what, bad := range map[string]string{"cut": string(good[:len(good)/2]), "empty": "", "changed": strings.Replace(string(good), st, forged, 1)} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if s := source.Current(); s == nil || s.Broken() == nil || s.Here() != "" || a.RulesStatus().GetProblem() == "" || source.Manages(rules.Caller{Person: "1"}) {
			t.Errorf("a file that is %s doesn't refuse everything", what)
		}
	}
	a.onRules(rulesDoc(t, ana, ctx, "7", 7, `,"open":true`))
	expect("the end of the rules", 7, "")
	if source.Current() != nil {
		t.Error("rules after their end")
	}
}

func TestAnUnpinnedNodeTakesNoRules(t *testing.T) {
	ana := newAdministrator(t, "1")
	first := adminList(t, 1, nil, ana, ana)
	dir := t.TempDir()
	a, out := newAgent(t, "agt_1", Config{StateDir: dir})
	a.state.OrgID = "7"
	a.onAdminKeys(&agentv2.AdminKeys{Versions: []*agentv2.SignedStatement{first}})
	a.onRules(rulesDoc(t, ana, roster.RulesContext, "7", 1, priyasRules))
	if s := rulesStatus(t, out); s.GetNumber() != 0 || !strings.Contains(s.GetProblem(), "pinned") || rules.NewSource(dir).Current() != nil {
		t.Errorf("status %v", s)
	}
	if _, err := a.Trust(fp(first.Statement)); err != nil {
		t.Fatal(err)
	}
	if s := rulesStatus(t, out); s.GetNumber() != 1 || s.GetProblem() != "" {
		t.Errorf("once pinned: %v", s)
	}
}
