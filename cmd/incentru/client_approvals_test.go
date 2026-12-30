// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/reveal"
)

// heldChange keeps one pending change in ops' state directory, as `incentru mcp` does.
func heldChange(t *testing.T, ops *nodeOps) approval.Change {
	t.Helper()
	return keepChange(t, ops, approval.Change{Session: approval.NewID(), AITool: "Example AI", Tool: "directory__modify",
		Connection: "directory", Action: "modify", Input: `{"dn":"[id 1]","manager":"[id 2]"}`,
		Values: map[string]any{"[id 1]": "uid=ada,dc=example,dc=org", "[id 2]": "uid=bo,dc=example,dc=org"}})
}

// keepChange keeps change c, pending, in ops' state directory.
func keepChange(t *testing.T, ops *nodeOps, c approval.Change) approval.Change {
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
	c, err = st.Add(c)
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
	// Deciding in the app is not AI use; the AI tool's own requests are.
	if o, err := ops.Overview(ctx); err != nil || o.ApprovalsPending != 0 || o.AIUsed {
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

func TestADecisionNamesThePairedAppThatMadeIt(t *testing.T) {
	ops := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"})
	fromApp := pairing.WithApp(context.Background(), pairing.App{Name: "Front desk", Fingerprint: "ab12"})
	c := heldChange(t, ops)
	d, err := ops.DecideApproval(fromApp, c.ID, false, "not today")
	if err != nil || d.DecidedBy != "Front desk" {
		t.Fatalf("decided from an app: %+v %v", d, err)
	}
	if d, err := ops.Approval(context.Background(), c.ID); err != nil || d.DecidedBy != "Front desk" {
		t.Fatalf("detail: %+v %v", d, err)
	}
	other := heldChange(t, ops)
	if d, err := ops.DecideApproval(context.Background(), other.ID, true, ""); err != nil || d.DecidedBy != "" {
		t.Fatalf("decided on the server: %+v %v", d, err)
	}

	entries, err := activity.Read(ops.directory, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var decisions []activity.Entry
	for _, e := range entries {
		if e.Approval == activity.ApprovalRejected || e.Approval == activity.ApprovalApproved {
			decisions = append(decisions, e)
		}
	}
	if len(decisions) != 2 || decisions[0].App != "Front desk" || decisions[0].AppKey != "ab12" ||
		decisions[1].App != "" || decisions[1].AppKey != "" {
		t.Fatalf("decisions %+v", decisions)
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
	if err != nil || d.ValuesKept || d.Filled != 0 || len(d.Names) != 0 || strings.Contains(d.Input, "uid=") || !strings.Contains(d.Input, "[id 1]") {
		t.Fatalf("detail: %+v %v", d, err)
	}
}

// The app lists a pending change with the real values it names, and showing them is a reveal.
func TestClientNamesWhatAPendingChangeIsAbout(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	c := heldChange(t, ops)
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
	if d, err := ops.Approval(ctx, c.ID); err != nil || strings.Join(d.Names, "|") != "ada|bo" {
		t.Fatalf("in detail: %+v %v", d, err)
	}
}

// A change keeps its names in the list after it was answered.
func TestClientNamesAnAnsweredChange(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	c := heldChange(t, ops)
	if _, err := ops.DecideApproval(ctx, c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	v, err := ops.ApprovalsNamed(ctx)
	if err != nil || len(v.Changes) != 1 || v.Changes[0].State != approval.Approved || strings.Join(v.Changes[0].Names, "|") != "ada|bo" {
		t.Fatalf("named: %+v %v", v, err)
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

// The Client shows a change's preview in the language of the request, with the values it fills
// in, and as it was written in English.
func TestClientShowsAPreviewInTheRequestLanguage(t *testing.T) {
	ops := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"})
	p := preview.For(preview.Change{Connector: connector.LDAP{}, Connection: "Example Directory", Action: "unlock",
		Input: map[string]any{"dn": "[id 1]"}}).Make(map[string]any{"entries": []any{map[string]any{
		"attributes": map[string]any{"lockoutTime": []any{"1"}}}}}, false, time.Now(), nil)
	c := keepChange(t, ops, approval.Change{Session: approval.NewID(), AITool: "Example AI", Tool: "directory__unlock",
		Connection: "directory", Action: "unlock", Input: `{"dn":"[id 1]"}`, Preview: p,
		Values: map[string]any{"[id 1]": "uid=ada,dc=example,dc=org"}})

	ro, err := ops.Approval(i18n.WithLang(context.Background(), "ro"), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ro.Summary != "Deblochează contul lui ada (Example Directory)" || ro.First != "Cont: blocat → deblocat" ||
		ro.Preview.UndoHow != "Oprește contul dacă nu trebuie folosit." || ro.Preview.SummaryMsg != nil || ro.Preview.Rows[0].FieldMsg != nil {
		t.Fatalf("Romanian: %q %q %+v", ro.Summary, ro.First, ro.Preview)
	}
	if v, _ := ops.Approvals(i18n.WithLang(context.Background(), "ro")); v.Changes[0].Summary != "Deblochează contul lui [id 1] (Example Directory)" {
		t.Fatalf("list: %q", v.Changes[0].Summary)
	}
	en, _ := ops.Approval(context.Background(), c.ID)
	if en.Summary != "Unlock ada’s account (Example Directory)" || en.First != "Account: locked → unlocked" ||
		en.Preview.UndoHow != "Turn the account off if it should not be used." {
		t.Fatalf("English: %q %q %+v", en.Summary, en.First, en.Preview)
	}
}

// A preview kept without other forms shows its texts as written, its undo note translated by the
// connection's module.
func TestPreviewWithoutOtherFormsKeepsItsText(t *testing.T) {
	p := &approval.Preview{Summary: "Suspend: Ada", UndoHow: "The account is removed for good.",
		Rows: []approval.PreviewRow{{Field: "Account", After: "suspended"}}}
	module := func(s string) string {
		return map[string]string{"The account is removed for good.": "Contul este șters definitiv."}[s]
	}
	got := translatePreview(p, "ro", module)
	if got.Summary != p.Summary || got.Rows[0] != p.Rows[0] || got.UndoHow != "Contul este șters definitiv." {
		t.Fatalf("%+v", got)
	}
}

func TestClientShowsTheAIToolsReasonWithRealValues(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	c := keepChange(t, ops, approval.Change{Session: approval.NewID(), AITool: "Example AI", Tool: "directory__modify",
		Connection: "directory", Action: "modify", Input: `{"dn":"[id 1]"}`, Why: "Moves [id 1] to a new team.",
		Values: map[string]any{"[id 1]": "uid=ada,dc=example,dc=org"}})
	v, err := ops.ApprovalsNamed(ctx)
	if err != nil || len(v.Changes) != 1 || v.Changes[0].Why != "Moves uid=ada,dc=example,dc=org to a new team." {
		t.Fatalf("named: %+v %v", v, err)
	}
	if v, err := ops.Approvals(ctx); err != nil || v.Changes[0].Why != "Moves [id 1] to a new team." {
		t.Fatalf("plain list: %+v %v", v, err)
	}
	d, err := ops.Approval(ctx, c.ID)
	if err != nil || d.Why != "Moves uid=ada,dc=example,dc=org to a new team." {
		t.Fatalf("detail: %+v %v", d, err)
	}
}

func TestTaskApprovalNamesComeFromTheSteps(t *testing.T) {
	c := approval.Change{Tool: "run_task", Input: `{"inputs":{"person":{"person":"p1","title":"[name 2]"}}}`, Values: map[string]any{"[name 1]": "Mei", "[name 2]": "Sam"}, Steps: []approval.Preview{{Summary: "Disable [name 1]"}}}
	if got := strings.Join(changeNames(c), ","); got != "Mei" {
		t.Errorf("names %q", got)
	}
}

func TestTaskApprovalNamesWhatItsStepsTouch(t *testing.T) {
	badge := i18n.F("%s (%s)", i18n.F("Take back %s", i18n.V("[value 2] badge 7")), i18n.V("devices"))
	c := approval.Change{Tool: "run_task", Values: map[string]any{"[name 1]": "Sam Reed", "[value 1]": "top", "[value 2]": "Sales", "[value 3]": "Projector",
		"[text 1]": "Asked for it.", "[id 1]": "uid=sam,dc=example,dc=org"}, Steps: []approval.Preview{
		{Summary: "Sam Reed: 4 changes"},
		{Summary: "Stop [name 1] from signing in", Target: "[name 1]"},
		{Summary: "Take back [value 2] laptop 3", Target: "[value 2] laptop 3"},
		{Summary: badge.English(), SummaryMsg: &badge},
		{Summary: "Set [value 1] and [text 1] for [id 1]"},
		{Summary: "Turn off SAM REED", Target: "SAM REED"},
		{Summary: "Close ticket 41", Target: "41"},
	}}
	if got := strings.Join(changeNames(c), "|"); got != "Sam Reed|Sales laptop 3|Sales badge 7" {
		t.Errorf("names %q", got)
	}
	c.Steps = []approval.Preview{{Summary: "Take back [value 3]", Target: "[value 3]"}}
	if got := strings.Join(changeNames(c), "|"); got != "Projector" {
		t.Errorf("names %q, want the thing the step changes", got)
	}
}

func TestHiddenValuesComeInTheOrderOfTheSentence(t *testing.T) {
	m := i18n.M("Give {item} to {person} at {city}")
	m.Holes = map[string]i18n.Msg{"person": i18n.V("[name 1]"), "item": i18n.V("[value 1] laptop"), "city": i18n.V("Oslo")}
	for range 20 {
		if got := strings.Join(hiddenValues(i18n.F("%s (%s)", m, i18n.V("[id 1]"))), "|"); got != "[value 1] laptop|[name 1]|[id 1]" {
			t.Fatalf("got %q", got)
		}
	}
}

func TestFilledPreviewLeavesNoStandIn(t *testing.T) {
	values := map[string]any{"[name 1]": "Sam", "[value 1]": "top"}
	got, n := filledPreview(&approval.Preview{Summary: "Take back [name 1] lap[value 1] 3", Does: "Take back [name 1] lap[value 1] 3",
		Target: "[name 1] lap[value 1] 3", UndoHow: "Give the lap[value 1] back.",
		Rows: []approval.PreviewRow{{Field: "Member of [name 1]", Before: "lap[value 1]", After: "[name 1]"}}}, values)
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(masking.Tokens(string(b))) != 0 || got.UndoHow != "Give the laptop back." || got.Rows[0].Field != "Member of Sam" {
		t.Errorf("stand-ins left: %s", b)
	}
	if n != 6 {
		t.Errorf("%d values counted, want those of the summary, the target and the cells", n)
	}
}

// A step kept with its form reads in the person's language, with the real values in it.
func TestAKeptStepReadsInRomanian(t *testing.T) {
	m := i18n.F("%s: %s", i18n.F("Unlock %s’s account", i18n.V("[name 1]")), i18n.V("[value 1]"))
	p := translatePreview(&approval.Preview{Summary: m.English(), SummaryMsg: &m}, "ro", func(s string) string { return s })
	got, _ := filledPreview(p, map[string]any{"[name 1]": "Ada", "[value 1]": "Sales"})
	if got.Summary != "Deblochează contul lui Ada: Sales" {
		t.Errorf("got %q", got.Summary)
	}
}

func TestJobDetailShowsThePickedIDWithoutSuppliedNames(t *testing.T) {
	value := contract.OwnValue{Always: map[string]any{"person": "p1", "name": "Sam", "title": "Sam"}}
	detail := (&nodeOps{}).lookAtDetail("en", texts{}, contract.OwnTask{}, "user", value, contract.TaskInput{Type: "person"}, nil, nil)
	if detail.Says != "p1" {
		t.Errorf("detail %q", detail.Says)
	}
}

func TestApprovalShowsComparisonRowsOnlyWhileValuesAreAllowed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks.json")
	set := func(value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(`{"approve_changes":true,"no_reveal":`+value+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set("false")
	ops := testOps(t, map[string]string{"INCENTRU_LOCKS_FILE": path})
	ctx := i18n.WithLang(context.Background(), "ro")
	c := keepChange(t, ops, approval.Change{Session: approval.NewID(), Tool: "run_task", Task: "Staff",
		Comparisons: []*approval.Shown{{Label: "Compare two lists", Columns: []string{"Only in the first"}, Rows: [][]string{{"1"}},
			Parts: []*approval.Shown{{Label: "Only in the first", Columns: []string{"Name"}, Rows: [][]string{{"Ana"}}}}}}})
	d, err := ops.Approval(ctx, c.ID)
	if err != nil || len(d.Comparisons) != 1 || len(d.Comparisons[0].Parts) != 1 || d.Comparisons[0].Parts[0].Label != "Doar în prima" {
		t.Fatalf("the comparison: %+v %v", d.Comparisons, err)
	}
	set("true")
	d, err = ops.Approval(ctx, c.ID)
	if err != nil || len(d.Comparisons) != 1 || len(d.Comparisons[0].Parts) != 0 || d.Comparisons[0].Rows[0][0] != "1" {
		t.Fatalf("only counts: %+v %v", d.Comparisons, err)
	}
	entries, err := activity.Read(ops.directory, time.Time{})
	if err != nil || len(entries) != 1 || entries[0].Reveal != "approval" || entries[0].Revealed != 1 {
		t.Fatalf("activity: %+v %v", entries, err)
	}
}
