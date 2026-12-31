// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

func TestASearcherHoldsOnlyWhatSomebodyMaySee(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore(t.TempDir(), env)
	for _, s := range []*Snapshot{
		{Conn: "c1", ConnName: "shop", Accounts: []Account{{ID: "u1", Name: "Mei Chen"}},
			Groups: []Group{{ID: "g1", Name: "Packers", Members: []string{"u1"}}}, Records: []Record{{Kind: "order", ID: "7", Title: "Mei order"}},
			Labels: map[string]string{"order": "Orders"}},
		{Conn: "c2", ConnName: "vault", Accounts: []Account{{ID: "u2", Name: "Mei Vault"}}}} {
		if err := st.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	c := &Cache{Store: st}
	count := func(sees func(string) (Kinds, bool)) (people, groups, records int) {
		t.Helper()
		s, err := c.SearcherOf(sees)
		if err != nil {
			t.Fatal(err)
		}
		for _, snap := range s.Snaps {
			people, groups, records = people+len(snap.Accounts), groups+len(snap.Groups), records+len(snap.Records)
		}
		return people, groups, records
	}
	for name, x := range map[string]struct {
		sees                    func(string) (Kinds, bool)
		people, groups, records int
	}{
		"everything":       {func(string) (Kinds, bool) { return nil, true }, 2, 1, 1},
		"one system":       {func(id string) (Kinds, bool) { return nil, id == "c1" }, 1, 1, 1},
		"its people":       {func(id string) (Kinds, bool) { return Kinds{KindKey("person", ""): true}, id == "c1" }, 1, 0, 0},
		"nothing of it":    {func(id string) (Kinds, bool) { return Kinds{}, id == "c1" }, 0, 0, 0},
		"everything again": {func(string) (Kinds, bool) { return nil, true }, 2, 1, 1},
	} {
		if p, g, r := count(x.sees); p != x.people || g != x.groups || r != x.records {
			t.Errorf("%s: %d people, %d groups, %d records", name, p, g, r)
		}
	}
}

func TestIdleCacheKeepsSearchersUntilTheLastLookupExpires(t *testing.T) {
	st := NewStore(t.TempDir(), nil)
	synctest.Test(t, func(t *testing.T) {
		cache := &Cache{Store: st, Idle: time.Minute}
		kept := func() int {
			cache.mu.Lock()
			defer cache.mu.Unlock()
			return len(cache.kept)
		}
		first, err := cache.Searcher(nil)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(45 * time.Second)
		if next, err := cache.Searcher(nil); err != nil || next != first {
			t.Fatalf("searcher not reused: %v", err)
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if kept() != 1 {
			t.Fatal("expired before a minute of inactivity")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if kept() != 0 {
			t.Fatal("idle cache still holds the searcher")
		}
	})
}
