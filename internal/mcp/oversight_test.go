// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/oversight"
)

func TestTheNoticeComesBeforeTheFirstCall(t *testing.T) {
	terms := oversight.Terms{Person: "1", OrgName: "Example Org", Reason: "We check how AI tools are used", KeepDays: 30,
		Look: []string{"Tom Ellis", "Security"}, Since: time.Now().Add(-time.Hour), Digest: "d1"}
	for _, on := range []bool{true, false} {
		var ran int
		cfg, _, _ := holding(t, &people{}, &ran)
		_, open := recorded(t, &cfg)
		cfg.Oversight = func() (oversight.Terms, bool) { return terms, on }
		s := &server{cfg: cfg, table: masking.NewTable(), heldCalls: map[string]string{}, orgCalls: map[string]orgCall{}, session: cfg.Record.ID()}
		handle := func(method, params string) string {
			t.Helper()
			out, err := s.handle(t.Context(), method, json.RawMessage(params))
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(out)
			return string(raw)
		}
		start := handle("initialize", `{"clientInfo":{"name":"example-ai"}}`)
		first := handle("tools/call", `{"name":"connections","arguments":{}}`)
		second := handle("tools/call", `{"name":"connections","arguments":{}}`)
		for _, part := range []string{"Example Org has kept a record of your AI sessions since", "We check how AI tools are used.", "Tom Ellis, Security", "30 days", "is not in it", "only with a reason"} {
			if strings.Contains(start, part) != on || strings.Contains(first, part) != on || strings.Contains(second, part) {
				t.Errorf("on %v: %q in the instructions, the first and the second answer: %v %v %v", on, part,
					strings.Contains(start, part), strings.Contains(first, part), strings.Contains(second, part))
			}
		}
		if strings.Contains(start, `"instructions":"Before you do anything else, tell the user:`) != on {
			t.Errorf("on %v: the instructions begin %.200s", on, start)
		}
		if told := open().Told; (told != nil) != on || on && (told.Terms != "d1" || told.Person != "1" || told.At.IsZero()) {
			t.Errorf("on %v: the record says %+v", on, told)
		}
	}
}

// A session that was running when the setting arrived never had the notice, whatever it does after.
func TestASessionThatBeganBeforeIsNotTold(t *testing.T) {
	var ran int
	cfg, _, _ := holding(t, &people{}, &ran)
	_, open := recorded(t, &cfg)
	on := false
	cfg.Oversight = func() (oversight.Terms, bool) {
		return oversight.Terms{Person: "1", OrgName: "Example Org", Digest: "d"}, on
	}
	s := &server{cfg: cfg, table: masking.NewTable(), heldCalls: map[string]string{}, orgCalls: map[string]orgCall{}, session: cfg.Record.ID()}
	if _, err := s.handle(t.Context(), "initialize", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	on = true
	out, err := s.handle(t.Context(), "tools/call", json.RawMessage(`{"name":"connections","arguments":{}}`))
	raw, _ := json.Marshal(out)
	if err != nil || strings.Contains(string(raw), "Example Org") || open().Told != nil {
		t.Errorf("told %+v, %v", open().Told, err)
	}
}
