// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package sessions

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// What leaves the machine is a list somebody wrote down on purpose: a new field has to be added here
// too, after asking whether it can hold somebody's detail.
func TestOnlyTheseFieldsLeave(t *testing.T) {
	names := func(typ reflect.Type) string {
		var out []string
		for f := range typ.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			out = append(out, name)
		}
		return strings.Join(out, " ")
	}
	for typ, want := range map[reflect.Type]string{
		reflect.TypeFor[Out]():        "v tool began last ended purposes steps more cut cut_at",
		reflect.TypeFor[OutPurpose](): "text at",
		reflect.TypeFor[OutStep](): "at last times what system integration action title does found of hidden texts why fields about " +
			"untold decided decided_by ran changes systems undone",
	} {
		if got := names(typ); got != want {
			t.Errorf("%s has the fields %q, want %q", typ.Name(), got, want)
		}
	}
}

func TestOutNamesOnlyKnownSystems(t *testing.T) {
	at := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	two := 2
	s := Session{ID: "abcdefgh", Tool: "Example AI", Person: "1", Began: at, Last: at,
		Purposes: []Purpose{{N: 1, Own: "Ask Ada Example about Home Diary", Clean: "Ask [name] about home diary, Home Diary and diary-kit", At: at}},
		Steps: []Step{
			{N: 1, At: at, What: Read, System: "Example HR", Integration: "hr", Action: "find", Title: "Find people", Fields: []string{"email"}, About: []string{"[email 1]", "[phone 1]", "[file 1]"},
				From: map[string][]string{"[email 1]": {"diary", "hr"}, "[phone 1]": {"diary"}}, Found: &two},
			{N: 2, At: at, What: Changed, System: "Home Diary", Integration: "diary-kit", Action: "write_page", Title: "Write a page", Does: "add", Fields: []string{"page"}, About: []string{"[name 1]"}, Hidden: 3},
			{N: 3, At: at, What: Task, Title: "Copy Home Diary to Example HR", Task: "own-1", Run: "run-1", About: []string{"[id 1]", "[id 2]"},
				From: map[string][]string{"[id 1]": {"diary"}, "[id 2]": {"hr"}}, Ended: &RunEnd{Run: "run-1", State: "done", Changes: 4, Systems: 2, By: &By{Kind: ByApp, Name: "Ada's phone"}}},
			{N: 4, At: at, What: Shown, Title: "A plan for Ada"},
			{N: 5, At: at, What: Asked, System: "Example HR", Integration: "hr", Approval: "appr", Decision: &Decision{State: Approved, By: By{Kind: ByPerson, ID: "2", Name: "Tom Ellis"}}},
			{N: 6, At: at, What: Read, System: "Example HR", Integration: "hr", Action: "own_adas_list", Title: "Ada's list", Fields: []string{"adas_page"}},
			{N: 7, At: at, What: Refused, Title: "Close an account", Why: WhyRules},
		},
		Looks: []Look{{User: "2", Name: "Tom Ellis", Why: "A complaint"}}}
	o := s.Out(Known{System: func(name, _ string) bool { return name == "Example HR" },
		From: func(id string) bool { return id == "hr" }, Untold: []string{"Home Diary", "diary-kit"}})
	raw, _ := json.Marshal(o)
	for _, bad := range []string{"diary", "write_page", "Write a page", "[name 1]", "[phone 1]", "[file 1]", "[id 1]", "Ada", "Tom", "complaint", "own-1", "run-1", "appr\"", "\"page\""} {
		if strings.Contains(strings.ToLower(string(raw)), strings.ToLower(bad)) {
			t.Errorf("%q is in what leaves: %s", bad, raw)
		}
	}
	if o.Purposes[0].Text != "Ask [name] about [system], [system] and [system]" || o.Steps[2].Title != "Copy [system] to Example HR" {
		t.Errorf("texts %q and %q", o.Purposes[0].Text, o.Steps[2].Title)
	}
	if st := o.Steps[1]; !st.Untold || st.What != Changed || st.Hidden != 3 {
		t.Errorf("a step in a system that was not told: %+v", st)
	}
	if st := o.Steps[4]; st.Decided != Approved || st.DecidedBy != ByPerson {
		t.Errorf("a decided step: %+v", st)
	}
	if o.Steps[5].System != "Example HR" || o.Steps[6].Title != "Close an account" {
		t.Errorf("steps %+v", o.Steps[5:])
	}
	if got := o.Placeholders(); !slices.Equal(got, []string{"[email 1]", "[id 2]"}) {
		t.Errorf("placeholders %v", got)
	}
}

// A name can be a word of what stands for it, or start with it.
func TestTheNameOfASystemIsTakenOutOnce(t *testing.T) {
	scrub := Known{}.scrub([]string{"System", "home system", " "})
	for text, want := range map[string]string{
		"Look at System, system and Home System": "Look at [system], [system] and [system]",
		"system system":                          "[system] [system]",
		"systems of ecosystem":                   "systems of ecosystem",
	} {
		if got := scrub(text); got != want {
			t.Errorf("%q became %q, want %q", text, got, want)
		}
	}
}

func TestFitCutsTheMiddle(t *testing.T) {
	var s Session
	for i := range MaxSteps {
		s.Steps = append(s.Steps, Step{N: i + 1, What: Read, System: "Example HR", Action: "find", Title: strings.Repeat("x", 100), Of: i + 1})
	}
	o := s.Out(Known{System: func(string, string) bool { return true }})
	if err := o.Fit(MaxOut); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(o)
	if len(raw) > MaxOut || len(raw) < MaxOut*9/10 {
		t.Errorf("it takes %d bytes", len(raw))
	}
	if o.Cut+len(o.Steps) != MaxSteps || o.Steps[0].Of != 1 || o.Steps[len(o.Steps)-1].Of != MaxSteps || o.Steps[o.CutAt].Of != o.Steps[o.CutAt-1].Of+o.Cut+1 {
		t.Errorf("%d steps, %d cut at %d", len(o.Steps), o.Cut, o.CutAt)
	}
}
