// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/setupkey"
)

// signAs signs statement under context with the signing key of the member-trust holder name, as
// the console does: ECDSA P-256 / SHA-256 over context ‖ "\n" ‖ statement, raw r‖s.
func signAs(t *testing.T, name, context string, statement []byte) *agentv2.StatementSignature {
	t.Helper()
	raw, err := os.ReadFile("../roster/testdata/member-trust.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Holders []struct {
			Name, ID string
			Scalar   string `json:"signing_scalar_hex"`
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, h := range v.Holders {
		if h.Name != name {
			continue
		}
		d, _ := new(big.Int).SetString(h.Scalar, 16)
		priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), d.FillBytes(make([]byte, 32)))
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256([]byte(context + "\n" + string(statement)))
		r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		sig := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
		return &agentv2.StatementSignature{Signer: h.ID, Signature: sig}
	}
	t.Fatalf("no holder %q", name)
	return nil
}

// consoleSetupKey makes a setup key for https://cp.example as the console does: its secret, and
// its text.
func consoleSetupKey(t *testing.T, id string) setupkey.Key {
	t.Helper()
	key, err := setupkey.Parse(consoleSetupKeyText(t, id, "https://cp.example"))
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// consoleSetupKeyText is the text of a new setup key for the control plane at url.
func consoleSetupKeyText(t *testing.T, id, url string) string {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	rand.Read(seed)
	body, _ := json.Marshal(map[string]any{
		"v": 1, "url": url, "id": id, "secret": base64.RawURLEncoding.EncodeToString(seed),
	})
	sum := sha256.Sum256(body)
	return "inc_" + base64.RawURLEncoding.EncodeToString(append(body, sum[:4]...))
}

// admission is what the control plane forwards for a node that enrolled with key, whose
// statement admin signed with the given extra fields.
func admission(t *testing.T, admin string, key setupkey.Key, encryptionKey []byte, extra map[string]any) *agentv2.NodeAdmission {
	t.Helper()
	fields := map[string]any{
		"v": 1, "org": "7", "key_id": key.ID,
		"public_key": base64.StdEncoding.EncodeToString(key.PublicKey()),
		"tags":       []string{"prod"}, "locks": map[string]any{}, "created_at": "2026-11-23T06:00:00.000Z",
	}
	for k, v := range extra {
		fields[k] = v
	}
	statement, _ := json.Marshal(fields)
	csr, name := []byte("csr bytes"), "node-9"
	return &agentv2.NodeAdmission{
		SetupKey: &agentv2.SignedStatement{
			Statement:  statement,
			Signatures: []*agentv2.StatementSignature{signAs(t, admin, roster.SetupKeyContext, statement)},
		},
		Csr: csr, Name: name, KeyProof: key.Proof(csr, encryptionKey, name),
	}
}

func TestAKeyHolderChecksAnAdministratorAdmittedTheNode(t *testing.T) {
	m, holders := trustChain(t, 2) // A administers both versions; B neither
	chain := make([]roster.Signed, 0, len(m.Versions))
	for _, v := range m.Versions {
		s := roster.Signed{Statement: v.Statement}
		for _, sig := range v.Signatures {
			s.Signatures = append(s.Signatures, roster.Signature{Signer: sig.Signer, Signature: sig.Signature})
		}
		chain = append(chain, s)
	}
	got, err := roster.Walk(chain, fp(m.Versions[0].Statement), nil, "7")
	if err != nil {
		t.Fatal(err)
	}
	head := got[len(got)-1]
	enc, _ := base64.StdEncoding.DecodeString(holders["A"][1])
	other, _ := base64.StdEncoding.DecodeString(holders["B"][1])
	key := consoleSetupKey(t, "sk_1")
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

	if err := admitted(head, admission(t, "A", key, enc, nil), enc, now); err != nil {
		t.Fatalf("an admitted node was refused: %v", err)
	}
	if err := admitted(head, admission(t, "A", key, enc, map[string]any{"expires_at": "2026-11-24T00:00:00.000Z"}), enc, now); err != nil {
		t.Fatalf("a node admitted by a key that has not expired was refused: %v", err)
	}

	forged := admission(t, "A", key, enc, nil)
	forged.KeyProof = consoleSetupKey(t, "sk_1").Proof(forged.Csr, enc, forged.Name)
	refusals := map[string]struct {
		adm *agentv2.NodeAdmission
		enc []byte
	}{
		"not made and signed in the console": {nil, enc},
		"isn't an administrator any more":    {admission(t, "B", key, enc, nil), enc},
		"another organisation":               {admission(t, "A", key, enc, map[string]any{"org": "8"}), enc},
		"has expired":                        {admission(t, "A", key, enc, map[string]any{"expires_at": "2026-11-23T11:00:00Z"}), enc},
		"tags it local":                      {admission(t, "A", key, enc, map[string]any{"tags": []string{"local"}}), enc},
		"locks it from the org key":          {admission(t, "A", key, enc, map[string]any{"locks": map[string]any{"org_key": "never"}}), enc},
		"for this encryption key":            {admission(t, "A", key, enc, nil), other},
		"enrolment proof":                    {forged, enc},
		"unknown field":                      {admission(t, "A", key, enc, map[string]any{"admins": "x"}), enc},
	}
	for want, c := range refusals {
		err := admitted(head, c.adm, c.enc, now)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want a refusal saying %q, got %v", want, err)
		}
	}
}

// TestSetupKeyAdmissionVectors runs the console's setup key vectors through the
// holder's check: every valid admission is admitted, every refusal refused.
func TestSetupKeyAdmissionVectors(t *testing.T) {
	raw, err := os.ReadFile("../roster/testdata/member-trust.json")
	if err != nil {
		t.Fatal(err)
	}
	type signed struct {
		Statement  string
		Signatures []struct{ Signer, Signature string }
	}
	type vector struct {
		Name, Reason        string
		Chain               []signed
		At                  time.Time
		EncryptionPublicKey string `json:"encryption_public_key"`
		Admission           struct {
			SetupKey  signed `json:"setup_key"`
			Csr, Name string
			KeyProof  string `json:"key_proof"`
		}
	}
	var v struct {
		Org     string
		Valid   []vector `json:"valid_admissions"`
		Invalid []vector `json:"invalid_admissions"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	b64 := func(s string) []byte {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		return b
	}
	toProto := func(s signed) *agentv2.SignedStatement {
		m := &agentv2.SignedStatement{Statement: b64(s.Statement)}
		for _, sig := range s.Signatures {
			m.Signatures = append(m.Signatures, &agentv2.StatementSignature{Signer: sig.Signer, Signature: b64(sig.Signature)})
		}
		return m
	}
	run := func(t *testing.T, c vector) error {
		chain := make([]roster.Signed, len(c.Chain))
		for i, s := range c.Chain {
			chain[i].Statement = b64(s.Statement)
			for _, sig := range s.Signatures {
				chain[i].Signatures = append(chain[i].Signatures, roster.Signature{Signer: sig.Signer, Signature: b64(sig.Signature)})
			}
		}
		got, err := roster.Walk(chain, fp(chain[0].Statement), nil, v.Org)
		if err != nil {
			t.Fatal(err)
		}
		a := c.Admission
		m := &agentv2.NodeAdmission{SetupKey: toProto(a.SetupKey), Csr: b64(a.Csr), Name: a.Name, KeyProof: b64(a.KeyProof)}
		return admitted(got[len(got)-1], m, b64(c.EncryptionPublicKey), c.At)
	}
	if len(v.Valid) == 0 || len(v.Invalid) == 0 {
		t.Fatal("no admission vectors")
	}
	for _, c := range v.Valid {
		t.Run(c.Name, func(t *testing.T) {
			if err := run(t, c); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
	for _, c := range v.Invalid {
		t.Run(c.Name, func(t *testing.T) {
			if err := run(t, c); err == nil {
				t.Errorf("admitted, but %s", c.Reason)
			} else {
				t.Logf("%s: %v", c.Reason, err)
			}
		})
	}
}

// A node admitted after it enrolled proves the setup key over a new signing request made with its
// admission key. Key holders accept that admission as they accept an enrolment's, and take the
// copies of the org key it signs.
func TestAKeyHolderAcceptsANodeAdmittedAfterItEnrolled(t *testing.T) {
	maker, makerOut := keyHolder(t, "agt_1", Config{})
	maker.state.OrgID = "7"
	text := consoleSetupKeyText(t, "sk_1", "https://cp.example")
	key, err := setupkey.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	m, answer := admitNode(t, maker, makerOut, text)
	if err := answer(&agentv2.AdmitResult{}); err != nil {
		t.Fatal(err)
	}

	enc, _ := maker.state.EncryptionPublicKey()
	adm := admission(t, "A", key, enc, nil)
	adm.Csr, adm.Name, adm.KeyProof = m.GetCsr(), m.GetName(), m.GetKeyProof()

	chainMsg, _ := trustChain(t, 2)
	chain := make([]roster.Signed, 0, len(chainMsg.Versions))
	for _, v := range chainMsg.Versions {
		s := roster.Signed{Statement: v.Statement}
		for _, sig := range v.Signatures {
			s.Signatures = append(s.Signatures, roster.Signature{Signer: sig.Signer, Signature: sig.Signature})
		}
		chain = append(chain, s)
	}
	got, err := roster.Walk(chain, fp(chainMsg.Versions[0].Statement), nil, "7")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyAdmission(got[len(got)-1], adm, enc); err != nil {
		t.Fatalf("a key holder refused the admission: %v", err)
	}

	maker.onCreateOrgKey()
	wrapped(t, makerOut)
	node, out := pinnedNode(t, "agt_2")
	spki, _ := node.state.EncryptionPublicKey()
	maker.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki})
	w := wrapped(t, makerOut)
	node.onOrgKey(&agentv2.OrgKey{AgentId: w.GetAgentId(), KeyId: w.GetKeyId(), Wrapped: w.GetWrapped(),
		Signer: &agentv2.OrgKeySigner{AgentId: "agt_1", EncryptionPublicKey: enc, Admission: adm, Signature: w.GetSignature()}})
	if node.orgKey() == nil {
		t.Fatalf("a pinned node refused a copy the admitted node signed: %q", refusal(out))
	}
}
