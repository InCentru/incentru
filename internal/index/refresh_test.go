// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestRefreshIndexesAndNoticesChanges(t *testing.T) {
	s := testStore(t)
	spec := &contract.Index{Kinds: []contract.IndexKind{
		{Kind: "person", Label: "Customers", Action: "customers", Rows: "out.rows",
			Fields: map[string]string{"id": "row.id", "title": "row.name", "email": "row.email"}},
		{Kind: "product", Label: "Products", Action: "products", Rows: "out.rows",
			Fields: map[string]string{"id": "row.sku", "title": "row.name", "ref": "row.price", "within": "row.name"},
			Facts:  []contract.IndexFact{{Label: "Price", Value: "row.price"}}},
	}}
	price := 10.0
	r := &Refresher{Store: s, Activity: t.TempDir(),
		Conns: func() ([]Conn, error) {
			return []Conn{{ID: "c1", Name: "Shop", Connector: "shop", Spec: spec}, {ID: "c2", Name: "Mail", Connector: "smtp"}}, nil
		},
		Read: func(_ context.Context, _ Conn, action string, _ map[string]any) (map[string]any, error) {
			if action == "customers" {
				return map[string]any{"rows": []any{map[string]any{"id": "1", "name": "Ada Example", "email": "ada@example.org"}}}, nil
			}
			return map[string]any{"rows": []any{map[string]any{"sku": "MUG-1", "name": "Blue mug", "price": price}}}, nil
		}}
	if err := r.Refresh(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	st := s.Statuses()
	if st["c1"].State != StateIdle || st["c1"].People != 1 || st["c1"].Records != 1 || st["c2"].State != StateUnsupported {
		t.Fatalf("status: %+v", st)
	}
	price = 12
	if err := r.Refresh(context.Background(), "Shop"); err != nil {
		t.Fatal(err)
	}
	evs := s.Events(st["c1"].Last.Add(-overlap))
	if len(evs) != 1 || evs[0].Kind != FactChanged || evs[0].Fact != "Price" || evs[0].Before != "10" || evs[0].After != "12" {
		t.Fatalf("events: %+v", evs)
	}
	if snap, err := s.Load("c1"); err != nil || snap.Records[0].Ref != "12" || snap.Records[0].Within != snap.Records[0].Title {
		t.Fatalf("the ref or the within is not kept: %+v %v", snap, err)
	}
	unlock, _ := s.TryLock()
	defer unlock()
	if err := r.Refresh(context.Background(), ""); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second refresh at once: %v", err)
	}
}

func TestASystemJustAddedIsReadWithinSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var conns []Conn
		var saved time.Time
		s := testStore(t)
		r := &Refresher{Store: s, Activity: t.TempDir(),
			Changed: func() time.Time {
				mu.Lock()
				defer mu.Unlock()
				return saved
			},
			Conns: func() ([]Conn, error) {
				mu.Lock()
				defer mu.Unlock()
				return conns, nil
			},
			Read: func(context.Context, Conn, string, map[string]any) (map[string]any, error) {
				return map[string]any{"rows": []any{map[string]any{"id": "1", "name": "Ada Example"}}}, nil
			}}
		ctx, cancel := context.WithCancel(t.Context())
		go r.Run(ctx)
		time.Sleep(10*time.Second + time.Millisecond)
		mu.Lock()
		saved = time.Now()
		conns = []Conn{{ID: "c1", Name: "Shop", Connector: "shop", Spec: &contract.Index{Kinds: []contract.IndexKind{
			{Kind: "person", Label: "Customers", Action: "customers", Rows: "out.rows", Fields: map[string]string{"id": "row.id", "title": "row.name"}}}}}}
		mu.Unlock()
		time.Sleep(lookEvery)
		synctest.Wait()
		if st := s.Statuses()["c1"]; st.State != StateIdle || st.People != 1 {
			t.Errorf("after %s: %+v", lookEvery, st)
		}
		cancel()
		synctest.Wait()
	})
}

func TestRefreshListsAKindTwiceAndKeepsWhatItMayNotRead(t *testing.T) {
	s := testStore(t)
	kind := func(kind, label, action string) contract.IndexKind {
		return contract.IndexKind{Kind: kind, Label: label, Action: action, Rows: "out.rows",
			Fields: map[string]string{"id": "row.id", "title": "row.title"}}
	}
	spec := &contract.Index{Kinds: []contract.IndexKind{
		kind("issue", "Issues", "issues"), kind("issue", "Merge requests", "merges"), kind("product", "Products", "products")}}
	rows := map[string][]string{"issues": {"1", "2"}, "merges": {"1"}, "products": {"P1"}}
	fail := map[string]agentv2.ErrorCode{}
	now := time.Now().UTC().Add(-24 * time.Hour)
	r := &Refresher{Store: s, Activity: t.TempDir(), Now: func() time.Time { return now },
		Conns: func() ([]Conn, error) { return []Conn{{ID: "c1", Name: "Code", Connector: "code", Spec: spec}}, nil },
		Read: func(_ context.Context, _ Conn, action string, _ map[string]any) (map[string]any, error) {
			if code, ok := fail[action]; ok {
				return nil, &connector.Error{Code: code, Message: "refused"}
			}
			var out []any
			for _, id := range rows[action] {
				out = append(out, map[string]any{"id": id, "title": action + " " + id})
			}
			return map[string]any{"rows": out}, nil
		}}
	refresh := func() Status {
		t.Helper()
		now = now.Add(3 * time.Hour) // past fullEvery, so each refresh reads everything
		_ = r.Refresh(context.Background(), "")
		return s.Statuses()["c1"]
	}
	if st := refresh(); st.State != StateIdle || st.Records != 4 || len(st.Unread) != 0 {
		t.Fatalf("first refresh: %+v", st)
	}
	snap, _ := s.Load("c1")
	if len(snap.Entries) != 3 || snap.Records[2].Entry != "Merge requests" || snap.Records[0].Entry != "" {
		t.Fatalf("snapshot: %+v", snap)
	}

	// Products are refused and an issue and the merge request with the same id go away.
	fail["products"] = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
	rows["issues"], rows["merges"] = []string{"1"}, nil
	st := refresh()
	if st.State != StateIdle || st.Records != 2 || len(st.Unread) != 1 || st.Unread[0].Label != "Products" || st.Unread[0].Code != "permission_denied" {
		t.Fatalf("a refused kind: %+v", st)
	}
	var removed []string
	for _, e := range s.Events(time.Time{}) {
		if e.Kind != Removed {
			t.Errorf("unexpected event %+v", e)
		}
		removed = append(removed, e.Item.Kind+"/"+e.Item.Entry+"/"+e.Item.ID)
	}
	if len(removed) != 2 || removed[0] != "issue//2" || removed[1] != "issue/Merge requests/1" {
		t.Fatalf("removed: %v", removed)
	}

	// Every kind refused is a failure: the credentials are wrong.
	fail["issues"] = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
	fail["merges"] = agentv2.ErrorCode_ERROR_CODE_NOT_FOUND
	if st := refresh(); st.State != StateFailed {
		t.Fatalf("every kind refused: %+v", st)
	}

	// Any other error fails the refresh.
	fail = map[string]agentv2.ErrorCode{"merges": agentv2.ErrorCode_ERROR_CODE_TRANSIENT}
	if st := refresh(); st.State != StateFailed {
		t.Fatalf("a transient error: %+v", st)
	}
}

func TestRefreshNoticesOnceWhatLeavesAListReadWhole(t *testing.T) {
	entry := func(kind string) contract.IndexKind {
		return contract.IndexKind{Kind: kind, Label: kind, Action: kind, Rows: "out.rows", Fields: map[string]string{"id": "row"}}
	}
	changed, recent := entry("issue"), entry("message")
	changed.Since = &contract.IndexSince{Input: "since"}
	recent.Partial = "true"
	spec := &contract.Index{Kinds: []contract.IndexKind{
		entry("person"), entry("group"), entry("product"), changed, recent, entry("order")}}
	left := map[string]bool{}
	now := time.Now().UTC().Add(-24 * time.Hour)
	s := testStore(t)
	r := &Refresher{Store: s, Activity: t.TempDir(), Now: func() time.Time { return now },
		Conns: func() ([]Conn, error) { return []Conn{{ID: "c1", Name: "Shop", Connector: "shop", Spec: spec}}, nil },
		Read: func(_ context.Context, _ Conn, action string, in map[string]any) (map[string]any, error) {
			rows := []any{"1", "2"}
			if left[action] {
				rows = rows[:1]
			}
			if _, ok := in["since"]; ok {
				rows = nil
			}
			return map[string]any{"rows": rows, "more": action == "order"}, nil // only the newest orders
		}}
	removed := func(after time.Duration) string {
		t.Helper()
		from := now.Add(time.Second)
		now = now.Add(after)
		if err := r.Refresh(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range s.Events(from) {
			out = append(out, e.Item.Kind+" "+e.Item.ID+" "+e.Kind)
		}
		return strings.Join(out, ", ")
	}
	removed(0)
	for _, k := range spec.Kinds {
		left[k.Kind] = true
	}
	if got := removed(10 * time.Minute); got != "person 2 removed, group 2 removed, product 2 removed" {
		t.Errorf("within two hours of a full refresh: %q", got)
	}
	if got := removed(10 * time.Minute); got != "" {
		t.Errorf("noticed again: %q", got)
	}
	if got := removed(3 * time.Hour); got != "issue 2 removed" {
		t.Errorf("at a full refresh: %q", got)
	}
	if got := removed(3 * time.Hour); got != "" {
		t.Errorf("noticed again at a full refresh: %q", got)
	}
}

func TestRefreshCutAtTheLimitNoticesRemovalsFromTheListsBeforeIt(t *testing.T) {
	entry := func(kind string) contract.IndexKind {
		return contract.IndexKind{Kind: kind, Label: kind, Action: kind, Rows: "out.rows", Fields: map[string]string{"id": "row"}}
	}
	spec := &contract.Index{Kinds: []contract.IndexKind{entry("product"), entry("order")}}
	rows := map[string][]any{"product": {"1", "2"}, "order": {"1", "2"}}
	now := time.Now().UTC().Add(-time.Hour)
	s := testStore(t)
	r := &Refresher{Store: s, Activity: t.TempDir(), Now: func() time.Time { return now },
		Conns: func() ([]Conn, error) {
			return []Conn{{ID: "c1", Name: "Shop", Connector: "shop", Spec: spec, Limit: 4}}, nil
		},
		Read: func(_ context.Context, _ Conn, action string, _ map[string]any) (map[string]any, error) {
			return map[string]any{"rows": rows[action]}, nil
		}}
	for range 2 {
		now = now.Add(10 * time.Minute)
		if err := r.Refresh(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		rows = map[string][]any{"product": {"1"}, "order": {"3", "4", "5", "1"}}
	}
	got := kinds(s.Events(time.Time{}))
	if got["product removed"] != 1 || got["order removed"] != 0 {
		t.Fatalf("events: %v", got)
	}
}

func TestRefreshListsAnEntryWholeAfterItWasRefused(t *testing.T) {
	s := testStore(t)
	spec := &contract.Index{Kinds: []contract.IndexKind{
		{Kind: "issue", Label: "Issues", Action: "issues", Rows: "out.rows", Since: &contract.IndexSince{Input: "since"},
			Fields: map[string]string{"id": "row.id"}},
		{Kind: "product", Label: "Products", Action: "products", Rows: "out.rows", Fields: map[string]string{"id": "row.id"}}}}
	refused, sinces := false, []bool{}
	now := time.Now().UTC()
	r := &Refresher{Store: s, Activity: t.TempDir(), Now: func() time.Time { return now },
		Conns: func() ([]Conn, error) { return []Conn{{ID: "c1", Name: "Code", Connector: "code", Spec: spec}}, nil },
		Read: func(_ context.Context, _ Conn, action string, in map[string]any) (map[string]any, error) {
			if action == "issues" {
				if refused {
					return nil, &connector.Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, Message: "refused"}
				}
				_, ok := in["since"]
				sinces = append(sinces, ok)
			}
			return map[string]any{"rows": []any{map[string]any{"id": "1"}}}, nil
		}}
	for _, refuse := range []bool{false, false, true, false, false} {
		refused = refuse
		now = now.Add(10 * time.Minute) // within fullEvery: incremental where it can be
		if err := r.Refresh(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
	}
	// Full, incremental, (refused), whole again after the refusal, incremental.
	if want := []bool{false, true, false, true}; !slices.Equal(sinces, want) {
		t.Fatalf("since given: %v, want %v", sinces, want)
	}
}

func TestWhenReadsDirectoryTimesAndOffsetsWithoutAColon(t *testing.T) {
	for _, raw := range []string{
		"2026-01-05T09:00:00.000+0000",
		"2026-01-05T11:00:00+0200",
		"20260105090000Z",
		"20260105090000.0Z",
		"20260105040000-0500",
		"20260105110000.0+0200",
	} {
		want := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
		if got := when(raw); !got.Equal(want) {
			t.Errorf("when(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestGroupsAreWholeOnlyWhenEveryMemberListWasRead(t *testing.T) {
	spec := &contract.Index{Kinds: []contract.IndexKind{
		{Kind: "person", Label: "People", Action: "people", Rows: "out.rows", Fields: map[string]string{"id": "row"}},
		{Kind: "group", Label: "Groups", Action: "groups", Rows: "out.rows", Fields: map[string]string{"id": "row"},
			Members: &contract.IndexMembers{Action: "members", Input: map[string]string{"group": "group.id"}, Rows: "out.rows", Member: "row"}},
	}}
	for name, c := range map[string]struct {
		groups  int
		refused string
		whole   bool
	}{
		"every list read":            {2, "", true},
		"one list refused":           {2, "g1", false},
		"more groups than are asked": {maxGroupsWithMembers + 1, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := testStore(t)
			r := &Refresher{Store: s, Activity: t.TempDir(),
				Conns: func() ([]Conn, error) {
					return []Conn{{ID: "c1", Name: "Directory", Connector: "directory", Spec: spec}}, nil
				},
				Read: func(_ context.Context, _ Conn, action string, in map[string]any) (map[string]any, error) {
					rows := []any{"ada"}
					switch {
					case action == "groups":
						rows = nil
						for i := range c.groups {
							rows = append(rows, fmt.Sprintf("g%d", i))
						}
					case action == "members" && in["group"] == c.refused:
						return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "refused")
					}
					return map[string]any{"rows": rows}, nil
				}}
			if err := r.Refresh(context.Background(), ""); err != nil {
				t.Fatal(err)
			}
			snap, err := s.Load("c1")
			if err != nil || !snap.PeopleWhole() || snap.GroupsWhole() != c.whole {
				t.Fatalf("%v %+v", err, snap)
			}
		})
	}
}
