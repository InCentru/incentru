// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"context"
	"errors"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestRefreshIndexesAndNoticesChanges(t *testing.T) {
	s := testStore(t)
	spec := &contract.Index{Kinds: []contract.IndexKind{
		{Kind: "person", Label: "Customers", Action: "customers", Rows: "out.rows",
			Fields: map[string]string{"id": "row.id", "title": "row.name", "email": "row.email"}},
		{Kind: "product", Label: "Products", Action: "products", Rows: "out.rows",
			Fields: map[string]string{"id": "row.sku", "title": "row.name"},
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
	unlock, _ := s.TryLock()
	defer unlock()
	if err := r.Refresh(context.Background(), ""); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second refresh at once: %v", err)
	}
}
