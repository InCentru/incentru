// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/reveal"
)

// heldChange keeps one pending change in ops' state directory, as `incentru mcp` does.
func heldChange(t *testing.T, ops *nodeOps) approval.Change {
	t.Helper()
	store, err := local.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	st, err := approval.New(ops.directory, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.Add(approval.Change{Session: approval.NewID(), AITool: "Example AI", Tool: "directory__modify",
		Connection: "directory", Action: "modify", Input: `{"dn":"[id 1]","manager":"[id 2]"}`,
		Values: map[string]any{"[id 1]": "uid=ada,dc=example,dc=org", "[id 2]": "uid=bo,dc=example,dc=org"}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestClientListsShowsAndDecidesAChange(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	v, err := ops.Approvals(ctx)
	if err != nil || !v.On || len(v.Changes) != 0 {
		t.Fatalf("empty: %+v %v", v, err)
	}
	if o, err := ops.Overview(ctx); err != nil || o.ApprovalsPending != 0 || o.AIUsed {
		t.Fatalf("overview before: %+v %v", o, err)
	}
	c := heldChange(t, ops)
	if o, err := ops.Overview(ctx); err != nil || o.ApprovalsPending != 1 {
		t.Fatalf("overview with a held change: %+v %v", o, err)
	}
	v, err = ops.Approvals(ctx)
	if err != nil || len(v.Changes) != 1 || v.Changes[0].State != approval.Pending || v.Changes[0].ID != c.ID {
		t.Fatalf("list: %+v %v", v, err)
	}
	d, err := ops.Approval(ctx, c.ID)
	if err != nil || d.Filled != 2 || !d.ValuesKept || !strings.Contains(d.Input, "uid=bo,dc=example,dc=org") {
		t.Fatalf("detail: %+v %v", d, err)
	}
	d, err = ops.DecideApproval(ctx, c.ID, true, "")
	if err != nil || d.State != approval.Approved {
		t.Fatalf("approve: %+v %v", d, err)
	}
	if o, err := ops.Overview(ctx); err != nil || o.ApprovalsPending != 0 || !o.AIUsed {
		t.Fatalf("overview after: %+v %v", o, err)
	}
	_, err = ops.DecideApproval(ctx, c.ID, false, "")
	wantProblem(t, err, http.StatusConflict)
	_, err = ops.Approval(ctx, "abcdefgh")
	wantProblem(t, err, http.StatusNotFound)

	entries, err := activity.Read(ops.directory, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, e := range entries {
		seen = append(seen, e.Action+":"+e.Reveal+":"+e.Approval)
	}
	if strings.Join(seen, ",") != "reveal:approval:,modify::approved" {
		t.Fatalf("activity %v", seen)
	}
	raw, _ := os.ReadFile(filepath.Join(ops.directory, activity.File))
	if strings.Contains(string(raw), "uid=") {
		t.Fatal("a value reached the activity log")
	}
}

func TestClientShowsNoValuesUnderNoReveal(t *testing.T) {
	lockFile := filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(lockFile, []byte(`{"approve_changes":true,"no_reveal":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ops, ctx := testOps(t, map[string]string{"INCENTRU_LOCKS_FILE": lockFile}), context.Background()
	c := heldChange(t, ops)
	d, err := ops.Approval(ctx, c.ID)
	if err != nil || d.ValuesKept || d.Filled != 0 || strings.Contains(d.Input, "uid=") || !strings.Contains(d.Input, "[id 1]") {
		t.Fatalf("detail: %+v %v", d, err)
	}
}

// Home lists a pending change with the real values it names, and showing them is a reveal.
func TestClientNamesWhatAPendingChangeIsAbout(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	heldChange(t, ops)
	v, err := ops.ApprovalsNamed(ctx)
	if err != nil || len(v.Changes) != 1 || strings.Join(v.Changes[0].Names, "|") != "ada|bo" {
		t.Fatalf("named: %+v %v", v, err)
	}
	entries, err := activity.Read(ops.directory, time.Time{})
	if err != nil || len(entries) != 1 || entries[0].Reveal != "approval" || entries[0].Revealed != 2 {
		t.Fatalf("activity: %+v %v", entries, err)
	}
	if v, err := ops.Approvals(ctx); err != nil || len(v.Changes[0].Names) != 0 {
		t.Fatalf("plain list: %+v %v", v, err)
	}
}

func TestClientNamesNothingUnderNoReveal(t *testing.T) {
	lockFile := filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(lockFile, []byte(`{"approve_changes":true,"no_reveal":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ops, ctx := testOps(t, map[string]string{"INCENTRU_LOCKS_FILE": lockFile}), context.Background()
	heldChange(t, ops)
	v, err := ops.ApprovalsNamed(ctx)
	if err != nil || len(v.Changes) != 1 || len(v.Changes[0].Names) != 0 {
		t.Fatalf("named: %+v %v", v, err)
	}
}

// The overview names the AI tool that made the last request, as people know it.
func TestClientOverviewNamesTheAITool(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if err := os.MkdirAll(ops.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := &activity.Recorder{Dir: ops.directory}
	for _, tool := range []string{"cursor-vscode", "claude-ai", activity.ClientTool} {
		if err := rec.Record(activity.Entry{Time: time.Now(), Tool: tool, OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	if o, err := ops.Overview(ctx); err != nil || !o.AIUsed || o.AITool != "Claude Desktop" {
		t.Fatalf("overview: %+v %v", o, err)
	}
}

func TestClientSessionShowsTheDecisionOnAHeldCall(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	store, err := local.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	w, err := reveal.New(ops.directory, env, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, err := approval.New(ops.directory, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	input, values := `{"dn":"[id 1]"}`, map[string]any{"[id 1]": "uid=ada,dc=example,dc=org"}
	c, err := st.Add(approval.Change{Session: w.ID(), Tool: "directory__delete", Connection: "directory",
		Action: "delete", Input: input, Values: values})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add(reveal.Line{Kind: reveal.KindCall, Tool: "directory__delete", Connection: "directory",
		Action: "delete", Change: true, Input: input, Output: "Not run yet.", Values: values,
		Approval: activity.ApprovalRequested, ApprovalID: c.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Decide(c.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	d, err := ops.Session(ctx, w.ID())
	if err != nil || len(d.Lines) != 1 || strings.Join(d.Connections, ",") != "directory" {
		t.Fatalf("session %+v, %v", d, err)
	}
	l := d.Lines[0]
	if l.Decision != approval.Rejected || l.DecidedAt.IsZero() || l.InputAI != input ||
		l.Values["[id 1]"] != "uid=ada,dc=example,dc=org" || !strings.Contains(l.Input, "uid=ada") {
		t.Fatalf("line %+v", l)
	}
}
