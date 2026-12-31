// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// classified is a directory whose schema marks "pin" as secret.
type classified struct{ reads *int }

func (classified) Manifest() connector.Manifest {
	return connector.Manifest{Key: "vault", Version: "1", Actions: []connector.Action{{Key: "read", ReadOnly: true}},
		Classes: map[string]string{"badge": "identifier"}}
}

func (classified) Invoke(context.Context, connector.Call) (map[string]any, error) {
	return map[string]any{"pin": "4711", "badge": "B-1"}, nil
}

func (c classified) FieldClasses(context.Context, map[string]any) (map[string]connector.FieldClass, error) {
	*c.reads++
	return map[string]connector.FieldClass{"pin": {Class: "credential", Why: "the directory marks it confidential"}}, nil
}

func readTask(dry bool) *agentv2.Task {
	return &agentv2.Task{TaskId: "r", DryRun: dry, Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
		Connector: "vault", Action: "read", Connection: &agentv2.Connection{Id: "x", ConfigJson: []byte(`{}`)}}}}
}

func TestSchemaClassesAreLearnedOnUse(t *testing.T) {
	dir := t.TempDir()
	reads := 0
	a := New(Config{Registry: connector.NewRegistry(classified{&reads}), FieldClassesDir: dir})
	if r := a.RunLocal(context.Background(), readTask(true)); r.GetFailed() != nil {
		t.Fatal(r.GetFailed())
	}
	if reads != 0 {
		t.Fatal("a dry run read the schema")
	}
	if got := a.Masking().Rule("pin", "x"); got == masking.Never {
		t.Fatal("pin is never sent before the schema was read")
	}
	if r := a.RunLocal(context.Background(), readTask(false)); r.GetFailed() != nil {
		t.Fatal(r.GetFailed())
	}
	if got := a.Masking().Rule("pin", "x"); got != masking.Never {
		t.Fatalf("pin: %s", got)
	}
	if got := a.Masking().Rule("pin", "y"); got == masking.Never {
		t.Fatal("pin is never sent on another connection")
	}
	if c := a.Masking().Class("badge", "x"); c.Class != masking.Identifier || c.Source != masking.SourceConnector {
		t.Fatalf("badge: %+v", c)
	}
	a.RunLocal(context.Background(), readTask(false))
	if reads != 1 {
		t.Fatalf("the schema was read %d times", reads)
	}
	saved, err := LoadFieldClasses(dir)
	if err != nil || saved["x"].Schema["pin"].Class != "credential" || saved["x"].Connector != "vault" {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	// A new agent on the same directory knows it before any task.
	b := New(Config{Registry: connector.NewRegistry(classified{&reads}), FieldClassesDir: dir})
	if got := b.Masking().Rule("pin", "x"); got != masking.Never {
		t.Fatalf("reloaded pin: %s", got)
	}
}

func TestDeclaredFieldClasses(t *testing.T) {
	a := New(Config{Registry: connector.Builtin()})
	a.DeclareFieldClasses("h", "http", map[string]connector.FieldClass{"api_secret_value": {Class: "credential"}, "recovery": {Class: "credential", Why: "writeOnly"}})
	if got := a.Masking().Rule("recovery", "h"); got != masking.Never {
		t.Fatalf("recovery: %s", got)
	}
}

func TestObservedValuesClassAndAreNotKept(t *testing.T) {
	dir := t.TempDir()
	a := New(Config{Registry: connector.Builtin(), FieldClassesDir: dir})
	s := a.Masking()
	rows := []any{}
	for i := range 25 {
		rows = append(rows, map[string]any{"contact": fmt.Sprintf("person%d@example.org", i), "site": []string{"Main office", "Warehouse"}[i%2], "state": "open"})
	}
	out := masking.Mask(map[string]any{"rows": rows}, masking.NewTable(), s, "c1", "", 0).(map[string]any)
	if got := out["rows"].([]any)[0].(map[string]any)["contact"]; got != "[email 1]" {
		t.Fatalf("contact went out as %v", got)
	}
	if c := s.Class("contact", "c1"); c.Class != masking.Personal || c.Source != masking.SourceValues || c.Why != "25 of 25 values looked like email addresses" {
		t.Fatalf("contact: %+v", c)
	}
	raw, err := os.ReadFile(filepath.Join(dir, FieldClassesFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"person", "example.org", "Main office", "Warehouse", "open"} {
		if strings.Contains(string(raw), v) {
			t.Fatalf("the catalogue keeps %q:\n%s", v, raw)
		}
	}
	saved, _ := LoadFieldClasses(dir)
	if p := saved["c1"].Fields["contact"].Profile; p.Found[masking.DetectEmail] != 25 {
		t.Fatalf("saved %+v", p)
	}
}

func TestCatalogueMergeKeepsBothWriters(t *testing.T) {
	early := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a := LearnedClasses{Baseline: early.Add(time.Hour), Fields: map[string]CatalogueField{
		"x": {From: []string{FromResults}, FirstSeen: early.Add(time.Hour), Profile: masking.FieldProfile{Values: 9, Found: map[string]int{"email": 1}}}}}
	b := LearnedClasses{Baseline: early, Fields: map[string]CatalogueField{
		"x": {From: []string{FromSchema}, FirstSeen: early, Profile: masking.FieldProfile{Values: 4, Found: map[string]int{"email": 3}}},
		"y": {FirstSeen: early}}}
	m := mergeCatalogue(a, b)
	x := m.Fields["x"]
	if !m.Baseline.Equal(early) || !x.FirstSeen.Equal(early) || x.Profile.Values != 9 || x.Profile.Found["email"] != 3 ||
		len(x.From) != 2 || len(m.Fields) != 2 {
		t.Fatalf("%+v", m)
	}
}

func TestFieldsAfterTheBaselineAreNew(t *testing.T) {
	a := New(Config{Registry: connector.Builtin()})
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.classes.now = func() time.Time { return now }
	s := a.Masking()
	masking.Mask(map[string]any{"status": "open"}, masking.NewTable(), s, "c1", "", 0)
	now = now.Add(48 * time.Hour)
	masking.Mask(map[string]any{"status": "open", "state": "open"}, masking.NewTable(), s, "c1", "", 0)
	if c := s.Class("status", "c1"); c.Class != masking.Organisational {
		t.Fatalf("status: %+v", c)
	}
	if c := s.Class("state", "c1"); c.Class != masking.Personal || c.Why != masking.NewFieldWhy {
		t.Fatalf("state: %+v", c)
	}
	s.Classes = []masking.ClassChoice{{Field: "state", Conn: "c1", Class: masking.Organisational}}
	if c := s.Class("state", "c1"); c.Class != masking.Organisational {
		t.Fatalf("reviewed: %+v", c)
	}
}

// fieldModel answers with fixed classes and records what it was asked.
type fieldModel struct {
	answers map[string]string
	asked   []map[string]string
	delay   time.Duration
}

func (m *fieldModel) ClassifyFields(ctx context.Context, fields map[string]string) (map[string]string, error) {
	m.asked = append(m.asked, fields)
	if m.delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(m.delay):
		}
	}
	return m.answers, nil
}

type listing struct{}

func (listing) Manifest() connector.Manifest {
	return connector.Manifest{Key: "listing", Version: "1", Actions: []connector.Action{{Key: "read", ReadOnly: true}}}
}

func (listing) Invoke(context.Context, connector.Call) (map[string]any, error) {
	return map[string]any{}, nil
}

func (listing) FieldClasses(context.Context, map[string]any) (map[string]connector.FieldClass, error) {
	return map[string]connector.FieldClass{"badge_code": {Description: "Printed on the access card"},
		"room": {}, "state": {}, "pin": {Class: "credential"}}, nil
}

func TestTaskReturnsBeforeFieldClassification(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		model := &fieldModel{delay: 15 * time.Second, answers: map[string]string{"badge_code": "personal"}}
		a := New(Config{Registry: connector.NewRegistry(listing{}), FieldModel: model})
		defer a.StopFieldClassification()
		task := readTask(false)
		task.GetInvoke().Connector = "listing"
		start := time.Now()
		if r := a.RunLocal(t.Context(), task); r.GetSucceeded() == nil {
			t.Fatalf("task failed: %v", r)
		}
		if elapsed := time.Since(start); elapsed != 0 {
			t.Fatalf("task waited %v", elapsed)
		}
		s := a.Masking()
		if c := s.Class("badge_code", "x"); c.Source == masking.SourceModel {
			t.Fatal("class arrived before the answer")
		}
		time.Sleep(model.delay)
		synctest.Wait()
		if c := s.Class("badge_code", "x"); c.Source != masking.SourceModel || c.Class != masking.Personal {
			t.Fatalf("badge_code: %+v", c)
		}
	})
}

func TestFieldQuestionsCoverEveryUnclassifiedField(t *testing.T) {
	model := &fieldModel{}
	a := New(Config{Registry: connector.NewRegistry(listing{}), FieldModel: model})
	defer a.StopFieldClassification()
	f := a.classes
	fields := map[string]CatalogueField{}
	for i := range 401 {
		fields[fmt.Sprintf("field_%03d", i)] = CatalogueField{}
	}
	f.mu.Lock()
	f.conns["l"] = LearnedClasses{Connector: "listing", Fields: fields}
	f.startQuestion("l")
	f.mu.Unlock()
	f.questions.Wait()

	var sizes []int
	seen := map[string]bool{}
	for _, asked := range model.asked {
		sizes = append(sizes, len(asked))
		for name := range asked {
			if _, ok := fields[name]; !ok || seen[name] {
				t.Fatalf("unexpected or repeated field %q", name)
			}
			seen[name] = true
		}
	}
	if !slices.Equal(sizes, []int{200, 200, 1}) {
		t.Fatalf("questions of %v fields, want 200, 200 and 1", sizes)
	}
	if left := f.question("l"); len(left) != 0 {
		t.Fatalf("%d fields left to ask about", len(left))
	}
}

// failsSecond is a model that answers its first question and fails the second.
type failsSecond struct{ fieldModel }

func (m *failsSecond) ClassifyFields(ctx context.Context, fields map[string]string) (map[string]string, error) {
	if len(m.asked) == 1 {
		m.asked = append(m.asked, fields)
		return nil, errors.New("no answer")
	}
	return m.fieldModel.ClassifyFields(ctx, fields)
}

func TestFieldsOfAFailedQuestionAreAskedAboutAgain(t *testing.T) {
	model := &failsSecond{}
	f := newFieldClasses(connector.NewRegistry(), t.TempDir(), slog.New(slog.DiscardHandler))
	f.model = model
	fields := map[string]CatalogueField{}
	for i := range 450 {
		fields[fmt.Sprintf("field_%03d", i)] = CatalogueField{}
	}
	f.conns["c1"] = LearnedClasses{Fields: fields}
	f.ask(t.Context(), "c1")
	if len(model.asked) != 2 || len(f.question("c1")) != 250 {
		t.Fatalf("%d questions, %d fields left, want 2 and 250", len(model.asked), len(f.question("c1")))
	}
	f.ask(t.Context(), "c1")
	if len(model.asked) != 4 || len(f.question("c1")) != 0 {
		t.Fatalf("%d questions, %d fields left, want 4 and 0", len(model.asked), len(f.question("c1")))
	}
}

// An entry without askedMark, as versions 0.5.0 and earlier wrote them, may stand for a field the
// model was never asked about, unless the model gave the field a class.
func TestUnmarkedFieldsWithoutAnAnswerAreAskedAbout(t *testing.T) {
	c := LearnedClasses{
		Fields: map[string]CatalogueField{"answered": {}, "asked": {}, "unsure": {}},
		Model:  map[string]connector.FieldClass{"answered": {Class: "personal"}},
		ModelFor: map[string]string{"answered": modelKey("answered", ""), "unsure": modelKey("unsure", ""),
			"asked": askedMark + modelKey("asked", "")},
	}
	f := newFieldClasses(connector.NewRegistry(), "", slog.New(slog.DiscardHandler))
	f.conns["c1"] = c
	if got := f.question("c1"); !maps.Equal(got, map[string]string{"unsure": ""}) {
		t.Fatalf("asks about %v, want only unsure", got)
	}
}

func TestFieldQuestionsStopWithAgent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		model := &fieldModel{delay: 2 * time.Hour}
		a := New(Config{Registry: connector.NewRegistry(listing{}), FieldModel: model})
		a.classes.learn(t.Context(), "l", "listing", nil)
		time.Sleep(relearnAfter)
		a.classes.learn(t.Context(), "l", "listing", nil)
		synctest.Wait()
		start := time.Now()
		a.StopFieldClassification()
		if elapsed := time.Since(start); elapsed != 0 {
			t.Fatalf("shutdown waited %v", elapsed)
		}
		if len(model.asked) != 1 {
			t.Fatalf("asked %d times", len(model.asked))
		}
	})
}

func TestLocalModelOnlyTightens(t *testing.T) {
	model := &fieldModel{answers: map[string]string{"badge_code": "personal", "room": "identifier", "state": "organisational", "pin": "organisational"}}
	a := New(Config{Registry: connector.NewRegistry(listing{}), FieldModel: model})
	a.classes.learn(context.Background(), "l", "listing", map[string]any{})
	a.classes.questions.Wait()
	if len(model.asked) != 1 || model.asked[0]["badge_code"] != "Printed on the access card" {
		t.Fatalf("asked %+v", model.asked)
	}
	if _, ok := model.asked[0]["pin"]; ok {
		t.Fatal("asked about a field the schema classes")
	}
	s := a.Masking()
	if c := s.Class("badge_code", "l"); c.Class != masking.Personal || c.Source != masking.SourceModel {
		t.Fatalf("badge_code: %+v", c)
	}
	// a class looser than personal would loosen a field nothing else classes: it is left out
	if c := s.Class("room", "l"); c.Class != masking.Personal || c.Source != "" {
		t.Fatalf("room: %+v", c)
	}
	if c := s.Class("pin", "l"); c.Class != masking.Credential {
		t.Fatalf("pin: %+v", c)
	}
	// "state" is on the built-in list: the model agreeing changes nothing, and could not loosen it
	if c := s.Class("state", "l"); c.Class != masking.Organisational || c.Source != masking.SourceBuiltIn {
		t.Fatalf("state: %+v", c)
	}
}

// schemaCount is listing, counting how often its schema is read.
type schemaCount struct {
	listing
	n   *int
	err error
}

func (c schemaCount) FieldClasses(ctx context.Context, config map[string]any) (map[string]connector.FieldClass, error) {
	*c.n++
	if c.err != nil {
		return nil, c.err
	}
	return c.listing.FieldClasses(ctx, config)
}

func TestSchemaEveryCountsTheReadsOfOtherAgents(t *testing.T) {
	for name, c := range map[string]struct {
		every time.Duration
		err   error
		want  int
	}{
		"each agent for itself":  {0, nil, 2},
		"shared":                 {time.Hour, nil, 1},
		"shared, and it failed":  {time.Hour, errors.New("no more calls"), 1},
		"shared, and it is time": {time.Nanosecond, nil, 2},
		"never":                  {-1, nil, 0},
	} {
		n, dir := 0, t.TempDir()
		for range 2 {
			a := New(Config{Registry: connector.NewRegistry(schemaCount{n: &n, err: c.err}), FieldClassesDir: dir, SchemaEvery: c.every})
			a.classes.learn(context.Background(), "l", "listing", map[string]any{})
			time.Sleep(time.Millisecond)
		}
		if n != c.want {
			t.Errorf("%s: read %d times, want %d", name, n, c.want)
		}
	}
}

// The names kept of a spreadsheet's columns leave out those that are somebody's address.
func TestLoadFieldClassesLeavesOutValues(t *testing.T) {
	dir := t.TempDir()
	const one = `"schema":{"ann@example.org":{},"price":{}},"fields":{"ann@example.org":{},"price":{}},` +
		`"model":{"ann@example.org":{},"price":{}},"model_for":{"ann@example.org":"x","price":"x"}`
	if err := os.WriteFile(filepath.Join(dir, FieldClassesFile), []byte(`{"connections":{"lists":{"connector":"spreadsheet",`+one+
		`},"other":{"connector":"vault",`+one+`}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFieldClasses(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"lists": 1, "other": 2} {
		if c := got[id]; len(c.Schema) != want || len(c.Fields) != want || len(c.Model) != want || len(c.ModelFor) != want {
			t.Errorf("%s: %+v", id, c)
		}
	}
}
