// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"
)

func TestAnswersSayWhereToFindAPageOnAServer(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	rc, _, _, _ := revealConfig(t, p)
	cfg.Reveal, cfg.Link = rc.Reveal, rc.Link
	words := " (on office)"
	cfg.Place = func(page string) string { return words + "[" + page + "]" }
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "read_crm__find", find),
		func() { words = " (on lab)" },
		call(4, "read_crm__find", find),
		call(5, "crm__remove", removeAnn),
		call(6, "crm__remove", removeAnn),
		call(7, "show_user", `{"text":"Hello"}`))
	link := func(id float64) string {
		all := parts(t, got[id])
		return all[len(all)-1]
	}
	if s := link(2); !strings.HasSuffix(s, "/1 (on office)[sessions]") {
		t.Errorf("the first read: %q", s)
	}
	if s := link(3); !strings.HasSuffix(s, "/2") {
		t.Errorf("the words are repeated: %q", s)
	}
	if s := link(4); !strings.HasSuffix(s, "/3 (on lab)[sessions]") {
		t.Errorf("the words changed: %q", s)
	}
	for _, id := range []float64{5, 6} {
		if s := link(id); !strings.Contains(s, "#approvals/") || !strings.Contains(s, " (on lab)[approvals].") {
			t.Errorf("a change that waits: %q", s)
		}
	}
	if s := link(7); !strings.Contains(s, "/6 (on lab)[sessions]. Give them the link.") || strings.Contains(s, "`incentru` opens it") {
		t.Errorf("show_user: %q", s)
	}
}

func TestAJobSaysWhereToFindItOnAServer(t *testing.T) {
	cfg, st, _, _ := jobConfig(t)
	cfg.Place = func(page string) string { return " (on office)[" + page + "]" }
	job := removeWhere(`{"field":"registered","is":"older_than_days","value":30}`)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), decide(t, st, true), call(3, "run_task", job))
	if text, _ := resultText(t, got[3]); !strings.Contains(text, "(on office)[task]") {
		t.Errorf("a job that ran: %s", text)
	}
}
