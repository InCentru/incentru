// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"context"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/doing"
)

func TestStoppingAReadKeepsTheListsReadBeforeIt(t *testing.T) {
	list := func(kind, action string) contract.IndexKind {
		return contract.IndexKind{Kind: kind, Label: kind, Action: action, Rows: "out.rows",
			Fields: map[string]string{"id": "row.id", "title": "row.name"}}
	}
	spec := &contract.Index{Kinds: []contract.IndexKind{list("person", "people"), list("group", "groups")}}
	for _, byPerson := range []bool{true, false} {
		s := testStore(t)
		ctx, closeProgram := context.WithCancel(t.Context())
		waits := true
		r := &Refresher{Store: s, Activity: t.TempDir(),
			Conns: func() ([]Conn, error) { return []Conn{{ID: "c1", Name: "Directory", Spec: spec}}, nil },
			Read: func(ctx context.Context, _ Conn, action string, _ map[string]any) (map[string]any, error) {
				if action == "groups" && waits {
					if now, _ := doing.Snapshot(ctx, s.State, ""); len(now) != 1 {
						t.Errorf("under way: %+v", now)
					} else if !byPerson {
						closeProgram()
					} else if !doing.Stop(s.State, now[0].ID) {
						t.Error("the read cannot be stopped")
					}
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return map[string]any{"rows": []any{map[string]any{"id": "1", "name": "Ada Example"}}}, nil
			}}
		_ = r.Refresh(ctx, "Directory")
		closeProgram()
		st := s.Statuses()["c1"]
		if st.State != StateFailed || (st.Error == doing.ErrStopped.Error()) != byPerson {
			t.Fatalf("stopped by a person %v: %+v", byPerson, st)
		}
		if byPerson && st.People != 1 {
			t.Fatalf("the list read before the stop is gone: %+v", st)
		}
		waits = false
		if err := r.Refresh(t.Context(), "Directory"); err != nil {
			t.Fatal(err)
		}
		if st = s.Statuses()["c1"]; st.State != StateIdle || st.People != 1 || st.Groups != 1 {
			t.Fatalf("read again: %+v", st)
		}
	}
}

func TestAStoppedSearchFindsNothing(t *testing.T) {
	s := NewSearcher([]*Snapshot{{Conn: "c1", ConnName: "Directory", Accounts: []Account{{ID: "1", Name: "Ada Example"}}}}, nil)
	if a := s.AskContext(t.Context(), "ada", Options{}); a.Total != 1 {
		t.Fatalf("found %+v", a)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	for _, q := range []string{"ada", "adda", ""} {
		if a := s.AskContext(ctx, q, Options{List: true}); a.Total != 0 || len(a.Groups) != 0 {
			t.Errorf("%q still found %+v", q, a)
		}
	}
}
