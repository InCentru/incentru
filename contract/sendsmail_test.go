// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import "testing"

func TestSendsMail(t *testing.T) {
	module := func(fields []Field, inputs ...string) *Module {
		props := map[string]any{}
		for _, k := range inputs {
			props[k] = map[string]any{"type": "string"}
		}
		m := &Module{Actions: map[string]*Action{"send": {InputSchema: map[string]any{"properties": props}}}}
		m.Connection.Fields = fields
		return m
	}
	from := []Field{{Key: MailFrom}}
	if !module(nil, "to", "subject", "body").SendsMail(nil) {
		t.Error("a system that sends mail does not")
	}
	if module(nil, "message", "title").SendsMail(nil) || (&Module{}).SendsMail(nil) {
		t.Error("a system that posts messages sends mail")
	}
	if m := module(from, "to", "subject", "body"); m.SendsMail(map[string]any{MailFrom: " "}) || !m.SendsMail(map[string]any{MailFrom: "ada@example.org"}) {
		t.Error("the address to send from decides")
	}
}
