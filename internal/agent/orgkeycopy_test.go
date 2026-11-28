// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/secrets"
)

// signerOf is what the control plane relays with a copy maker signed: maker's id, encryption
// key and admission (made by admin with the given extra statement fields), and the signature.
func signerOf(t *testing.T, maker *Agent, admin string, w *agentv2.OrgKeyWrapped, extra map[string]any) *agentv2.OrgKeySigner {
	t.Helper()
	enc, err := maker.state.EncryptionPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	key := consoleSetupKey(t, "sk_1")
	adm := admissionFor(t, admin, key, enc, extra)
	adm.Csr, adm.Name = maker.state.Current.CSR, maker.state.Name
	adm.KeyProof = key.Proof(adm.Csr, enc, adm.Name)
	return &agentv2.OrgKeySigner{AgentId: maker.state.AgentID, EncryptionPublicKey: enc, Admission: adm, Signature: w.GetSignature()}
}

// pinnedNode is a node of org 7 pinned to the administrators' keys, with its head verified.
func pinnedNode(t *testing.T, id string) (*Agent, chan *agentv2.AgentMessage) {
	t.Helper()
	m, _ := trustChain(t, 2)
	a, out := keyHolder(t, id, Config{Admins: roster.File{Pin: fp(m.Versions[0].Statement)}})
	a.state.OrgID = "7"
	a.onAdminKeys(m)
	refusal(out)
	return a, out
}

// refusal empties out and returns the last org_key lock refusal it held, or "".
func refusal(out chan *agentv2.AgentMessage) (what string) {
	for {
		select {
		case msg := <-out:
			if r := msg.GetLockRefused(); r.GetLock() == locks.OrgKey {
				what = r.GetWhat()
			}
		default:
			return what
		}
	}
}

func TestAPinnedNodeTakesOnlyACopyAnAdmittedNodeSigned(t *testing.T) {
	maker, makerOut := keyHolder(t, "agt_1", Config{})
	maker.state.OrgID = "7"
	maker.onCreateOrgKey()
	own := wrapped(t, makerOut)
	if len(own.GetSignature()) != 64 {
		t.Fatalf("the maker's own copy is not signed: %x", own.GetSignature())
	}
	node, out := pinnedNode(t, "agt_2")
	spki, _ := node.state.EncryptionPublicKey()
	maker.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki})
	w := wrapped(t, makerOut)
	copyFor := func(signer *agentv2.OrgKeySigner) *agentv2.OrgKey {
		return &agentv2.OrgKey{AgentId: w.GetAgentId(), KeyId: w.GetKeyId(), Wrapped: w.GetWrapped(), Signer: signer}
	}
	otherCSR := signerOf(t, maker, "A", w, nil)
	otherCSR.Admission.Csr = node.state.Current.CSR

	refusals := map[string]*agentv2.OrgKey{
		"unsigned":                               copyFor(nil),
		"isn't an administrator any more":        copyFor(signerOf(t, maker, "B", w, nil)),
		"locks it from the org key":              copyFor(signerOf(t, maker, "A", w, map[string]any{"locks": map[string]any{"org_key": "never"}})),
		"signature over the copy doesn't verify": copyFor(signerOf(t, maker, "A", own, nil)),
		"enrolment proof doesn't verify":         copyFor(otherCSR),
		"signature over the copy is missing":     copyFor(signerOf(t, maker, "A", &agentv2.OrgKeyWrapped{}, nil)),
	}
	for want, c := range refusals {
		node.onOrgKey(c)
		if node.orgKey() != nil {
			t.Fatalf("took a copy refused as %q", want)
		}
		if got := refusal(out); !strings.Contains(got, want) {
			t.Errorf("want a recorded refusal saying %q, got %q", want, got)
		}
	}

	// The signer's setup key may have expired since it enrolled.
	node.onOrgKey(copyFor(signerOf(t, maker, "A", w, map[string]any{"expires_at": "2026-11-23T11:00:00Z"})))
	if node.orgKey() == nil {
		t.Fatal("refused a copy an admitted node signed")
	}
	saved, err := node.cfg.Store.Load()
	if err != nil || saved.OrgKeyID != w.GetKeyId() {
		t.Fatalf("remembered %q (%v), want %q", saved.OrgKeyID, err, w.GetKeyId())
	}

	// After a restart, the node takes its own copy of the same key unsigned, and no other key.
	node.envelope, node.orgKeyMaterial, node.runKey = nil, "", nil
	node.state = saved
	fakeID, fake, _ := secrets.WrapOrgKey(spki, "agt_2", secrets.NewOrgKey())
	node.onOrgKey(&agentv2.OrgKey{AgentId: "agt_2", KeyId: fakeID, Wrapped: fake})
	if got := refusal(out); node.orgKey() != nil || !strings.Contains(got, "not the key this node had") {
		t.Fatal("took another key unsigned after a restart, or did not record the refusal")
	}
	node.onOrgKey(copyFor(nil))
	if node.orgKey() == nil {
		t.Fatal("refused its own key after a restart")
	}
}

func TestAPinnedNodeRestoresOnlyAKitCopyAnAdmittedNodeSigned(t *testing.T) {
	texts, kits := testKits(t)
	maker, makerOut := keyHolder(t, "agt_1", Config{})
	maker.state.OrgID = "7"
	maker.onCreateOrgKey()
	wrapped(t, makerOut)
	kitCopy := recoveryCopy(t, maker, makerOut, kits[0]) // relays no signer

	node, out := pinnedNode(t, "agt_2")
	node.onOrgKey(kitCopy)
	_, err := node.RestoreOrgKey([]byte(texts[0]))
	if err == nil || !strings.Contains(err.Error(), "unsigned") || node.orgKey() != nil || refusal(out) == "" {
		t.Fatalf("restored an unsigned kit copy, or did not record the refusal: %v", err)
	}

	maker.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: kits[0].ID(), EncryptionPublicKey: kits[0].EncryptionSPKI})
	w := wrapped(t, makerOut)
	signed := &agentv2.OrgKey{AgentId: w.GetAgentId(), KeyId: w.GetKeyId(), Wrapped: w.GetWrapped(), Signer: signerOf(t, maker, "A", w, nil)}
	node.onOrgKey(signed)
	keyID, err := node.RestoreOrgKey([]byte(texts[0]))
	if err != nil || node.orgKey() == nil || node.state.OrgKeyID != keyID {
		t.Fatalf("did not restore a signed kit copy: %v (remembered %q, restored %q)", err, node.state.OrgKeyID, keyID)
	}
}
