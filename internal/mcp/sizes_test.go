// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/reveal"
)

const listTools = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`

func startSize(t *testing.T, got map[float64]map[string]any) int {
	t.Helper()
	n := utf8.RuneCountInString(got[1]["result"].(map[string]any)["instructions"].(string))
	for _, x := range got[2]["result"].(map[string]any)["tools"].([]any) {
		tool := x.(map[string]any)
		n += utf8.RuneCountInString(compactJSON(map[string]any{
			"name": tool["name"], "description": tool["description"], "inputSchema": tool["inputSchema"]}))
	}
	return n
}

func TestLinesHoldTheSizesOfTheSessionsTexts(t *testing.T) {
	t.Run("on a computer", func(t *testing.T) { linesHoldTheSizes(t, nil) })
	t.Run("on a server", func(t *testing.T) {
		linesHoldTheSizes(t, func(page string) string { return " (on the server Birou-Iași: " + page + ")" })
	})
}

func linesHoldTheSizes(t *testing.T, place func(string) string) {
	p := &people{note: "Ștefan a cerut un laptop nou."}
	cfg, dir, env, w := revealConfig(t, p)
	cfg.Place = place
	read, run := 0, cfg.Run
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if task.GetDryRun() {
			return run(ctx, task)
		}
		if string(task.GetInvoke().GetInputJson()) == `{"email":"broken"}` {
			detail := "The server said: ann@example.com is locked."
			read += utf8.RuneCountInString(detail)
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{
				Error: &agentv2.TaskError{Message: "the target refused"}}}}, detail
		}
		r, detail := run(ctx, task)
		read += utf8.RuneCount(r.GetSucceeded().GetOutputJson())
		return r, detail
	}
	got := session(t, cfg, initialize, listTools,
		call(3, "read_crm__find", find),
		call(4, "no_such_tool", `{}`),
		call(5, "crm__remove", `{"input":{"email":"broken"}}`),
		call(6, "crm__remove", `{"input":{"email":"[email 1]"},"dry_run":true}`),
		`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`,
		call(8, "show_user", `{"text":"Write to [email 1] and [name 77]."}`),
		call(9, "connections", `{}`))
	s, err := reveal.Open(dir, w.ID(), env, time.Hour, nil)
	if err != nil || len(s.Lines) != 5 {
		t.Fatalf("session %+v, %v", s, err)
	}
	sent := utf8.RuneCountInString(got[4]["error"].(map[string]any)["message"].(string))
	for _, id := range []float64{3, 5, 6, 8, 9} {
		for _, text := range parts(t, got[id]) {
			sent += utf8.RuneCountInString(text)
		}
	}
	var gotRead, gotSent, gotStart int
	for _, l := range s.Lines {
		gotRead, gotSent, gotStart = gotRead+l.ReadChars, gotSent+l.SentChars, gotStart+l.StartChars
	}
	if gotRead != read || gotSent != sent {
		t.Errorf("read %d and sent %d, want %d and %d", gotRead, gotSent, read, sent)
	}
	if want := startSize(t, got); gotStart != want || s.Lines[0].StartChars != want {
		t.Errorf("start %d, on the first line %d, want %d", gotStart, s.Lines[0].StartChars, want)
	}
}

func TestSeveralInputsCountEachRead(t *testing.T) {
	ran := 0
	cfg, st, _ := previewConfig(t, &ran) // each preview reads the person first
	rc, dir, env, w := revealConfig(t, &people{})
	cfg.Reveal, cfg.Link = rc.Reveal, rc.Link
	read, run := 0, cfg.Run
	var mu sync.Mutex // previews read at the same time, and the test's connector is not made for that
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		mu.Lock()
		defer mu.Unlock()
		r, detail := run(ctx, task)
		if task.GetInvoke().GetAction() == "remove" {
			read += utf8.RuneCount(r.GetSucceeded().GetOutputJson())
		}
		return r, detail
	}
	const both = `{"inputs":[{"email":"a@example.com"},{"email":"b@example.com"}]}`
	stepSession(t, cfg, initialize, call(2, "crm__remove", both), decide(t, st, true), call(3, "crm__remove", both))
	s, err := reveal.Open(dir, w.ID(), env, time.Hour, nil)
	if err != nil || len(s.Lines) != 2 {
		t.Fatalf("session %+v, %v", s, err)
	}
	if s.Lines[0].ReadChars != 0 || s.Lines[1].ReadChars != read || read == 0 || ran != 4 {
		t.Errorf("read %d then %d, want 0 then %d", s.Lines[0].ReadChars, s.Lines[1].ReadChars, read)
	}
}
