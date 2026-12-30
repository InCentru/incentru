// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/tasks"
)

// What the AI tool knows of a change never holds a value that only the preview read.
func TestAnApprovalShowsWhatTheAIToolKnows(t *testing.T) {
	ops := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"})
	msg := func(m i18n.Msg) *i18n.Msg { return &m }
	c := keepChange(t, ops, approval.Change{Session: approval.NewID(), Tool: "directory__modify", Connection: "directory", Action: "modify",
		Input:  `{"dn":"[id 1]","title":"Team lead","tags":["a","b"],"count":3,"role":"Senior support engineer"}`,
		Values: map[string]any{"[id 1]": "uid=ada,dc=example,dc=org", "[value 1]": "Support Engineer"},
		Preview: &approval.Preview{Summary: "Change Ada Example", Target: "Ada Example", Rows: []approval.PreviewRow{
			{Field: "Title", Before: "Secret agent", After: "Team lead", HasBefore: true},
			{Field: "Account", Before: "locked", After: "unlocked", HasBefore: true, BeforeMsg: msg(i18n.F("locked")), AfterMsg: msg(i18n.F("unlocked"))},
			{Field: "Who", Before: "", After: "[id 1]", HasBefore: true},
			{Field: "Tags", After: "a, b"},
			{Field: "Phone", After: "555-0100", AfterMsg: msg(i18n.M("555-0100"))},
			{Field: "Note", After: "Moved by Bo", AfterMsg: msg(i18n.F("Moved by %s", i18n.V("Bo")))},
			{Field: "New id", After: tasks.MadeMarker},
			{Field: "Count", Before: "3", After: "3", HasBefore: true},
			{Field: "Role", Before: "[value 1]", After: "Senior [value 1]", HasBefore: true},
			{Field: "Desk", After: "Junior [value 1]"},
		}}})
	d, err := ops.Approval(context.Background(), c.ID)
	if err != nil || d.PreviewAI == nil || len(d.PreviewAI.Rows) != len(d.Preview.Rows) {
		t.Fatalf("%+v %v", d.PreviewAI, err)
	}
	kept, _ := json.Marshal(d.PreviewAI)
	for _, value := range []string{"Ada", "ada", "Secret", "555", "Bo"} {
		if strings.Contains(string(kept), value) {
			t.Errorf("%q is in what the AI tool knows: %s", value, kept)
		}
	}
	r := d.PreviewAI.Rows
	if !d.PreviewAI.TargetHidden || !r[0].BeforeHidden || r[0].After != "Team lead" || r[1].Before != "locked" || r[1].After != "unlocked" ||
		!r[2].BeforeHidden || r[2].After != "[id 1]" || r[3].After != "a, b" || !r[4].AfterHidden || !r[5].AfterHidden || r[6].AfterHidden || r[7].After != "3" ||
		!r[7].BeforeHidden || r[8].Before != "[value 1]" || r[8].After != "Senior support engineer" || !r[9].AfterHidden {
		t.Errorf("rows: %s", kept)
	}
}

// The page swaps each value of a sentence for what the AI tool has in its place, and leaves the words.
func TestTheSentencesOfAnApprovalComeInParts(t *testing.T) {
	does := i18n.F("Move %s to %s", i18n.V("[name 1]"), i18n.V("Platform"))
	own := i18n.F("%s: %s", i18n.M("Greet [name 1]"), i18n.V("[name 1]"))
	c := approval.Change{Tool: "run_task", Task: "Example", Why: "[name 1] asked for it.", Input: `{"team":"Support"}`,
		Values:  map[string]any{"[name 1]": "uid=ada,dc=example,dc=org"},
		Preview: &approval.Preview{Summary: "Example: 3 changes in 2 systems"},
		Steps: []approval.Preview{
			{Summary: "Move [name 1] to Platform (directory)", Does: "Move [name 1] to Platform", DoesMsg: &does, System: "directory"},
			{Summary: "Turn off Bo Example (directory)", Target: "Bo Example", System: "directory"},
			{Summary: "Tell Cy Example no", System: "directory", Rows: []approval.PreviewRow{{Field: "Person", After: "Cy Example"}, {Field: "Allowed", After: "no"}, {Field: "Part", After: "Exam"}}},
			{Summary: "Stops above 20", System: "directory"},
			{Summary: "Greet [name 1]: [name 1]", SummaryMsg: &own, System: "directory"},
		}}
	d := approvalDetail(c, c, locks.Locks{}, i18n.English)
	inParts(c, &d, i18n.English, func(string) func(string) string { return nil })
	got, _ := json.Marshal(map[string]any{"summary": d.SummaryParts, "steps": d.StepParts, "why": d.WhyParts, "names": d.NameParts})
	want := `{"names":[{"text":"ada","seen":"[name 1]"},{"text":"Bo Example","hidden":true}],` +
		`"steps":[[{"text":"Move "},{"text":"ada","seen":"[name 1]"},{"text":" to "},{"text":"Platform","hidden":true}],` +
		`[{"text":"Turn off "},{"text":"Bo Example","hidden":true}],[{"text":"Tell "},{"text":"Cy Example","hidden":true},{"text":" no"}],[{"text":"Stops above 20"}],` +
		`[{"text":"Greet "},{"text":"ada","seen":"[name 1]"},{"text":": "},{"text":"ada","seen":"[name 1]"}]],` +
		`"summary":null,"why":[{"text":"ada","seen":"[name 1]"},{"text":" asked for it."}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	d = approvalDetail(c, c, locks.Locks{NoReveal: true}, i18n.English)
	inParts(c, &d, i18n.English, func(string) func(string) string { return nil })
	if d.StepParts != nil || d.WhyParts != nil {
		t.Errorf("values are shown though none are kept: %+v", d)
	}
}

// The steps the AI tool knows pair up with the steps shown, also after the one that stopped.
func TestTheStepsTheAIToolKnowsPairUp(t *testing.T) {
	step := func(target string) approval.Preview {
		return approval.Preview{Summary: target, Target: target, Rows: []approval.PreviewRow{{Field: "Name", After: target}}}
	}
	c := approval.Change{Task: "Example", Input: `{"x":"one","y":"three"}`, Steps: []approval.Preview{step("one"), step("two"), step("three")}}
	d := approvalDetail(c, c, locks.Locks{}, i18n.English)
	seenByAI(c, &d)
	if len(d.StepsAI) != 3 || d.StepsAI[0].Target != "one" || !d.StepsAI[1].TargetHidden || d.StepsAI[2].Target != "three" {
		t.Fatalf("%+v", d.StepsAI)
	}
	stop := i18n.F("two")
	c.Stopped = &stop
	c.Steps[1].SummaryMsg = &stop
	d = approvalDetail(c, c, locks.Locks{}, i18n.English)
	seenByAI(c, &d)
	if len(d.StepsAI) != len(d.Steps) {
		t.Fatalf("%d steps, %d the AI tool knows", len(d.Steps), len(d.StepsAI))
	}
	for i := range d.Steps {
		if a := d.StepsAI[i]; !a.TargetHidden && a.Target != d.Steps[i].Target {
			t.Errorf("step %d: %q next to %q", i, a.Target, d.Steps[i].Target)
		}
	}
}

func TestSimpleChangesAndTheirKind(t *testing.T) {
	row := approval.PreviewRow{Field: "Account", After: "unlocked"}
	base := func() approval.Change {
		return approval.Change{AITool: "Example AI", Tool: "directory__modify", Connection: "directory", Action: "modify", Preview: &approval.Preview{Rows: []approval.PreviewRow{row}, Undo: "yes"}}
	}
	if c := base(); !simple(c) || kindOf(c) == "" {
		t.Error("one row that can be undone is simple")
	}
	for name, change := range map[string]func(*approval.Change){
		"no preview":     func(c *approval.Change) { c.Preview = nil },
		"two rows":       func(c *approval.Change) { c.Preview.Rows = append(c.Preview.Rows, row) },
		"no way back":    func(c *approval.Change) { c.Preview.Undo = "no" },
		"a task":         func(c *approval.Change) { c.Task = "Example" },
		"read a page":    func(c *approval.Change) { c.Read = []approval.Read{{}} },
		"not read first": func(c *approval.Change) { c.Preview.ReadFailed = true },
	} {
		c := base()
		change(&c)
		if simple(c) {
			t.Errorf("%s: simple", name)
		}
	}
	one, two, other := base(), base(), base()
	two.Input, other.Connection = `{"dn":"[id 2]"}`, "wiki"
	if kindOf(one) != kindOf(two) || kindOf(one) == kindOf(other) {
		t.Error("the kind is what is asked for, where and by whom")
	}
	stop := i18n.F("It stopped.")
	one.Stopped = &stop
	if kindOf(one) != "" {
		t.Error("a task that stopped is answered on its own")
	}
}

func TestAnApprovalTellsWhatTheSessionDidBefore(t *testing.T) {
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
	add := func(l reveal.Line) {
		t.Helper()
		l.Kind, l.Tool = reveal.KindCall, "directory__"+l.Action
		if l.Connection == "" {
			l.Connection = "directory"
		}
		if _, err := w.Add(l); err != nil {
			t.Fatal(err)
		}
	}
	c := keepChange(t, ops, approval.Change{Session: w.ID(), Tool: "directory__modify", Connection: "directory", Action: "modify", Input: `{"dn":"[id 1]"}`})
	add(reveal.Line{Action: "find_people", OK: true, Input: `{"name":"[name 1]"}`, Output: `{"rows":[{"n":"[name 1]"},{"n":"[name 2]"}]}`, Values: map[string]any{"[name 1]": "Ada Example"}})
	add(reveal.Line{Action: "find_people", OK: true, Output: `{"rows":[{}]}`})
	add(reveal.Line{Action: "unlock", OK: true, Change: true})
	add(reveal.Line{Action: "modify", OK: true, Change: true, DryRun: true})
	add(reveal.Line{Action: "delete", Change: true, Refused: true})
	add(reveal.Line{Action: "modify", Change: true, Approval: activity.ApprovalRequested, ApprovalID: c.ID})
	add(reveal.Line{Action: "find_people", OK: true})
	d, err := ops.Approval(ctx, c.ID)
	if err != nil || d.Story == nil || d.N != 6 {
		t.Fatalf("%+v %v", d.Story, err)
	}
	var got []string
	for _, s := range d.Story.Steps {
		got = append(got, s.Kind+" "+s.Title)
	}
	if s := d.Story; strings.Join(got, ", ") != "read Find people, change Unlock, read Modify, refused Delete" || s.Reads != 3 || s.Changes != 1 || s.Steps[0].Times != 2 || s.Steps[0].Found != 3 {
		t.Errorf("story: %+v", s)
	}
	if text, _ := json.Marshal(d.Story); strings.Contains(string(text), "Ada") || strings.Contains(string(text), "[name") {
		t.Errorf("the story holds a value: %s", text)
	}
	if d.Result != nil {
		t.Errorf("nothing ran yet: %+v", d.Result)
	}

	// The change runs under the approval.
	st, _, err := ops.approvals()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ops.DecideApproval(ctx, c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Use(w.ID(), c.ID); err != nil {
		t.Fatal(err)
	}
	add(reveal.Line{Action: "modify", Change: true, OK: true, Approval: activity.ApprovalApproved, ApprovalID: c.ID})
	if d, err = ops.Approval(ctx, c.ID); err != nil || d.Result == nil || d.Result.OK == nil || !*d.Result.OK {
		t.Errorf("result: %+v %v", d.Result, err)
	}
}

// A hidden field is offered beside a change only when the session that asked for it needed it.
func TestAnApprovalOffersTheFieldItsSessionNeeded(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	store, data, err := ops.open()
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	data.Connections = append(data.Connections, local.Connection{ID: "c1", Name: "site", Connector: "http", Created: time.Now().Add(-30 * 24 * time.Hour)})
	if err := store.Save(data); err != nil {
		t.Fatal(err)
	}
	session := approval.NewID()
	db := suggest.Store{Dir: ops.directory, Key: env}
	if err := db.Record(suggest.Entry{Connection: "c1", Field: "status", Moment: "asked", Session: session, Times: 1, Last: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for s, want := range map[string]bool{session: true, approval.NewID(): false} {
		c := keepChange(t, ops, approval.Change{Session: s, Tool: "site__post", Connection: "site", Action: "post", Input: `{}`})
		d, err := ops.Approval(ctx, c.ID)
		if err != nil || (d.Field != nil) != want {
			t.Errorf("offered %+v, want %v: %v", d.Field, want, err)
		}
	}
}
