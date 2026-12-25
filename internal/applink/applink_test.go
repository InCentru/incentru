// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package applink

import (
	"strings"
	"testing"
)

func TestParseAccepts(t *testing.T) {
	for raw, route := range map[string]string{
		"incentru://open":                        "",
		"incentru://home":                        "home",
		"incentru://find":                        "find",
		"incentru://tasks":                       "tasks",
		"incentru://systems":                     "systems",
		"incentru://approvals/abcd2345":          "approvals/abcd2345",
		"incentru://connections/zendesk_main":    "connections/zendesk_main",
		"incentru://sessions/0a1b2c3d/12":        "sessions/0a1b2c3d/12",
		"incentru://settings/update":             "settings/update",
		"incentru://connect/google_workspace":    "connect/google_workspace",
		"incentru://ai-tools/":                   "ai-tools",
		"incentru://approve/abcd2345?n=" + nonce: "approvals/abcd2345",
	} {
		l, err := Parse(raw)
		if err != nil {
			t.Errorf("Parse(%q): %v", raw, err)
			continue
		}
		if got := l.Route(); got != route {
			t.Errorf("Parse(%q).Route() = %q, want %q", raw, got, route)
		}
	}
	l, _ := Parse("incentru://approve/abcd2345?n=" + nonce)
	if l.Approve != "abcd2345" || l.Nonce != nonce {
		t.Errorf("approve link read as %+v", l)
	}
}

const nonce = "AbCdEfGh12345678_-x"

func TestParseRefuses(t *testing.T) {
	for _, raw := range []string{
		"",
		"http://127.0.0.1:7437/#approvals",
		"incentru:approvals",
		"incentru://evil.example/approvals",
		"incentru://user@approvals",
		"incentru://approvals:80/x",
		"incentru://approvals/../settings",
		"incentru://approvals/%2e%2e",
		"incentru://approvals/a%2Fb",
		"incentru://approvals/ABCD",
		"incentru://approvals/a b",
		"incentru://approvals/x#frag",
		"incentru://approvals?x=1",
		"incentru://open/x",
		"incentru://approvals/a/b/c/d",
		"incentru://approve/abcd2345",
		"incentru://approve/abcd2345?n=short",
		"incentru://approve/abcd2345?n=" + nonce + "&n=" + nonce,
		"incentru://approve/abcd2345?n=" + nonce + "&x=1",
		"incentru://approve/abcd1111?n=" + nonce,
		"incentru://approve?n=" + nonce,
		"incentru://approvals/" + strings.Repeat("a", 600),
		"incentru://home\\x",
	} {
		if l, err := Parse(raw); err == nil {
			t.Errorf("Parse(%q) accepted as %+v", raw, l)
		}
	}
}

func TestForRoute(t *testing.T) {
	for route, want := range map[string]string{
		"":                   "incentru://open",
		"approvals/abcd2345": "incentru://approvals/abcd2345",
		"settings":           "incentru://settings",
		"nowhere":            "incentru://open",
		"approvals/../x":     "incentru://open",
	} {
		if got := ForRoute(route); got != want {
			t.Errorf("ForRoute(%q) = %q, want %q", route, got, want)
		}
	}
	if got := ForApproval("abcd2345", nonce); got != "incentru://approve/abcd2345?n="+nonce {
		t.Errorf("ForApproval = %q", got)
	}
	if _, err := Parse(ForApproval("abcd2345", nonce)); err != nil {
		t.Errorf("ForApproval's link is refused: %v", err)
	}
}
