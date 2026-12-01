// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"slices"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

// copyFor is a's copy of the org key material, as the control plane relays it (unsigned).
func copyFor(t *testing.T, a *Agent, material string, earlier bool) *agentv2.OrgKey {
	t.Helper()
	spki, err := a.state.EncryptionPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	keyID, w, err := secrets.WrapOrgKey(spki, a.state.AgentID, material)
	if err != nil {
		t.Fatal(err)
	}
	return &agentv2.OrgKey{AgentId: a.state.AgentID, KeyId: keyID, Wrapped: w, Earlier: earlier}
}

func runKeyOf(t *testing.T, material string) *rundata.Key {
	t.Helper()
	k, err := rundata.NewKey(material)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// sealedCompute runs a sealed Compute that reads input x from a scope sealed under k and returns
// the result's single blob.
func sealedCompute(t *testing.T, a *Agent, id string, k *rundata.Key) *agentv2.Result {
	t.Helper()
	scope := &agentv2.Scope{
		InputsJson: []byte(`{"$sealed":"a"}`),
		Sealed:     map[string]*agentv2.SealedData{"a": sealed(t, k, `{"x":1}`)},
	}
	a.onAssign(scoped(id, scope, func(t *agentv2.Task) {
		t.SealRunData = true
		t.Kind = &agentv2.Task_Compute{Compute: &agentv2.Compute{Kind: &agentv2.Compute_OutputRefJson{OutputRefJson: []byte(`{"ref":"input","name":"x"}`)}}}
	}))
	return result(t, a, id)
}

func onlyBlob(t *testing.T, r *agentv2.Result) *agentv2.SealedData {
	t.Helper()
	s := r.GetSucceeded()
	if s == nil || len(s.GetSealed()) != 1 {
		t.Fatalf("result %v", r)
	}
	v, err := values.Decode(s.GetOutputJson())
	if err != nil {
		t.Fatal(err)
	}
	return s.GetSealed()[markerIn(t, v.(map[string]any)["value"])]
}

// A node rotates the org key: it keeps sealing under the old key until the control plane sends
// the new one back, then seals under the new key and still opens what the old one sealed.
func TestTheOrgKeyRotates(t *testing.T) {
	a, k1 := sealer(t)
	out := a.out
	if !slices.Contains(a.hello().GetCapabilities(), "org-key-rotation") {
		t.Fatalf("does not declare org-key-rotation: %v", a.hello().GetCapabilities())
	}
	oldRef, err := a.keyFor(false).Put("connection/7/token", "abc")
	if err != nil {
		t.Fatal(err)
	}

	a.onRotateOrgKey(&agentv2.RotateOrgKey{KeyId: k1.ID()})
	made := wrapped(t, out)
	if made.GetAgentId() != "agt_1" || made.GetKeyId() == k1.ID() || made.GetKeyId() == "" {
		t.Fatalf("rotation sent %s for %s", made.GetKeyId(), made.GetAgentId())
	}
	// A request repeated before the new key comes back sends the same key, not another one.
	a.onRotateOrgKey(&agentv2.RotateOrgKey{KeyId: k1.ID()})
	if again := wrapped(t, out); again.GetKeyId() != made.GetKeyId() {
		t.Fatalf("a repeated request made another key: %s, then %s", made.GetKeyId(), again.GetKeyId())
	}
	if a.state.OrgKeyID != made.GetKeyId() {
		t.Fatalf("remembered %q", a.state.OrgKeyID)
	}
	// Until the control plane sends the new key back, the node seals under the old one.
	if d := onlyBlob(t, sealedCompute(t, a, "before", k1)); d.GetKeyId() != k1.ID() {
		t.Fatalf("sealed under %s before the new key came back", d.GetKeyId())
	}

	a.onOrgKey(&agentv2.OrgKey{AgentId: made.GetAgentId(), KeyId: made.GetKeyId(), Wrapped: made.GetWrapped()})
	k2 := a.runDataKey()
	if k2 == nil || k2.ID() != made.GetKeyId() {
		t.Fatal("the new key is not current")
	}
	d := onlyBlob(t, sealedCompute(t, a, "after", k1))
	if d.GetKeyId() != k2.ID() {
		t.Fatalf("sealed under %s, want the new key", d.GetKeyId())
	}
	if plain, err := rundata.Open(k2, d); err != nil || string(plain) != `1` {
		t.Fatalf("blob %q, %v", plain, err)
	}
	if _, value, err := a.keyFor(false).Get(oldRef); err != nil || value != "abc" {
		t.Fatalf("a secret under the earlier key: %q, %v", value, err)
	}
	newRef, err := a.keyFor(false).Put("connection/7/token", "def")
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := secrets.RefKeyID(newRef); id != k2.ID() {
		t.Fatalf("a new secret is under %s", id)
	}

	// A resent request for the old key changes nothing.
	for len(out) > 0 {
		<-out // the tasks' results
	}
	a.onRotateOrgKey(&agentv2.RotateOrgKey{KeyId: k1.ID()})
	if len(out) != 0 || a.runDataKey().ID() != k2.ID() {
		t.Fatal("rotated twice")
	}
}

func TestAnEarlierCopyNeverReplacesTheCurrentKey(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{})
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	if err := a.setOrgKey(m2); err != nil {
		t.Fatal(err)
	}
	a.onOrgKey(copyFor(t, a, m1, true))
	a.onOrgKey(copyFor(t, a, m2, true))
	if cur := a.runDataKey(); cur == nil || cur.ID() != secrets.KeyID(m2) {
		t.Fatal("an earlier copy changed the current key")
	}
	b1 := sealed(t, runKeyOf(t, m1), `"old"`)
	got, err := a.OpenRunData(map[string]*agentv2.SealedData{"x": b1})
	if err != nil || string(got["x"]) != `"old"` {
		t.Fatalf("opened %q, %v", got, err)
	}
}

// A node that holds only an earlier key opens with it but seals nothing until the current key
// arrives.
func TestOnlyAnEarlierKeySealsNothing(t *testing.T) {
	a, _ := sealer(t)
	a.mu.Lock()
	a.keys = nil
	a.mu.Unlock()
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	k1 := runKeyOf(t, m1)
	a.onOrgKey(copyFor(t, a, m1, true))
	if r := sealedCompute(t, a, "early", k1); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("with only an earlier key: %v", r)
	}
	if a.keyFor(false) != nil {
		t.Fatal("secrets would be written under an earlier key")
	}
	got, err := a.OpenRunData(map[string]*agentv2.SealedData{"x": sealed(t, k1, `1`)})
	if err != nil || string(got["x"]) != `1` {
		t.Fatalf("opened %q, %v", got, err)
	}

	a.onOrgKey(copyFor(t, a, m2, false))
	if d := onlyBlob(t, sealedCompute(t, a, "late", k1)); d.GetKeyId() != secrets.KeyID(m2) {
		t.Fatalf("sealed under %s", d.GetKeyId())
	}
}

func TestAnEarlierKeyIsSharedByID(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{})
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	_ = a.setOrgKey(m1)
	_ = a.setOrgKey(m2)
	other, _ := newAgent(t, "agt_2", Config{})
	spki, _ := other.state.EncryptionPublicKey()

	a.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki, KeyId: secrets.KeyID(m1)})
	if w := wrapped(t, out); w.GetKeyId() != secrets.KeyID(m1) || w.GetAgentId() != "agt_2" {
		t.Fatalf("shared %s with %s", w.GetKeyId(), w.GetAgentId())
	}
	a.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki})
	if w := wrapped(t, out); w.GetKeyId() != secrets.KeyID(m2) {
		t.Fatalf("shared %s, want the current key", w.GetKeyId())
	}
	a.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki, KeyId: secrets.KeyID(secrets.NewOrgKey())})
	if len(out) != 0 {
		t.Fatal("shared a key this node does not hold")
	}
}

func TestEarlierKeysAreRestoredFromARecoveryKit(t *testing.T) {
	texts, kits := testKits(t)
	maker, makerOut := keyHolder(t, "agt_1", Config{})
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	_ = maker.setOrgKey(m1)
	_ = maker.setOrgKey(m2)
	kitCopy := func(keyID string, earlier bool) *agentv2.OrgKey {
		maker.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: kits[0].ID(), EncryptionPublicKey: kits[0].EncryptionSPKI, KeyId: keyID})
		w := wrapped(t, makerOut)
		return &agentv2.OrgKey{AgentId: w.GetAgentId(), KeyId: w.GetKeyId(), Wrapped: w.GetWrapped(), Earlier: earlier}
	}

	a, out := keyHolder(t, "agt_2", Config{})
	a.onOrgKey(kitCopy(secrets.KeyID(m1), true))
	a.onOrgKey(kitCopy("", false))
	keyID, err := a.RestoreOrgKey([]byte(texts[0]))
	if err != nil || keyID != secrets.KeyID(m2) {
		t.Fatalf("restored %s, %v", keyID, err)
	}
	first, second := wrapped(t, out), wrapped(t, out)
	if first.GetKeyId() != secrets.KeyID(m2) || second.GetKeyId() != secrets.KeyID(m1) || first.GetAgentId() != "agt_2" {
		t.Fatalf("sent copies of %s and %s", first.GetKeyId(), second.GetKeyId())
	}
	if cur := a.runDataKey(); cur == nil || cur.ID() != secrets.KeyID(m2) {
		t.Fatal("the current key is not restored as current")
	}
	got, err := a.OpenRunData(map[string]*agentv2.SealedData{"x": sealed(t, runKeyOf(t, m1), `1`)})
	if err != nil || string(got["x"]) != `1` {
		t.Fatalf("opened %q, %v", got, err)
	}
	if _, err := a.RestoreOrgKey([]byte(texts[0])); err == nil {
		t.Fatal("restored twice")
	}
}

// A pinned node remembers every key it created, so after a restart it takes an unsigned earlier
// copy of a key it rotated away from.
func TestAPinnedNodeTakesAnEarlierKeyItMade(t *testing.T) {
	node, out := pinnedNode(t, "agt_2")
	node.onCreateOrgKey()
	wrapped(t, out)
	m1 := node.orgKeys().cur().material
	node.onRotateOrgKey(&agentv2.RotateOrgKey{KeyId: secrets.KeyID(m1)})
	made := wrapped(t, out)
	node.onOrgKey(&agentv2.OrgKey{AgentId: made.GetAgentId(), KeyId: made.GetKeyId(), Wrapped: made.GetWrapped()})
	if cur := node.runDataKey(); cur == nil || cur.ID() != made.GetKeyId() {
		t.Fatalf("did not take the key it made: %s", refusal(out))
	}

	node.mu.Lock()
	node.keys = nil // as after a restart
	node.mu.Unlock()
	node.onOrgKey(copyFor(t, node, m1, true))
	if got := refusal(out); got != "" || node.orgKeys().find(secrets.KeyID(m1)) == nil {
		t.Fatalf("refused an earlier key it made: %s", got)
	}
}

// A sealed chat whose state was sealed under an earlier key goes on, and its new state is sealed
// under the current key.
func TestASealedChatGoesOnAfterARotation(t *testing.T) {
	a, k1 := chatNode(t)
	srv, _ := fakeModel(t, 200, `{"model":"m","choices":[{"finish_reason":"stop","message":{"content":"Hello."}}]}`)
	parts := smallParts(t)
	a.onAssign(chatTask("t1", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: parts,
		AppendJson: []byte(`[{"role":"user","content":"hi"}]`)}))
	out := outputOf(t, result(t, a, "t1"))

	if err := a.setOrgKey(secrets.NewOrgKey()); err != nil {
		t.Fatal(err)
	}
	k2 := a.runDataKey()
	a.onAssign(chatTask("t2", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: parts,
		State: blobOf(t, out["state"]), Blobs: map[string]*agentv2.SealedData{"r1": sealed(t, k1, `{"n":1}`)},
		AppendJson: []byte(`[{"role":"user","content":"again"},{"role":"tool","tool_call_id":"c1","connection_id":"1","words":{"status":"ok"},"data":{"$sealed":"r1"}}]`)}))
	out = outputOf(t, result(t, a, "t2"))
	if d := blobOf(t, out["state"]); d.GetKeyId() != k2.ID() {
		t.Fatalf("new state under %s, want the current key", d.GetKeyId())
	}
	state := openChat(t, k2, chatState, "c1", "u1", out["state"]).(map[string]any)
	if n := len(state["transcript"].([]any)); n < 3 {
		t.Fatalf("transcript has %d entries", n)
	}
}
