// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

const taskActions = `"actions":{"find":{"read_only":true},"disable":{"undo":"enable"},"enable":{},"remove":{"undo":false}}`

func TestParseReadsTaskSteps(t *testing.T) {
	raw := `{"key":"x","language":6,` + taskActions + `,"tasks":[
		{"key":"leaving","title":"Turn off their account","recipe":"someone_leaving","steps":[
			{"key":"find","title":"Find the account","action":"find","input":{"email":"input.person.email"}},
			{"key":"off","title":"Turn off the account","action":"disable","input":{"id":"steps.find.out.id"},"when":"steps.find.ok"}]},
		{"key":"unlock","title":"Unlock an account","family":"people","inputs":[{"key":"who","label":"Who","type":"person","required":true}],
			"steps":[{"key":"on","title":"Turn on the account","action":"enable","input":{"id":"input.who.id"}}]}]}`
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if need, _ := m.LanguageNeeded(); need != TasksLanguage {
		t.Fatalf("language needed: %d", need)
	}
	if !m.Tasks[0].Changes(m) || len(m.Tasks[1].Inputs) != 1 {
		t.Fatalf("tasks: %+v", m.Tasks)
	}
	if _, err := Parse([]byte(strings.Replace(raw, `"language":6,`, `"language":5,`, 1))); err == nil || !strings.Contains(err.Error(), `task steps needs "language": 6`) {
		t.Fatalf("language 5: %v", err)
	}
}

func TestParseRefusesBadTaskSteps(t *testing.T) {
	for want, task := range map[string]string{
		"declares none of its own": `{"key":"a","title":"t","recipe":"someone_leaving","inputs":[{"key":"p","label":"P","type":"person"}],"steps":[{"key":"s","title":"S","action":"enable"}]}`,
		"not an earlier step":      `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"enable","input":{"id":"steps.t.out.id"}},{"key":"t","title":"T","action":"find"}]}`,
		"no recipe":                `{"key":"a","title":"t","recipe":"party","steps":[{"key":"s","title":"S","action":"enable"}]}`,
		"a report only reads":      `{"key":"a","title":"t","recipe":"report","steps":[{"key":"s","title":"S","action":"enable"}]}`,
		"cannot be undone":         `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"remove","undo":{"action":"enable"}}]}`,
		"only reads, so it cannot": `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"disable","undo":{"action":"find"}}]}`,
		"choice and has no":        `{"key":"a","title":"t","inputs":[{"key":"c","label":"C","type":"choice"}],"steps":[{"key":"s","title":"S","action":"find"}]}`,
		"unknown type":             `{"key":"a","title":"t","inputs":[{"key":"c","label":"C","type":"colour"}],"steps":[{"key":"s","title":"S","action":"find"}]}`,
		"wait_days is 1 to 90":     `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"enable","wait_days":91}]}`,
		"only a step that reads":   `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"enable","show":{"label":"L","value":"out"}}]}`,
		"has no request and no":    `{"key":"a","title":"t"}`,
		"joins the recipe report":  `{"key":"a","title":"t","recipe":"helpdesk_report","steps":[{"key":"s","title":"S","action":"find"}]}`,
		"only a ready-made report": `{"key":"a","title":"t","sections":["shop"],"steps":[{"key":"s","title":"S","action":"find"}]}`,
	} {
		_, err := Parse([]byte(`{"key":"x","language":6,` + taskActions + `,"tasks":[` + task + `]}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestRecipesAreWellFormed(t *testing.T) {
	keys := map[string]bool{}
	for _, r := range Recipes() {
		keys[r.Key] = true
		if err := checkInputs(r.Key, r.Inputs); err != nil || r.Title == "" || r.Description == "" || r.Family == "" {
			t.Errorf("%s: %v", r.Key, err)
		}
	}
	for _, k := range []string{"update_website", "refund_order", "someone_leaving", "someone_joining", "announcement", "report", "helpdesk_report", "website_report"} {
		if !keys[k] {
			t.Errorf("no recipe %s", k)
		}
	}
	if !IsReport("helpdesk_report") || IsReport("refund_order") || Recipe("helpdesk_report").Sections[0] != "helpdesk" {
		t.Error("the helpdesk report is a report of helpdesk sections")
	}
	if SectionFamily(Task{}, &Module{Category: "assets"}) != "devices" || SectionFamily(Task{Family: "shop"}, nil) != "shop" {
		t.Error("section families")
	}
}

func TestParseReadsWhichAccountStatesATaskFits(t *testing.T) {
	raw := `{"key":"x","language":8,` + taskActions + `,"tasks":[
		{"key":"unlock","title":"Unlock an account","fits":["off"],"inputs":[{"key":"who","label":"Who","type":"person","required":true}],
			"steps":[{"key":"on","title":"Turn on the account","action":"enable","input":{"id":"input.who.id"}}]}]}`
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if need, what := m.LanguageNeeded(); need != FitsLanguage || what != "fits" || m.Tasks[0].Fits[0] != "off" {
		t.Fatalf("language needed: %d %q, fits %v", need, what, m.Tasks[0].Fits)
	}
	if _, err := Parse([]byte(strings.Replace(raw, `"language":8,`, `"language":7,`, 1))); err == nil || !strings.Contains(err.Error(), `fits needs "language": 8`) {
		t.Fatalf("language 7: %v", err)
	}
	if _, err := Parse([]byte(strings.Replace(raw, `["off"]`, `["locked"]`, 1))); err == nil || !strings.Contains(err.Error(), "fits names one of off, two_step_off") {
		t.Fatalf("unknown state: %v", err)
	}
}

func TestJoiningTasksNeedLanguage11(t *testing.T) {
	const create = `{"key":"c","title":"C","action":"enable","input":{"password":"input.password"}}`
	module := func(language, task string) string {
		return `{"key":"x","language":` + language + `,` + taskActions + `,"tasks":[` + task + `]}`
	}
	good := map[string]string{
		"the recipe":  `{"key":"a","title":"t","recipe":"someone_joining","sign_in":"'https://example.org'","steps":[` + create + `]}`,
		"an input":    `{"key":"a","title":"t","inputs":[{"key":"password","label":"P","type":"new_password"}],"steps":[` + create + `]}`,
		"admin":       `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"enable","optional":true,"off":true,"admin":true}]}`,
		"taken":       `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"find","taken":"''"}]}`,
		"other input": `{"key":"a","title":"t","recipe":"someone_joining","steps":[{"key":"c","title":"C","action":"enable","input":{"id":"input.password_hint"}}]}`,
	}
	for name, task := range good {
		m, err := Parse([]byte(module("11", task)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if need, _ := m.LanguageNeeded(); need != JoiningLanguage {
			t.Errorf("%s: language %d", name, need)
		}
		if _, err := Parse([]byte(module("10", task))); err == nil || !strings.Contains(err.Error(), `"language": 11`) {
			t.Errorf("%s in language 10: %v", name, err)
		}
	}
	for want, task := range map[string]string{
		"so it starts off":            `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"enable","admin":true}]}`,
		"no administrator rights":     `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"find","optional":true,"off":true,"admin":true}]}`,
		"only a step that reads has":  `{"key":"a","title":"t","steps":[{"key":"s","title":"S","action":"enable","taken":"''"}]}`,
		"only a recipe has starts":    `{"key":"a","title":"t","starts":"d","inputs":[{"key":"d","label":"D","type":"date"}],"steps":[{"key":"s","title":"S","action":"find"}]}`,
		"input has admin_apart":       `{"key":"a","title":"t","inputs":[{"key":"p","label":"P","type":"person","admin_apart":true}],"steps":[{"key":"s","title":"S","action":"find"}]}`,
		"someone_joining has sign_in": `{"key":"a","title":"t","sign_in":"'x'","steps":[{"key":"s","title":"S","action":"find"}]}`,
		"passed on as it is":          `{"key":"a","title":"t","recipe":"someone_joining","steps":[{"key":"s","title":"S","action":"enable","input":{"note":"'pw: ' + input.password"}}]}`,
		"input.when":                  `{"key":"a","title":"t","recipe":"someone_joining","steps":[{"key":"s","title":"S","action":"enable","input":{"when":"get(input, 'password')"}}]}`,
		"passed on as it is, as":      `{"key":"a","title":"t","recipe":"someone_joining","steps":[{"key":"s","title":"S","action":"enable","when":"input.password != ''"}]}`,
	} {
		if _, err := Parse([]byte(module("11", task))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestAStepThatReadsNowNeedsLanguage14(t *testing.T) {
	for expr, want := range map[string]int{
		"day(now, -30)":  JobsLanguage,
		"'open now'":     TasksLanguage,
		"conn.now + ''":  TasksLanguage,
		"input.now_open": TasksLanguage,
	} {
		m := Module{Tasks: []Task{{Key: "t", Steps: []Step{{Key: "s", Action: "a", Input: map[string]string{"x": expr}}}}}}
		if need, _ := m.LanguageNeeded(); need != want {
			t.Errorf("%s needs language %d, want %d", expr, need, want)
		}
	}
}

func TestSignUpSignsNeedLanguage27(t *testing.T) {
	for expr, want := range map[string]int{
		"signs(row.login)":                       SignsLanguage,
		"signs (row.login, row.name).join(', ')": SignsLanguage,
		"'signs(row.login)'":                     TasksLanguage,
		"row.signs":                              TasksLanguage,
	} {
		step := Step{Show: &StepShow{Columns: []ShowColumn{{Value: expr}}}}
		m := Module{Tasks: []Task{{Steps: []Step{step}}}}
		if need, _ := m.LanguageNeeded(); need != want {
			t.Errorf("%s needs language %d, want %d", expr, need, want)
		}
	}
}

func TestChangingTeamNeedsLanguage15(t *testing.T) {
	module := func(language, step string) string {
		return `{"key":"x","language":` + language + `,` + taskActions + `,"tasks":[{"key":"a","title":"t","recipe":"changing_team","steps":[` + step + `]}]}`
	}
	const (
		join  = `{"key":"s","title":"S","action":"enable","each":"input.person.new_groups"}`
		admin = `{"key":"s","title":"S","action":"enable","each":"input.person.new_admin_groups","optional":true,"off":true`
	)
	for _, step := range []string{join, admin + `,"admin":true}`} {
		m, err := Parse([]byte(module("15", step)))
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if need, _ := m.LanguageNeeded(); need != ChangingLanguage {
			t.Errorf("%s needs language %d", step, need)
		}
	}
	if _, err := Parse([]byte(module("14", join))); err == nil || !strings.Contains(err.Error(), `needs "language": 15`) {
		t.Errorf("in language 14: %v", err)
	}
	for _, step := range []string{admin + `}`, strings.Replace(admin, "person.new_admin_groups", "colleague.admin_groups", 1) + `}`,
		strings.Replace(admin, "input.person.new_admin_groups", "input['colleague']['admin_groups']", 1) + `}`} {
		if _, err := Parse([]byte(module("15", step))); err == nil || !strings.Contains(err.Error(), `add "admin": true`) {
			t.Errorf("%s: %v", step, err)
		}
	}
}
