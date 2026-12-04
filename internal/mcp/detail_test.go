// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/reveal"
)

// failWith makes every call fail with msg, and detail as the target's own text.
func failWith(cfg *Config, msg, detail string) {
	cfg.Run = func(context.Context, *agentv2.Task) (*agentv2.Result, string) {
		return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{
			Error: &agentv2.TaskError{Code: agentv2.ErrorCode_ERROR_CODE_CONFLICT, Message: msg}}}}, detail
	}
}

const removeCall = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"crm__remove","arguments":{"input":{}}}}`

func TestATargetsErrorTextIsHeldBackAndKeptForTheClient(t *testing.T) {
	cfg, dir, env, w := revealConfig(t, &people{})
	failWith(&cfg, "LDAP add failed", "entry exists: uid=zoe.unknown,ou=people,dc=example,dc=org")
	got := session(t, cfg, initialize, removeCall)
	text, isErr := resultText(t, got[2])
	all := strings.Join(parts(t, got[2]), "\n")
	if !isErr || !strings.Contains(text, "LDAP add failed") || !strings.Contains(text, heldBack) ||
		strings.Contains(all, "zoe.unknown") || !strings.Contains(all, "#sessions/"+w.ID()+"/1") {
		t.Fatalf("parts %q", parts(t, got[2]))
	}
	s, err := reveal.Open(dir, w.ID(), env, time.Hour, nil)
	if err != nil || len(s.Lines) != 1 || s.Lines[0].OK || !strings.Contains(s.Lines[0].Detail, "uid=zoe.unknown") ||
		strings.Contains(s.Lines[0].Output, "uid=zoe.unknown") {
		t.Fatalf("session %+v, %v", s, err)
	}
}

func TestAJSONErrorBodyIsSentMasked(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	failWith(&cfg, "POST https://api.example/users answered HTTP 409", `{"error":"conflict","email":"zoe@example.org"}`)
	got := session(t, cfg, initialize, removeCall)
	text, _ := resultText(t, got[2])
	if strings.Contains(text, "zoe@example.org") || !strings.Contains(text, `"email":"[`) ||
		!strings.Contains(text, "(masked)") {
		t.Fatalf("text %q", text)
	}
	if n := len(parts(t, got[2])); n != 2 {
		t.Fatalf("no Client, yet %d parts", n)
	}
}

func TestErrorTextGoesOutAsItIsAtLevelReal(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	cfg.Masking = masking.Settings{Level: masking.Real}
	failWith(&cfg, "LDAP add failed", "entry exists: uid=zoe.unknown")
	got := session(t, cfg, initialize, removeCall)
	if text, _ := resultText(t, got[2]); !strings.Contains(text, "uid=zoe.unknown") || strings.Contains(text, heldBack) {
		t.Fatalf("text %q", text)
	}
	cfg.Masking.Floor = masking.Masked
	got = session(t, cfg, initialize, removeCall)
	if text, _ := resultText(t, got[2]); strings.Contains(text, "zoe.unknown") || !strings.Contains(text, heldBack) {
		t.Fatalf("under a masked floor: %q", text)
	}
	cfg.Masking.Floor = ""
	cfg.Masking.Exceptions = []masking.Exception{{Field: "uid", Rule: masking.Standin}}
	got = session(t, cfg, initialize, removeCall)
	if text, _ := resultText(t, got[2]); strings.Contains(text, "zoe.unknown") || !strings.Contains(text, heldBack) {
		t.Fatalf("with an exception: %q", text)
	}
}

func TestAJSONErrorBodyKeepsItsSecretFieldsHiddenAtLevelReal(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	cfg.Masking = masking.Settings{Level: masking.Real}
	failWith(&cfg, "POST https://api.example/users answered HTTP 409", `{"email":"zoe@example.org","password":"hunter2-example"}`)
	got := session(t, cfg, initialize, removeCall)
	if text, _ := resultText(t, got[2]); !strings.Contains(text, "zoe@example.org") || strings.Contains(text, "hunter2-example") {
		t.Fatalf("text %q", text)
	}
}
