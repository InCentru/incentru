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
