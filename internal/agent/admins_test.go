// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
)

type trustVectors struct {
	Holders []struct {
		Name, ID            string
		EncryptionPublicKey string `json:"encryption_public_key"`
	}
	ValidChains []struct {
		Name  string
		Chain []struct {
			Statement  string
			Signatures []struct{ Signer, Signature string }
		}
	} `json:"valid_chains"`
}

// trustChain loads the member-trust vectors: valid chain i as AdminKeys, and the holders by name.
func trustChain(t *testing.T, i int) (*agentv2.AdminKeys, map[string][2]string) {
	t.Helper()
	raw, err := os.ReadFile("../roster/testdata/member-trust.json")
	if err != nil {
		t.Fatal(err)
	}
	var v trustVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	m := &agentv2.AdminKeys{}
	for _, s := range v.ValidChains[i].Chain {
		st, _ := base64.StdEncoding.DecodeString(s.Statement)
		ss := &agentv2.SignedStatement{Statement: st}
		for _, sig := range s.Signatures {
			b, _ := base64.StdEncoding.DecodeString(sig.Signature)
			ss.Signatures = append(ss.Signatures, &agentv2.StatementSignature{Signer: sig.Signer, Signature: b})
		}
		m.Versions = append(m.Versions, ss)
	}
	holders := map[string][2]string{}
	for _, h := range v.Holders {
		holders[h.Name] = [2]string{h.ID, h.EncryptionPublicKey}
	}
	return m, holders
}

func fp(statement []byte) string {
	sum := sha256.Sum256(statement)
	return hex.EncodeToString(sum[:])[:32]
}

func adminStatus(t *testing.T, out chan *agentv2.AgentMessage) *agentv2.AdminKeysStatus {
	t.Helper()
	for {
		select {
		case m := <-out:
			if s := m.GetAdminKeysStatus(); s != nil {
				return s
			}
		default:
			t.Fatal("sent no AdminKeysStatus")
			return nil
		}
	}
}

func TestAPinnedNodeVerifiesTheAdministratorsKeys(t *testing.T) {
	m, _ := trustChain(t, 0)
	dir := t.TempDir()
	pin := fp(m.Versions[0].Statement)
	a, out := newAgent(t, "agt_1", Config{StateDir: dir, Admins: roster.File{Pin: pin}})
	a.state.OrgID = "7"
	a.onAdminKeys(m)
	s := adminStatus(t, out)
	head := fp(m.Versions[2].Statement)
	if s.GetPin() != pin || s.GetHead() != head || s.GetProblem() != "" {
		t.Fatalf("status %v", s)
	}
	saved, err := roster.Load(dir)
	if err != nil || saved.Pin != pin || saved.Head.Fingerprint() != head {
		t.Fatalf("saved %+v %v", saved, err)
	}
	h := a.hello()
	if !slices.Contains(h.GetCapabilities(), "admin-keys") || h.GetAdminKeys().GetHead() != head {
		t.Errorf("hello %v %v", h.GetCapabilities(), h.GetAdminKeys())
	}

	// An older chain is refused and the head stays.
	a.onAdminKeys(&agentv2.AdminKeys{Versions: m.Versions[:2]})
	if s := adminStatus(t, out); s.GetHead() != head || s.GetProblem() == "" {
		t.Errorf("after an older chain: %v", s)
	}
}

func TestAnUnpinnedNodeTrustsNoRosterUntilItsOwnerPinsIt(t *testing.T) {
	m, holders := trustChain(t, 0)
	a, out := newAgent(t, "agt_1", Config{StateDir: t.TempDir()})
	a.state.OrgID = "7"
	a.onAdminKeys(m)
	if s := adminStatus(t, out); s.GetPin() != "" || s.GetHead() != "" {
		t.Fatalf("status %v", s)
	}
	if _, err := a.AdminDevices("1"); err == nil {
		t.Fatal("an unpinned node trusts administrator devices")
	}
	code, err := a.Trust(fp(m.Versions[0].Statement))
	if err != nil || code != roster.Code(fp(m.Versions[2].Statement)) {
		t.Fatalf("trust: %q %v", code, err)
	}
	devices, err := a.AdminDevices("1")
	if err != nil || len(devices) != 1 || devices[0].ID != holders["A"][0] {
		t.Errorf("devices %+v %v", devices, err)
	}
	// The pin moves forward, never back.
	if _, err := a.Trust(fp(m.Versions[2].Statement)); err != nil {
		t.Errorf("forward: %v", err)
	}
	if _, err := a.Trust(fp(m.Versions[1].Statement)); err == nil {
		t.Error("the pin moved back")
	}
}

func TestAPinnedNodeSharesOnlyWithTheKitItsHeadLists(t *testing.T) {
	m, holders := trustChain(t, 2) // version 1 lists the kit, version 2 replaces it with the new kit
	share := func(a *Agent, name string) *agentv2.ShareOrgKey {
		spki, _ := base64.StdEncoding.DecodeString(holders[name][1])
		return &agentv2.ShareOrgKey{AgentId: holders[name][0], EncryptionPublicKey: spki}
	}
	refused := false // whether the last sent drained an org_key lock refusal
	sent := func(out chan *agentv2.AgentMessage) bool {
		wrapped := false
		refused = false
		for {
			select {
			case msg := <-out:
				if msg.GetOrgKeyWrapped() != nil {
					wrapped = true
				}
				if msg.GetLockRefused().GetLock() == locks.OrgKey {
					refused = true
				}
			default:
				return wrapped
			}
		}
	}

	pinned, out := keyHolder(t, "agt_1", Config{Admins: roster.File{Pin: fp(m.Versions[0].Statement)}})
	pinned.state.OrgID = "7"
	pinned.onCreateOrgKey()
	sent(out)
	pinned.onShareOrgKey(share(pinned, "kit"))
	if sent(out) {
		t.Fatal("a pinned node with no head shared with a kit")
	}
	pinned.onAdminKeys(&agentv2.AdminKeys{Versions: m.Versions[:1]})
	pinned.onShareOrgKey(share(pinned, "kit"))
	if !sent(out) {
		t.Fatal("the kit version 1 lists got no copy")
	}
	pinned.onShareOrgKey(share(pinned, "new kit"))
	if sent(out) {
		t.Fatal("a kit the head doesn't list got a copy")
	}
	if !refused {
		t.Fatal("the refused share with a kit the head doesn't list was not recorded")
	}
	node := share(pinned, "kit")
	node.AgentId = "agt_9"
	pinned.onShareOrgKey(node)
	if sent(out) || !refused {
		t.Fatal("a node no administrator admitted got a copy, or the refusal was not recorded")
	}
	node.Admission = admissionFor(t, "A", consoleSetupKey(t, "sk_1"), node.EncryptionPublicKey, nil)
	pinned.onShareOrgKey(node)
	if !sent(out) {
		t.Fatal("a node an administrator admitted got no copy")
	}
	other := share(pinned, "kit")
	other.EncryptionPublicKey = share(pinned, "new kit").GetEncryptionPublicKey()
	pinned.onShareOrgKey(other)
	if sent(out) {
		t.Fatal("the kit's id with another key got a copy")
	}
	pinned.onAdminKeys(m)
	pinned.onShareOrgKey(share(pinned, "new kit"))
	if !sent(out) {
		t.Fatal("the new kit got no copy once the head lists it")
	}

	unpinned, out2 := keyHolder(t, "agt_2", Config{})
	unpinned.onCreateOrgKey()
	sent(out2)
	unpinned.onShareOrgKey(share(unpinned, "new kit"))
	if !sent(out2) {
		t.Fatal("an unpinned node stopped sharing with kits")
	}
}
