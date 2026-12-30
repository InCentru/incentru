// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

func TestWithActions(t *testing.T) {
	m := &Module{Key: "tickets", Actions: map[string]*Action{"list": {ReadOnly: true}}}
	added := &Action{Title: "Reopen a ticket", Classes: map[string]string{"state": ClassOrganisational, "name": ClassPersonal}}
	out := m.WithActions(map[string]*Action{"own_reopen": added})
	if len(m.Actions) != 1 || out.Official() != m || m.Official() != m {
		t.Fatalf("the integration itself changed: %v", m.ActionKeys())
	}
	own := out.Actions["own_reopen"]
	if own == nil || !own.Own || out.Actions["list"].Own {
		t.Fatalf("the added action is not marked, or the integration's is: %+v", out.Actions)
	}
	if own.Classes["state"] != "" || own.Classes["name"] != ClassPersonal {
		t.Errorf("classes %v: an added action cannot say that a field identifies nobody", own.Classes)
	}
	if added.Own || added.Classes["state"] != ClassOrganisational {
		t.Errorf("the action as written changed: %+v", added)
	}
	if again := out.WithActions(nil); again.Official() != m || again.Actions["own_reopen"] != nil {
		t.Errorf("taking the added actions away left %v", again.ActionKeys())
	}
}

func TestParseAction(t *testing.T) {
	a, err := ParseAction([]byte(`{"title":"Reopen","input_schema":{"type":"object","properties":{"b":{},"a":{}}}}`))
	if err != nil || strings.Join(a.InputOrder, " ") != "b a" {
		t.Fatalf("got %+v, %v", a, err)
	}
	for _, raw := range []string{``, `null`, `[]`, `{"title":"x"} {}`, `{"titel":"x"}`, `{"title":"x","own":true}`,
		`{"title":"x","classes":{"a":"secretish"}}`} {
		if a, err := ParseAction([]byte(raw)); err == nil {
			t.Errorf("%s: read as %+v", raw, a)
		}
	}
}
