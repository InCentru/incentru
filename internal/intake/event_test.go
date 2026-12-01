// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package intake

import "testing"

func TestRunMapsAPollEvent(t *testing.T) {
	declared := []any{map[string]any{"name": "email", "type": "string"}}
	event := []byte(`{"id":"7","user":{"mail":"a@example.test"}}`)
	got, err := Run(Spec{Mode: ModeEvent, Inputs: declared, InputMap: map[string]any{"email": "user.mail"}}, event)
	if err != nil || len(got) != 1 || got[0].Inputs["email"] != "a@example.test" || len(got[0].Inputs) != 1 {
		t.Fatalf("mapped: %v %v", got, err)
	}
	// With no input map the event goes under payload.
	got, err = Run(Spec{Mode: ModeEvent, Inputs: []any{}}, event)
	if err != nil || len(got) != 1 {
		t.Fatalf("unmapped: %v %v", got, err)
	}
	if p, _ := got[0].Inputs[PayloadInput].(map[string]any); p["id"] != "7" {
		t.Fatalf("unmapped inputs %v", got[0].Inputs)
	}
	if _, err := Run(Spec{Mode: ModeEvent}, []byte(`not json`)); Message(err) != NotOpened {
		t.Fatalf("not JSON: %v", err)
	}
}
