// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

func TestClientFieldClasses(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	recovery := []client.FieldClass{{Field: "PIN", Class: "credential", Why: "the API document marks it writeOnly"}}
	for _, name := range []string{"hr", "crm"} {
		edit := client.ConnectionEdit{New: true, Name: name, Connector: "echo"}
		if name == "hr" {
			edit.Classes = &recovery
		}
		if _, err := ops.SaveConnection(ctx, edit); err != nil {
			t.Fatal(err)
		}
	}
	v, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "masked",
		Classes: []client.ClassChoice{{Field: "Status", Class: "personal", Connection: "hr"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Classes) != 1 || v.Classes[0] != (client.ClassChoice{Field: "status", Class: "personal", Connection: "hr"}) {
		t.Fatalf("classes %+v", v.Classes)
	}
	find := func(fields []client.FieldClass, conn, field string) client.FieldClass {
		for _, f := range fields {
			if f.Connection == conn && f.Field == field {
				return f
			}
		}
		return client.FieldClass{}
	}
	if f := find(v.Fields, "hr", "status"); f.Class != "personal" || f.Source != "you" {
		t.Fatalf("status on hr: %+v", f)
	}
	if f := find(v.Fields, "crm", "status"); f.Class != "organisational" || f.Source != "built-in" {
		t.Fatalf("status on crm: %+v", f)
	}
	if f := find(v.Fields, "hr", "pin"); f.Class != "credential" || f.Source != "schema" {
		t.Fatalf("pin on hr: %+v", f)
	}
	// The preview follows an edit that is not saved.
	p, err := ops.MaskingPreview(ctx, client.MaskingEdit{Level: "masked",
		Classes: []client.ClassChoice{{Field: "status", Class: "identifier", Connection: "crm"}}})
	if err != nil {
		t.Fatal(err)
	}
	if f := find(p.Fields, "crm", "status"); f.Class != "identifier" || f.Source != "you" {
		t.Fatalf("preview status on crm: %+v", f)
	}
	for _, bad := range []client.ClassChoice{{Field: "x", Class: "secretish"}, {Field: "x", Class: "personal", Connection: "nowhere"}} {
		_, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "masked", Classes: []client.ClassChoice{bad}})
		wantProblem(t, err, http.StatusBadRequest)
	}
}
