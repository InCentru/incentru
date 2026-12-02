// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/history"
	"github.com/InCentru/incentru/internal/identity"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// retire sends RetireOrgKey for id and returns the OrgKeyRetired answer, dropping anything else
// the agent sent.
func retire(t *testing.T, a *Agent, out chan *agentv2.AgentMessage, id string) *agentv2.OrgKeyRetired {
	t.Helper()
	a.onRetireOrgKey(&agentv2.RetireOrgKey{KeyId: id})
	for {
		select {
		case m := <-out:
			if r := m.GetOrgKeyRetired(); r != nil {
				if r.GetKeyId() != id {
					t.Fatalf("answered for %s", r.GetKeyId())
				}
				return r
			}
		default:
			t.Fatal("no OrgKeyRetired")
			return nil
		}
	}
}

// restarted is a new process of a's node: the same saved state and store, no key in memory.
func restarted(t *testing.T, store *identity.Store, cfg Config) (*Agent, chan *agentv2.AgentMessage) {
	t.Helper()
	state, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.State, cfg.Store, cfg.Registry, cfg.Slots = state, store, connector.Builtin(), 2
	a := New(cfg)
	out := make(chan *agentv2.AgentMessage, 16)
	a.out = out
	a.onWelcome(&agentv2.Welcome{MayHoldOrgKey: true})
	return a, out
}

func TestAnEarlierKeyIsRetired(t *testing.T) {
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	k1, id1 := runKeyOf(t, m1), secrets.KeyID(m1)
	a, out := keyHolder(t, "agt_1", Config{})
	a.onOrgKey(copyFor(t, a, m1, false))
	a.onOrgKey(copyFor(t, a, m2, false))
	if !slices.Contains(a.hello().GetCapabilities(), "org-key-retire") {
		t.Fatalf("does not declare org-key-retire: %v", a.hello().GetCapabilities())
	}
	if r := retire(t, a, out, id1); r.GetRefused() != "" {
		t.Fatalf("refused %q", r.GetRefused())
	}
	if a.orgKeys().find(id1) != nil || a.orgKeys().cur().id() != secrets.KeyID(m2) {
		t.Fatal("still holds the retired key, or lost the current one")
	}
	saved, err := a.cfg.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !saved.RetiredOrgKey(id1) || saved.KnowsOrgKey(id1) {
		t.Fatalf("saved %v %v %q", saved.RetiredOrgKeyIDs, saved.OrgKeyIDs, saved.OrgKeyID)
	}
	if r := sealedCompute(t, a, "after", k1); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("data under the retired key: %v", r)
	}

	// A repeat, and a key it never held, are acknowledged.
	if r := retire(t, a, out, id1); r.GetRefused() != "" {
		t.Fatalf("a repeat refused %q", r.GetRefused())
	}
	if r := retire(t, a, out, secrets.KeyID(secrets.NewOrgKey())); r.GetRefused() != "" {
		t.Fatalf("an unknown key refused %q", r.GetRefused())
	}
	if r := retire(t, a, out, "not-a-key-id"); r.GetRefused() != retireInvalid {
		t.Fatalf("a malformed id: %q", r.GetRefused())
	}

	// Every later copy is refused and recorded, earlier or as current, and it is wrapped for nobody.
	a.onOrgKey(copyFor(t, a, m1, true))
	a.onOrgKey(copyFor(t, a, m1, false))
	if what := refusal(out); what == "" || a.orgKeys().find(id1) != nil || a.orgKeys().cur().id() != secrets.KeyID(m2) {
		t.Fatal("took a copy of the retired key")
	}
	other, _ := newAgent(t, "agt_2", Config{})
	spki, _ := other.state.EncryptionPublicKey()
	a.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki, KeyId: id1})
	if len(out) != 0 {
		t.Fatal("shared the retired key")
	}

	// A copy checked just before the retirement was saved is not installed after it.
	if err := a.addEarlierOrgKey(m1); !errors.Is(err, errRetiredOrgKey) {
		t.Fatalf("installed the retired key as earlier: %v", err)
	}
	if err := a.setOrgKey(m1); !errors.Is(err, errRetiredOrgKey) {
		t.Fatalf("installed the retired key as current: %v", err)
	}
	a.rememberOrgKey(id1)
	if a.orgKeys().find(id1) != nil || a.state.KnowsOrgKey(id1) {
		t.Fatal("holds or remembers the retired key")
	}
}

func TestTheCurrentAndTheRotatingKeyAreKept(t *testing.T) {
	m1 := secrets.NewOrgKey()
	a, out := keyHolder(t, "agt_1", Config{})
	a.onOrgKey(copyFor(t, a, m1, false))
	if r := retire(t, a, out, secrets.KeyID(m1)); r.GetRefused() != retireCurrent || a.orgKeys().cur() == nil {
		t.Fatalf("the current key: refused %q", r.GetRefused())
	}
	a.onRotateOrgKey(&agentv2.RotateOrgKey{KeyId: secrets.KeyID(m1)})
	made := wrapped(t, out)
	if r := retire(t, a, out, made.GetKeyId()); r.GetRefused() != retireRotating {
		t.Fatalf("the rotating key: refused %q", r.GetRefused())
	}
	a.onOrgKey(&agentv2.OrgKey{AgentId: made.GetAgentId(), KeyId: made.GetKeyId(), Wrapped: made.GetWrapped()})
	if a.orgKeys().cur().id() != made.GetKeyId() {
		t.Fatal("the rotated key did not become current")
	}
	if a.state.RetiredOrgKey(made.GetKeyId()) || a.state.RetiredOrgKey(secrets.KeyID(m1)) {
		t.Fatal("a refused retirement was saved")
	}
}

// A retirement that reaches a node after a restart, and copies of the key after another one.
func TestARetirementSurvivesARestart(t *testing.T) {
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	id1 := secrets.KeyID(m1)
	first, _ := keyHolder(t, "agt_1", Config{})
	first.onOrgKey(copyFor(t, first, m1, false))
	first.onOrgKey(copyFor(t, first, m2, false))
	store := first.cfg.Store
	if err := store.Save(first.state); err != nil {
		t.Fatal(err)
	}

	a, out := restarted(t, store, Config{})
	a.onOrgKey(copyFor(t, a, m2, false))
	a.onOrgKey(copyFor(t, a, m1, true))
	if a.orgKeys().find(id1) == nil {
		t.Fatal("did not take the earlier key after the restart")
	}
	if r := retire(t, a, out, id1); r.GetRefused() != "" || a.orgKeys().find(id1) != nil {
		t.Fatalf("after a restart: refused %q", r.GetRefused())
	}

	b, out := restarted(t, store, Config{})
	b.onOrgKey(copyFor(t, b, m2, false))
	b.onOrgKey(copyFor(t, b, m1, true))
	if what := refusal(out); what == "" || b.orgKeys().find(id1) != nil {
		t.Fatal("took a copy of a key retired before the restart")
	}
	if r := retire(t, b, out, id1); r.GetRefused() != "" {
		t.Fatalf("a repeat after a restart refused %q", r.GetRefused())
	}
}

// historyBlob waits for the run history record of task id and returns its single blob.
func historyBlob(t *testing.T, h *history.Store, id string) *agentv2.SealedData {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec, ok, err := h.Get(id, 1)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			if len(rec.Sealed) != 1 {
				t.Fatalf("record %v", rec)
			}
			for _, raw := range rec.Sealed {
				var d agentv2.SealedData
				if err := proto.Unmarshal(raw, &d); err != nil {
					t.Fatal(err)
				}
				return &d
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no history record for %s", id)
	return nil
}

func TestRetiringMovesTheRunHistory(t *testing.T) {
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	k1, k2 := runKeyOf(t, m1), runKeyOf(t, m2)
	h, err := history.Open(filepath.Join(t.TempDir(), "history"), history.DefaultKeepDays, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, out := keyHolder(t, "agt_1", Config{History: h})
	_ = a.setOrgKey(m1)
	sealedCompute(t, a, "old", k1)
	if d := historyBlob(t, h, "old"); d.GetKeyId() != k1.ID() {
		t.Fatalf("recorded under %s", d.GetKeyId())
	}
	_ = a.setOrgKey(m2)
	if r := retire(t, a, out, k1.ID()); r.GetRefused() != "" {
		t.Fatalf("refused %q", r.GetRefused())
	}
	d := historyBlob(t, h, "old")
	if plain, err := rundata.Open(k2, d); err != nil || string(plain) != `1` {
		t.Fatalf("the moved record opens to %q, %v", plain, err)
	}
}

// With no current key the history cannot move: the key is forgotten all the same and the
// records stay as they are.
func TestRetiringWithNoCurrentKeyLeavesTheHistory(t *testing.T) {
	m1 := secrets.NewOrgKey()
	k1 := runKeyOf(t, m1)
	h, err := history.Open(filepath.Join(t.TempDir(), "history"), history.DefaultKeepDays, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, out := keyHolder(t, "agt_1", Config{History: h})
	_ = a.setOrgKey(m1)
	sealedCompute(t, a, "old", k1)
	before := historyBlob(t, h, "old")
	ring, _ := newOrgKey(m1)
	a.mu.Lock()
	a.keys = (*keyring)(nil).withEarlier(ring)
	a.mu.Unlock()
	if r := retire(t, a, out, k1.ID()); r.GetRefused() != "" || a.orgKeys() != nil {
		t.Fatalf("refused %q, or kept the key", r.GetRefused())
	}
	if after := historyBlob(t, h, "old"); !proto.Equal(before, after) {
		t.Fatal("the record changed")
	}
}
