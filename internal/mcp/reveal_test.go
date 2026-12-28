// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/secrets"
)

func revealConfig(t *testing.T, p *people) (Config, string, *secrets.Envelope, *reveal.Writer) {
	t.Helper()
	dir := t.TempDir()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	w, err := reveal.New(dir, env, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(p, locks.Locks{})
	cfg.Reveal = w
	cfg.Link = func(n int) string { return fmt.Sprintf("http://127.0.0.1:7437/#sessions/%s/%d", w.ID(), n) }
	return cfg, dir, env, w
}

func parts(t *testing.T, r map[string]any) []string {
	t.Helper()
	var out []string
	for _, p := range r["result"].(map[string]any)["content"].([]any) {
		out = append(out, p.(map[string]any)["text"].(string))
	}
	return out
}

func TestMaskedAnswersCarryAClientLink(t *testing.T) {
	cfg, dir, env, w := revealConfig(t, &people{})
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"crm__remove","arguments":{"input":{"email":"[email 1]"},"dry_run":true}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"connections","arguments":{}}}`)
	if !strings.Contains(got[1]["result"].(map[string]any)["instructions"].(string), "show_user") {
		t.Fatal("the instructions do not mention show_user")
	}
	if a := hints(t, got[2])["show_user"]; a == nil || a["readOnlyHint"] != true {
		t.Fatalf("show_user is not a listed read tool: %v", a)
	}
	read := parts(t, got[3])
	if len(read) != 3 || !strings.Contains(read[2], "#sessions/"+w.ID()+"/1") || strings.Contains(read[2], "ann@example.com") || strings.Contains(read[2], "[") {
		t.Fatalf("read parts %q", read)
	}
	change := parts(t, got[4])
	if len(change) != 2 || !strings.Contains(change[1], "can check this change") || !strings.Contains(change[1], "/2") {
		t.Fatalf("dry run parts %q", change)
	}
	if n := len(parts(t, got[5])); n != 1 {
		t.Fatalf("a result without placeholders got %d parts", n)
	}
	s, err := reveal.Open(dir, w.ID(), env, time.Hour, nil)
	if err != nil || s.Calls != 3 || s.AITool != "t" || strings.Join(s.Connections, ",") != "crm" {
		t.Fatalf("session %+v, %v", s, err)
	}
	if l := s.Lines[2]; l.Tool != "connections" || !l.OK || len(l.Values) != 0 {
		t.Fatalf("a call without placeholders was kept as %+v", l)
	}
	if len(s.Lines[0].Fields) == 0 {
		t.Fatalf("the read line counts no field: %+v", s.Lines[0])
	}
	for _, f := range s.Lines[0].Fields {
		if f.Shown+f.Hidden+f.LeftOut == 0 {
			t.Fatalf("field %+v counts nothing", f)
		}
	}
	if s.Lines[1].Values["[email 1]"] != "ann@example.com" || !s.Lines[1].DryRun || !s.Lines[1].Change {
		t.Fatalf("change line %+v", s.Lines[1])
	}
}

func TestPagePlaceholdersLeaveOutMarkdownLinks(t *testing.T) {
	got := pagePlaceholders("[Order 5](https://example.org) [email 1] [order_number 1] [comandă 2] [x] [see 3 items]")
	if want := []string{"[email 1]", "[email 1]", "[order_number 1]", "[comandă 2]"}; !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestShowUserKeepsTheTextAndAnswersWithALink(t *testing.T) {
	cfg, dir, env, w := revealConfig(t, &people{})
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"show_user","arguments":{"title":"Plan","text":"Write to [email 1] and [name 77] about [order_number 1]."}}}`)
	answer := parts(t, got[3])
	if len(answer) != 1 || !strings.Contains(answer[0], "#sessions/"+w.ID()+"/2") ||
		!strings.Contains(answer[0], "[name 77]") || !strings.Contains(answer[0], "[order_number 1]") ||
		!strings.Contains(answer[0], "plain text") || strings.Contains(answer[0], "[email 1]") || strings.Contains(answer[0], "ann@") {
		t.Fatalf("show_user answered %q", answer)
	}
	s, _ := reveal.Open(dir, w.ID(), env, time.Hour, nil)
	l := s.Lines[len(s.Lines)-1]
	if l.Kind != reveal.KindShown || l.Title != "Plan" {
		t.Fatalf("shown line %+v", l)
	}
	if out, filled, _ := reveal.Fill(l.Output, l.Values); out != "Write to ann@example.com and [name 77] about [order_number 1]." || filled != 1 {
		t.Fatalf("filled %q", out)
	}
}

func TestNoRevealMeansNoLinkAndNoShowUser(t *testing.T) {
	got := session(t, config(&people{}, locks.Locks{}), initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`)
	if strings.Contains(got[1]["result"].(map[string]any)["instructions"].(string), "show_user") {
		t.Fatal("the instructions mention show_user")
	}
	if hints(t, got[2])["show_user"] != nil {
		t.Fatal("show_user is listed")
	}
	if n := len(parts(t, got[3])); n != 2 {
		t.Fatalf("%d parts", n)
	}
}

func TestHeldCallsAreKeptWithoutALink(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	rc, dir, env, w := revealConfig(t, p)
	cfg.Reveal, cfg.Link = rc.Reveal, rc.Link
	got := session(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn))
	if held := parts(t, got[3]); len(held) != 1 || strings.Contains(held[0], "#sessions/") {
		t.Fatalf("held answer %q", held)
	}
	s, err := reveal.Open(dir, w.ID(), env, time.Hour, nil)
	if err != nil || len(s.Lines) != 2 {
		t.Fatalf("session %+v, %v", s, err)
	}
	if l := s.Lines[1]; l.Approval != "requested" || l.ApprovalID == "" || l.OK || l.Values["[email 1]"] != "ann@example.com" {
		t.Fatalf("held line %+v", l)
	}
}
