// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/secrets"
)

// eachStep notes each order that meets the conditions.
func eachStep(where string) string {
	return `{"key":"note","system":"shop","action":"note","each":{"step":"find","list":"orders","where":[` + where + `]},
	 "input":{"id":{"item":"id"},"text":{"always":"seen"}}}`
}

var someOrders = map[string]any{"orders": []any{
	map[string]any{"id": 1, "login": "xk7qzp92", "created": "2026-03-01 10:00:00", "total": "12.50", "tags": []any{"New", "gift"}, "by": map[string]any{"email": "a@gmail.com"}},
	map[string]any{"id": 2, "login": "jane.doe", "created": "2026-02-27", "total": "3", "tags": []any{}, "by": map[string]any{"email": "jane@example.org"}},
	map[string]any{"id": 3, "login": "maria1987", "created": "2025-12-01T00:00:00Z", "total": 80, "tags": []any{"old"}},
}}

func TestTheWordsOfConditionsAgree(t *testing.T) {
	if !slices.Equal(contract.OwnLooks, []string{masking.ShapeNumber, masking.ShapeRandom, masking.ShapeWordAndNumber, masking.ShapeWord, masking.PromotionalWord}) ||
		!slices.Equal(contract.OwnMailDomains, []string{masking.DomainPublic, masking.DomainDisposable, masking.DomainOwn}) {
		t.Error("contract and masking have other words")
	}
	for _, w := range slices.Concat(contract.OwnLooks, contract.OwnMailDomains) {
		if lookWords(w).Plain() {
			t.Errorf("%q has no words", w)
		}
	}
	for _, is := range contract.OwnConditions {
		if s := WhereWords(contract.OwnWhere{Field: "a", Is: is, Value: "word"}, nil).English(); strings.Contains(s, "%") || !strings.HasPrefix(s, "Only when") {
			t.Errorf("%s: %s", is, s)
		}
	}
}

func TestAStepPicksFromAList(t *testing.T) {
	for _, c := range []struct{ where, want string }{
		{``, "1 2 3"},
		{`{"field":"login","is":"is","value":["Jane.Doe","nobody"]}`, "2"},
		{`{"field":"login","is":"is_not","value":["jane.doe","xk7qzp92"]}`, "3"},
		{`{"field":"tags","is":"contains","value":"new"}`, "1"},
		{`{"field":"tags","is":"contains_not","value":"new"}`, "2 3"},
		{`{"field":"login","is":"starts_with","value":"j"}`, "2"},
		{`{"field":"by.email","is":"ends_with","value":"example.org"}`, "2"},
		{`{"field":"by.email","is":"empty"}`, "3"},
		{`{"field":"tags","is":"not_empty"}`, "1 3"},
		{`{"field":"total","is":"more_than","value":10}`, "1 3"},
		{`{"field":"total","is":"less_than","value":10}`, "2"},
		{`{"field":"created","is":"newer_than_days","value":3}`, "1"},
		{`{"field":"created","is":"older_than_days","value":3},{"field":"total","is":"less_than","value":50}`, "2"},
		{`{"field":"login","is":"looks","value":["random","word and number"]}`, "1 3"},
		{`{"field":"by.email","is":"mail_domain","value":"public"}`, "1"},
		{`{"field":"id","is":"is","value":3}`, "3"},
	} {
		e, f := ownEngine(t, nil, map[string]string{"clean": own("", listStep+","+eachStep(c.where))})
		f.outs["list"] = someOrders
		r := startPlan(t, e, planOwnTask(t, e, "clean", Request{}))
		var got []string
		for _, x := range f.changes() {
			var in map[string]any
			_ = json.Unmarshal([]byte(strings.TrimPrefix(x, "note ")), &in)
			got = append(got, fmt.Sprint(in["id"]))
		}
		if s := strings.Join(got, " "); s != c.want || r.State != RunDone {
			t.Errorf("%s: %q, want %q (%s)", c.where, s, c.want, r.State)
		}
	}
}

func TestAStepOfAListIsPreviewedAndUndoneOneByOne(t *testing.T) {
	last := `,{"key":"tell","system":"desk","action":"send","input":{"text":{"from":{"step":"note","value":"text"}},"to":{"from":{"step":"note","value":"id","take":"all"}}}}`
	e, f := ownEngine(t, nil, map[string]string{"clean": own("", listStep+","+eachStep(`{"field":"total","is":"more_than","value":10}`)+last)})
	f.outs["list"] = someOrders
	p := planOwnTask(t, e, "clean", Request{})
	if n, _ := p.Changes(); n != 3 || len(p.Systems[1].Steps[0].Items) != 2 || p.Systems[1].Steps[0].Items[1].Preview == nil {
		t.Fatalf("%d changes: %+v", n, p.Systems[1].Steps[0])
	}
	if !p.Systems[2].Later || p.Details(p.Systems[2])[0].English() != "Text: from Add a note in shop" {
		t.Fatalf("the step after it: %+v", p.Details(p.Systems[2]))
	}
	r := startPlan(t, e, p)
	want := []string{`note {"id":"1","text":"seen"}`, `note {"id":"3","text":"seen"}`, `send {"text":"noted","to":["n1"]}`}
	if got := f.changes(); !slices.Equal(got, want) {
		t.Fatalf("ran %q", got)
	}
	if _, _, err := e.Undo(context.Background(), r.ID, []string{r.Plan.Systems[1].Steps[0].Items[0].ID}, false); err != nil {
		t.Fatal(err)
	}
	if got := f.changes()[3:]; !slices.Equal(got, []string{`unnote {"id":"1","text":"seen"}`}) {
		t.Fatalf("undid %q", got)
	}
}

// A list read after a change is picked from when the step runs, and a list that is too long is
// refused, never cut.
func TestAStepOfALaterOrLongList(t *testing.T) {
	first := `{"key":"tell","system":"shop","action":"send","input":{"text":{"always":"start"}}},`
	e, f := ownEngine(t, nil, map[string]string{"clean": own("", first+listStep+","+eachStep(`{"field":"login","is":"starts_with","value":"j"}`))})
	f.outs["list"] = someOrders
	p := planOwnTask(t, e, "clean", Request{})
	var words []string
	for _, m := range p.Details(p.Systems[2]) {
		words = append(words, m.English())
	}
	if want := []string{"For each one from List orders in shop", "Only when Sign-in name starts with “j”", "Id: Id of each one", "Text: seen"}; !slices.Equal(words, want) {
		t.Fatalf("said %q", words)
	}
	b, _ := json.Marshal(p.Binding())
	if !strings.Contains(string(b), `starts_with`) {
		t.Fatalf("an approval does not hold the condition: %s", b)
	}
	startPlan(t, e, p)
	if got := f.changes(); !slices.Equal(got, []string{`send {"text":"start"}`, `note {"id":"2","text":"seen"}`}) {
		t.Fatalf("ran %q", got)
	}

	var long []any
	for i := range contract.MaxStepItems + 1 {
		long = append(long, map[string]any{"id": i + 1, "login": "jo"})
	}
	e, f = ownEngine(t, nil, map[string]string{"clean": own("", listStep+","+eachStep(""))})
	f.outs["list"] = map[string]any{"orders": long}
	p = planOwnTask(t, e, "clean", Request{})
	if b := p.Blocked(); len(b) != 1 || !strings.Contains(b[0].English(), "more than 200") {
		t.Fatalf("a long list: %v", b)
	}
	if _, err := e.Start(context.Background(), p.ID, By{}, time.Time{}); !errors.Is(err, ErrBlocked) {
		t.Fatalf("it started: %v", err)
	}
	f.outs["list"] = map[string]any{"orders": []any{}}
	if p = planOwnTask(t, e, "clean", Request{}); p.Systems[1].LeftOut == nil {
		t.Fatal("an empty list is not left out")
	}
}

func TestConditionsAreJudgedOnWhatMayBeSeen(t *testing.T) {
	for _, where := range []string{`{"field":"login","is":"is","value":"jane.doe"}`, `{"field":"login","is":"is_not","value":"jane.doe"}`,
		`{"field":"login","is":"not_empty"}`, `{"field":"login","is":"empty"}`, `{"field":"login","is":"contains_not","value":"x"}`} {
		e, f := ownEngine(t, nil, map[string]string{"clean": own("", listStep+","+eachStep(where))})
		f.outs["list"] = map[string]any{"orders": []any{map[string]any{"id": 2, "login": "jane.doe"}}}
		seen := func(conn string, out any) any {
			raw, _ := json.Marshal(out)
			var v any
			_ = json.Unmarshal([]byte(strings.ReplaceAll(string(raw), "jane.doe", "[login 1]")), &v)
			return v
		}
		p := planOwnTask(t, e, "clean", Request{Seen: seen})
		if p.Systems[1].LeftOut == nil || len(p.Systems[1].Steps[0].Items) > 0 {
			t.Errorf("%s: picked by a hidden value: %+v", where, p.Systems[1])
		}
	}
	// What a value looks like may be judged when its copy says so.
	w := contract.OwnWhere{Field: "login", Is: contract.WhereLooks, Value: "random"}
	x := both{map[string]any{"login": "xk7qzp92"}, map[string]any{"login": map[string]any{"value": "[login 1]", "looks": "random"}}}
	if !meets(w, x, time.Now()) {
		t.Error("a fact the copy gives was not used")
	}
	x.seen = map[string]any{"login": "[login 1]"}
	if meets(w, x, time.Now()) {
		t.Error("a fact the copy does not give was used")
	}
}

func TestOlderThanDaysReadsDirectoryTimes(t *testing.T) {
	now := time.Date(2026, 2, 23, 12, 0, 0, 0, time.UTC)
	condition := contract.OwnWhere{Field: "authTimestamp", Is: contract.WhereOlder, Value: 180.0}
	for raw, want := range map[string]bool{"20250101080000Z": true, "20260222080000Z": false, "": false} {
		entry := map[string]any{"authTimestamp": raw}
		if got := meets(condition, both{entry, entry}, now); got != want {
			t.Errorf("older_than_days for %q = %t, want %t", raw, got, want)
		}
	}
}

func TestDatesCountedFromTheDayItRuns(t *testing.T) {
	step := `{"key":"tell","system":"shop","action":"send","input":{"text":{"days_ago":7}}}`
	e, f := ownEngine(t, nil, map[string]string{"clean": own("", step)})
	startPlan(t, e, planOwnTask(t, e, "clean", Request{}))
	if got := f.changes(); !slices.Equal(got, []string{`send {"text":"2026-02-23"}`}) {
		t.Fatalf("ran %q", got)
	}
	bad, _ := contract.ParseOwnTask([]byte(own("", strings.Replace(listStep, "find", "a", 1)+`,{"key":"b","system":"desk","action":"send","input":{"text":{"always":"x"},"to":{"days_ago":7}}},
	 {"key":"c","system":"shop","action":"note","each":{"step":"a","list":"orders","where":[{"field":"login2","is":"empty"}]},"input":{"id":{"item":"id"}}}`)))
	d, err := e.OwnDef(t.Context(), bad)
	if err != nil || len(d.Problems) != 2 || d.Problems[0].English() != "Step 2: To does not take a date." ||
		d.Problems[1].English() != "Step 3: List orders gives no orders.login2." {
		t.Fatalf("problems: %v %+v", err, d.Problems)
	}
}

func TestATaskAnAIToolWroteIsKeptAndSaved(t *testing.T) {
	dir := t.TempDir()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	e, _ := ownEngine(t, nil, nil)
	st := NewWrittenStore(dir, env)
	e.cfg.Written = st
	task, err := contract.ParseOwnTask([]byte(own("", listStep+","+eachStep(`{"field":"login","is":"is","value":"mei@example.org"}`))))
	if err != nil {
		t.Fatal(err)
	}
	w, err := st.Save(Written{Task: task, AITool: "Editor", Time: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Def(context.Background(), PrefixWritten+w.ID)
	if err != nil || d.Problem != nil || d.Written == nil || d.ID != PrefixWritten+w.ID {
		t.Fatalf("%v %+v", err, d)
	}
	if _, err := d.Share(func(s string) string { return strings.ReplaceAll(s, "mei@example.org", "[email 1]") }); err == nil || !strings.Contains(err.Error(), "names somebody") {
		t.Fatalf("a condition with an address was shared: %v", err)
	}
	if s, err := d.Share(func(s string) string { return s }); err != nil || s.Task.Steps[1].Each == nil || s.Task.Steps[1].Each.Step != "s1" || s.Task.Steps[1].Input["id"].Item != "id" {
		t.Fatalf("shared: %v %+v", err, s.Task)
	}
	saved, err := e.SaveWritten(w.ID, d.Written.Task, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Get(w.ID); got.SavedAs != saved.ID {
		t.Fatalf("saved as %q", got.SavedAs)
	}
	if w, err = st.Save(Written{Task: task, Time: time.Now(), Filled: 1}); err != nil {
		t.Fatal(err)
	}
	st.NoValues = func() bool { return true }
	if _, err := st.Get(w.ID); !errors.Is(err, ErrNotFound) || len(st.List()) != 1 {
		t.Fatalf("a value is kept where none may be: %v", err)
	}
	st.Sweep()
	st.NoValues = nil
	if list := st.List(); len(list) != 1 || list[0].Filled != 0 {
		t.Fatalf("after deleting those with values: %+v", list)
	}
	w = st.List()[0]
	st.Now = func() time.Time { return time.Now().Add(WrittenFor + time.Hour) }
	if _, err := st.Get(w.ID); !errors.Is(err, ErrNotFound) || len(st.List()) != 0 {
		t.Fatalf("it is kept too long: %v", err)
	}
}

func TestPromotionalWordPicksTheSameSignUpsWithHints(t *testing.T) {
	seen := func(conn string, out any) any {
		s := masking.Default("")
		s.Exceptions = []masking.Exception{{Field: "login", Rule: masking.Hints}}
		return masking.Mask(out, masking.NewTable(), s, conn, "", 0)
	}
	for _, view := range []Seen{nil, seen} {
		where := `{"field":"login","is":"looks","value":"promotional word"}`
		e, f := ownEngine(t, nil, map[string]string{"clean": own("", listStep+","+eachStep(where))})
		var rows []any
		for i, login := range []string{"win.htut", "seo.yeon", "best-deals-4471", "seo-rank-fast", "crypto-win-88", "xx-promo-2207", "loan.nguyen", "maria1987"} {
			rows = append(rows, map[string]any{"id": i + 1, "login": login, "name": login})
		}
		f.outs["list"] = map[string]any{"orders": rows}
		r := startPlan(t, e, planOwnTask(t, e, "clean", Request{Seen: view}))
		want := []string{`note {"id":"3","text":"seen"}`, `note {"id":"4","text":"seen"}`, `note {"id":"5","text":"seen"}`, `note {"id":"6","text":"seen"}`}
		if got := f.changes(); r.State != RunDone || !slices.Equal(got, want) {
			t.Errorf("hints %t: %s %v", view != nil, r.State, got)
		}
	}
}
