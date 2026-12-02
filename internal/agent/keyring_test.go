// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// orgKey is the current org key's envelope, or nil.
func (a *Agent) orgKey() *secrets.Envelope {
	if k := a.orgKeys().cur(); k != nil {
		return k.env
	}
	return nil
}

// runDataKey is the current org key as run data uses it, or nil.
func (a *Agent) runDataKey() *rundata.Key {
	if k := a.orgKeys().cur(); k != nil {
		return k.run
	}
	return nil
}

func mustOrgKey(t *testing.T) *orgKey {
	t.Helper()
	k, err := newOrgKey(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKeyringWithCurrentKeepsTheOldKeyOpenable(t *testing.T) {
	k1, k2 := mustOrgKey(t), mustOrgKey(t)
	r1 := (*keyring)(nil).withCurrent(k1)
	b1, err := rundata.Seal(k1.run, []byte(`"one"`))
	if err != nil {
		t.Fatal(err)
	}
	r2 := r1.withCurrent(k2)
	if r2.cur() != k2 || r2.find(k1.id()) != k1 || r1.cur() != k1 || r1.find(k2.id()) != nil {
		t.Fatal("withCurrent did not make k2 current with k1 earlier, or changed the old ring")
	}
	if got, err := r2.open(b1); err != nil || string(got) != `"one"` {
		t.Fatalf("open under the earlier key = %q, %v", got, err)
	}
	// Making an earlier key current again moves it out of the earlier keys.
	r3 := r2.withCurrent(k1)
	if r3.cur() != k1 || r3.earlier[k1.id()] != nil || r3.find(k2.id()) != k2 {
		t.Fatal("withCurrent did not swap the keys")
	}
}

func TestKeyringWithEarlierNeverReplacesTheCurrentKey(t *testing.T) {
	k1, k2 := mustOrgKey(t), mustOrgKey(t)
	r := (*keyring)(nil).withCurrent(k2)
	if got := r.withEarlier(k2); got.cur() != k2 || len(got.earlier) != 0 {
		t.Fatal("an earlier copy of the current key changed the ring")
	}
	r = r.withEarlier(k1)
	if r.cur() != k2 || r.find(k1.id()) != k1 {
		t.Fatal("withEarlier did not keep k1 beside the current k2")
	}
	only := (*keyring)(nil).withEarlier(k1)
	if only.cur() != nil || only.find(k1.id()) != k1 || only.empty() {
		t.Fatal("a ring with only an earlier key")
	}
}

func TestKeyringHolds(t *testing.T) {
	k1, k2 := mustOrgKey(t), mustOrgKey(t)
	b1, _ := rundata.Seal(k1.run, []byte(`1`))
	b2, _ := rundata.Seal(k2.run, []byte(`2`))
	blobs := map[string]*agentv2.SealedData{"a": b1, "b": b2}
	var none *keyring
	if none.holds(blobs) || none.holds(nil) {
		t.Fatal("a nil ring holds keys")
	}
	r := none.withCurrent(k2)
	if r.holds(blobs) {
		t.Fatal("holds is true for a blob under an unknown key")
	}
	if !r.withEarlier(k1).holds(blobs) {
		t.Fatal("holds is false with both keys")
	}
}

func TestKeyringSecretReferences(t *testing.T) {
	k1, k2 := mustOrgKey(t), mustOrgKey(t)
	old, err := k1.env.Put("connection/7/token", "abc")
	if err != nil {
		t.Fatal(err)
	}
	r := (*keyring)(nil).withCurrent(k1).withCurrent(k2)
	if name, value, err := r.Get(old); err != nil || name != "connection/7/token" || value != "abc" {
		t.Fatalf("Get under the earlier key = %q, %q, %v", name, value, err)
	}
	ref, err := r.Put("connection/7/token", "def")
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := secrets.RefKeyID(ref); id != k2.id() {
		t.Fatalf("Put wrote under %s, want the current key %s", id, k2.id())
	}
	other, _ := secrets.NewEnvelope(secrets.NewOrgKey())
	unknown, _ := other.Put("connection/7/token", "x")
	if _, _, err := r.Get(unknown); !errors.Is(err, secrets.ErrSecret) {
		t.Fatalf("Get under an unknown key = %v, want ErrSecret", err)
	}
	if _, err := (*keyring)(nil).withEarlier(k1).Put("n", "v"); !errors.Is(err, errSecretUnavailable) {
		t.Fatalf("Put with no current key = %v", err)
	}
}

func TestKeyringWithoutRemovesOnlyAnEarlierKey(t *testing.T) {
	k1, k2 := mustOrgKey(t), mustOrgKey(t)
	r := (*keyring)(nil).withCurrent(k1).withCurrent(k2)
	got := r.without(k1.id())
	if got.find(k1.id()) != nil || got.cur() != k2 {
		t.Fatal("without did not remove the earlier key alone")
	}
	if r.find(k1.id()) != k1 {
		t.Fatal("without changed the ring it was called on")
	}
	if r.without(k2.id()) != r || r.without("unknown") != r {
		t.Fatal("without removed the current key, or copied a ring it did not change")
	}
	if (*keyring)(nil).without(k1.id()) != nil {
		t.Fatal("without on no ring")
	}
}
