// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

// taskPeople is the people connector with a module whose task joins "Someone is leaving".
type taskPeople struct {
	*people
	m *contract.Module
}

func (p taskPeople) Module() *contract.Module { return p.m }

func TestRunTaskWaitsForApprovalThenRunsTheSameCall(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"people","language":6,"actions":{"find":{"read_only":true},"remove":{}},
		"tasks":[{"key":"leaving","title":"Remove them","recipe":"someone_leaving",
		"steps":[{"key":"remove","title":"Remove them","action":"remove","input":{"email":"input.person.email"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	cfg.StateDir = t.TempDir()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := tasks.NewStore(cfg.StateDir, env)

	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	removed := 0
	counted := cfg.Run
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if !task.GetDryRun() && task.GetInvoke().GetAction() == "remove" {
			removed++
			now, _ := doing.Snapshot(ctx, cfg.StateDir, "")
			if len(now) != 1 || now[0].System != "crm" || now[0].Step != "Remove them" || now[0].Who != "t" || now[0].AskedBy != "tool" || now[0].Stoppable {
				t.Errorf("live task: %+v", now)
			}
		}
		return counted(ctx, task)
	}
	cfg.Tasks = tasks.New(tasks.Config{Store: store, Run: cfg.Run, Conns: func() ([]tasks.Conn, error) {
		return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}}, nil
	}})
	run := `{"task":"recipe:someone_leaving","inputs":{"person":"ann@example.com"}}`
	got := stepSession(t, cfg, initialize,
		call(2, "tasks", `{}`),
		call(7, "run_task", `{"task":"recipe:someone_leaving","inputs":{"person":"[email 99]"}}`),
		call(3, "run_task", run),
		decide(t, st, true),
		call(4, "run_task", run),
		call(5, "tasks", `{"search":"Someone leaving"}`),
		call(6, "tasks", `{"search":"payroll"}`))
	if text, isErr := resultText(t, got[7]); !isErr || !strings.Contains(text, "[email 99]") {
		t.Fatalf("unknown placeholder: %s", text)
	}
	if text, _ := resultText(t, got[2]); !strings.Contains(text, `{"id":"recipe:someone_leaving","title":"Someone is leaving"}`) {
		t.Fatalf("tasks: %s", text)
	}
	if text, _ := resultText(t, got[5]); !strings.Contains(text, `"required":["person"]`) || !strings.Contains(text, `"systems":["crm"]`) ||
		strings.Contains(text, "task:crm:leaving") {
		t.Fatalf("one task: %s", text)
	}
	if text, _ := resultText(t, got[6]); !strings.Contains(text, "no task has these words") || !strings.Contains(text, "recipe:someone_leaving") {
		t.Fatalf("no task found: %s", text)
	}
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("held: %s", text)
	}
	// The held call ran nothing; the approved one ran the step once.
	if text, isErr := resultText(t, got[4]); isErr || !strings.Contains(text, `"state":"done"`) || removed != 1 || p.last["email"] != "ann@example.com" {
		t.Fatalf("approved: %s %v", text, p.last)
	}
	list, _ := st.List()
	if len(list) != 1 || list[0].State != approval.Used || list[0].Task != "Someone is leaving" || len(list[0].Steps) != 1 {
		t.Fatalf("kept: %+v", list)
	}
}

func TestRunTaskSaysWhyItsCheckStopsIt(t *testing.T) {
	for name, c := range map[string]struct{ index, why, found string }{
		"problem": {"", "Not run: The check found a problem in crm.", "held back from the AI tool"},
		"unread": {`"index":{"kinds":[{"kind":"person","label":"People","action":"find","rows":"out.people","fields":{"id":"row.id","title":"row.name"}}]},`,
			"Not run: The list of people in crm has not been read", "Refresh it"},
	} {
		t.Run(name, func(t *testing.T) {
			m, err := contract.Parse([]byte(`{"key":"people","language":6,"actions":{"find":{"read_only":true},"remove":{}},` + c.index + `
				"tasks":[{"key":"leaving","title":"Remove them","recipe":"someone_leaving",
				"steps":[{"key":"remove","title":"Remove them","action":"remove","input":{"id":"input.person.id"}}]}]}`))
			if err != nil {
				t.Fatal(err)
			}
			p := &people{}
			ran := 0
			cfg, st, _ := holding(t, p, &ran)
			tp := taskPeople{p, m}
			cfg.Registry = connector.NewRegistry(tp)
			cfg.Tasks = tasks.New(tasks.Config{Run: func(context.Context, *agentv2.Task) (*agentv2.Result, string) {
				return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{
					OutputJson: []byte(`{"problems":["The account is locked."]}`)}}}, ""
			}, Conns: func() ([]tasks.Conn, error) {
				return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}}, nil
			}})
			got := session(t, cfg, initialize, call(2, "run_task", `{"task":"recipe:someone_leaving","inputs":{"person":"ann@example.com"}}`))
			raw := compactJSON(got[2])
			if !strings.Contains(raw, c.why) || !strings.Contains(raw, c.found) || !strings.Contains(raw, `"isError":true`) || strings.Contains(raw, refusedKey) {
				t.Fatalf("answer: %s", raw)
			}
			if list, _ := st.List(); len(list) != 0 {
				t.Fatalf("asked for approval: %+v", list)
			}
		})
	}
}

func TestRunTaskSaysThatAListWasCut(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"people","language":6,"actions":{"find":{"read_only":true},"remove":{}},
		"tasks":[{"key":"out","title":"Remove several","inputs":[{"key":"who","label":"Who","type":"list"}],
		"steps":[{"key":"remove","title":"Remove them","action":"remove","each":"input.who","input":{"email":"item"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Conns: func() ([]tasks.Conn, error) {
		return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}}, nil
	}})
	who := make([]string, 250)
	for i := range who {
		who[i] = fmt.Sprintf("p%d@example.com", i)
	}
	args := map[string]any{"task": "task:crm:out", "inputs": map[string]any{"who": who}}
	run := compactJSON(args)
	args["dry_run"] = true
	got := stepSession(t, cfg, initialize, call(2, "run_task", compactJSON(args)), call(3, "run_task", run), decide(t, st, true), call(4, "run_task", run))
	const want = "Remove them in crm: only the first 200 of 250 are included."
	for _, i := range []float64{2, 4} {
		if text, isErr := resultText(t, got[i]); isErr || !strings.Contains(text, `"cut":["`+want+`"]`) {
			t.Fatalf("answer %v: %.300s", i, text)
		}
	}
	list, _ := st.List()
	if len(list) != 1 || list[0].Steps[0].Summary != want {
		t.Fatalf("the approval does not say it: %d", len(list))
	}
}

func TestRunTaskGivesAReportPageWithStandIns(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"people","language":6,"category":"helpdesk","actions":{"find":{"read_only":true},"remove":{}},
		"tasks":[{"key":"tickets","title":"Tickets","recipe":"report","steps":[
		{"key":"count","title":"Count","action":"find","input":{"from":"input.period.from"},
		 "show":{"label":"Tickets","rows":"[out]","columns":[{"label":"Opened","value":"size(out.items)"},{"label":"Contact","value":"out.email"}]}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := &people{}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Conns: func() ([]tasks.Conn, error) {
		return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}}, nil
	}})
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"recipe:helpdesk_report","inputs":{"period":"last_week"}}`))
	text, isErr := resultText(t, got[2])
	if isErr || !strings.Contains(text, `"page"`) || !strings.Contains(text, "Opened") || !strings.Contains(text, `"before"`) {
		t.Fatalf("report: %s", text)
	}
	if !strings.Contains(text, `"label":"Opened","value":"25","was":"25"`) {
		t.Errorf("the count is not given: %s", text)
	}
	if strings.Contains(text, `"systems"`) {
		t.Errorf("the page comes with what its steps read: %s", text)
	}
	if strings.Contains(text, "ann@example.com") {
		t.Fatalf("the page names a person: %s", text)
	}
}

// shopClasses are what the shop's connector says its fields hold.
type shopClasses map[string]masking.Classed

func (c shopClasses) Classes(string) map[string]masking.Classed { return c }

func TestReportListsGiveCountsAsNumbers(t *testing.T) {
	org := masking.Classed{Class: masking.Organisational, Source: masking.SourceConnector}
	set := masking.Default("")
	set.Schemas = shopClasses{"product": org, "quantity": org, "number": org}
	conns := []local.Connection{{ID: "c1", Name: "shop"}}
	list := func() *tasks.List {
		return &tasks.List{Label: "Best sellers",
			Columns: []string{"Product", "Sold", "Order", "Buyer", "Seller", "Share"},
			Fields:  []string{"product", "quantity", "number", "name", "name", ""},
			Rows:    [][]string{{"Oak table", "1,150", "150", "Ana Pop", "Dan Ionescu", "12"}, {"Lamp", "150", "151", "Nan", "Inf", "3"}}}
	}
	rows := func(set masking.Settings) []map[string]any {
		s := &server{cfg: Config{Masking: set, Rows: 20, Registry: connector.NewRegistry()}, table: masking.NewTable()}
		s.table.Token(150.0, "user_id") // an account's id, equal to a number sold
		var taint *readInfo
		page := s.pageResult(&tasks.Report{Sections: []*tasks.Section{{Conn: "shop", Lists: []*tasks.List{list()}}}}, conns, &taint)
		return page["sections"].([]map[string]any)[0]["lists"].([]map[string]any)[0]["rows"].([]map[string]any)
	}
	got := rows(set)
	if got[0]["product"] != "Oak table" || got[0]["sold"] != 1150.0 || got[1]["sold"] != 150.0 {
		t.Errorf("counts: %v", got)
	}
	if got[0]["order"] == 150.0 {
		t.Errorf("an order number equal to a hidden id is sent: %v", got[0])
	}
	seen := map[any]bool{}
	for _, row := range got {
		for _, col := range []string{"buyer", "seller", "share"} {
			v, _ := row[col].(string)
			if len(masking.Tokens(v)) != 1 || seen[v] {
				t.Errorf("%s is not a placeholder of its own: %v", col, row)
			}
			seen[v] = true
		}
	}
	set.Exceptions = []masking.Exception{{Field: "quantity", Rule: masking.Standin}}
	if v, ok := rows(set)[0]["sold"].(string); !ok || len(masking.Tokens(v)) != 1 {
		t.Errorf("the owner hides quantity, and it is sent: %v", v)
	}
}

func TestReportsKeepSignUpSignsFromTheAITool(t *testing.T) {
	for _, level := range []string{masking.Masked, masking.Real} {
		s := &server{cfg: Config{Masking: masking.Settings{Level: level}, Rows: 20, Registry: connector.NewRegistry()}, table: masking.NewTable()}
		var taint *readInfo
		page := s.pageResult(&tasks.Report{Sections: []*tasks.Section{{Conn: "site",
			Figures: []*tasks.Figure{{Label: "Signs", Value: masking.PromotionalWord, Signs: true}},
			Lists: []*tasks.List{{Label: "Accounts", Columns: []string{"Name", "Signs"}, Fields: []string{"name", ""}, Signs: []bool{false, true},
				Rows: [][]string{{"promo2207", masking.PromotionalWord}, {"lee", ""}}}}}}},
			[]local.Connection{{ID: "c1", Name: "site"}}, &taint)
		section := page["sections"].([]map[string]any)[0]
		if text := compactJSON(section); strings.Contains(text, masking.PromotionalWord) {
			t.Errorf("%s: the signs are sent: %s", level, text)
		}
		for _, row := range section["lists"].([]map[string]any)[0]["rows"].([]map[string]any) {
			if row["signs"] != signsNotShown {
				t.Errorf("%s: a row says whether it has signs: %v", level, row)
			}
		}
	}
}

func TestReportListsHideEveryNameOfTheRowInItsText(t *testing.T) {
	set := masking.Default("")
	set.Exceptions = []masking.Exception{{Field: "subject", Rule: masking.Record}}
	s := &server{cfg: Config{Masking: set, Rows: 1, Registry: connector.NewRegistry()}, table: masking.NewTable()}
	var taint *readInfo
	page := s.pageResult(&tasks.Report{Sections: []*tasks.Section{{Conn: "desk", Lists: []*tasks.List{{Label: "Tickets",
		Columns: []string{"Subject", "Raised by", "Given to"},
		Fields:  []string{"subject", "name", "name"},
		Rows:    [][]string{{"Ana Pop asks Dan Ionescu for a laptop", "Ana Pop", "Dan Ionescu"}}}}}}},
		[]local.Connection{{ID: "c1", Name: "desk"}}, &taint)
	row := page["sections"].([]map[string]any)[0]["lists"].([]map[string]any)[0]["rows"].([]map[string]any)[0]
	text := compactJSON(row)
	if !strings.Contains(text, "for a laptop") || strings.Contains(text, "Ana") || strings.Contains(text, "Ionescu") {
		t.Errorf("the text names a person of its row, or is not sent: %s", text)
	}
	for _, col := range []string{"raised_by", "given_to"} {
		if v, ok := row[col].(string); !ok || len(masking.Tokens(v)) != 1 {
			t.Errorf("%s is not one placeholder: %s", col, text)
		}
	}
}

// ownConfig has the systems crm and desk, whose email addresses desk sends as they are, and an
// own task that turns what crm finds into a change on desk.
func ownConfig(t *testing.T, always bool) (Config, *approval.Store, *people, *int) {
	t.Helper()
	m, err := contract.Parse([]byte(`{"key":"people","language":9,"actions":{"find":{"title":"Find people","read_only":true},
		"remove":{"title":"Remove them","always_approve":` + strconv.FormatBool(always) + `,
		  "input_schema":{"type":"object","properties":{"email":{"type":"string"},"note":{"type":"string"},"why":{"type":"string"}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	cfg.Locks = locks.Locks{}
	removed, counted := 0, cfg.Run
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if !task.GetDryRun() && task.GetInvoke().GetAction() == "remove" {
			removed++
		}
		return counted(ctx, task)
	}
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	conns := []local.Connection{{ID: "c1", Name: "crm", Connector: "people"}, {ID: "c2", Name: "desk", Connector: "people"}}
	cfg.Load = func() (local.Data, error) { return local.Data{Connections: conns}, nil }
	cfg.Masking.Exceptions = []masking.Exception{{Field: "email", Conn: "c2", Rule: masking.Real}}
	own := tasks.NewOwnStore(t.TempDir(), nil)
	task, err := contract.ParseOwnTask([]byte(`{"name":"Tidy up for bo@example.com","systems":{"a":{"integration":"people","name":"crm"},"b":{"integration":"people","name":"desk"}},
		"inputs":[{"key":"why","label":"Why, for bo@example.com?","type":"text","default":"bo@example.com asked"}],"steps":[
		{"key":"find","system":"a","action":"find"},
		{"key":"remove","system":"b","action":"remove","input":{"email":{"from":{"step":"find","value":"email"}},"note":{"always":"bo@example.com said so"},"why":{"ask":"why"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	task.ID = "tidy"
	if _, err := own.Save(task); err != nil {
		t.Fatal(err)
	}
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Own: own, Conns: func() ([]tasks.Conn, error) {
		var out []tasks.Conn
		for _, c := range conns {
			out = append(out, tasks.Conn{Connection: c, C: tp})
		}
		return out, nil
	}})
	return cfg, st, p, &removed
}

func TestAnOwnTaskKeepsOneSystemsValuesFromAnothersMasking(t *testing.T) {
	cfg, _, p, _ := ownConfig(t, false)
	got := stepSession(t, cfg, initialize,
		call(2, "tasks", `{"search":"tidy"}`),
		call(3, "run_task", `{"task":"own:tidy","dry_run":true}`),
		call(4, "run_task", `{"task":"own:tidy","inputs":{"why":"spring cleaning"}}`))
	list, _ := resultText(t, got[2])
	if !strings.Contains(list, `"id":"own:tidy"`) || !strings.Contains(list, "Tidy up for [hidden]") || strings.Contains(list, `"default"`) {
		t.Fatalf("tasks: %s", list)
	}
	plan, _ := resultText(t, got[3])
	for _, want := range []string{`"email":"from an earlier step"`, `"note":"set in the task"`, `"step":"@remove"`} {
		if !strings.Contains(plan, want) {
			t.Errorf("the plan has no %s: %s", want, plan)
		}
	}
	run, isErr := resultText(t, got[4])
	if isErr || p.last["email"] != "ann@example.com" || p.last["note"] != "bo@example.com said so" || !strings.Contains(run, "not shown") {
		t.Fatalf("run: %s %v", run, p.last)
	}
	for name, text := range map[string]string{"tasks": list, "plan": plan, "run": run} {
		if strings.Contains(text, "ann@") || strings.Contains(text, "bo@") {
			t.Errorf("%s names a person: %s", name, text)
		}
	}
}

func TestAWatchStepTellsTheAIToolHowManyThereAre(t *testing.T) {
	cfg, _, _, _ := ownConfig(t, false)
	own := tasks.NewOwnStore(t.TempDir(), nil)
	task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Look","steps":[{"key":"check","watch":["site_down"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	task.ID = "look"
	if _, err := own.Save(task); err != nil {
		t.Fatal(err)
	}
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Own: own, Conns: func() ([]tasks.Conn, error) { return nil, nil },
		Watches: func(context.Context, *tasks.Engine, []tasks.Conn, *rules.Source, []string) ([]tasks.Part, tasks.ReadWatches) {
			return nil, func(context.Context, tasks.By, time.Time) ([]any, []i18n.Msg, error) {
				return []any{map[string]any{"system": "crm", "topic": "site_down", "says": "ann@example.com is down", "count": 1,
					"items": []any{map[string]any{"email": "ann@example.com"}}}}, []i18n.Msg{i18n.F("%s was not read.", i18n.V("desk"))}, nil
			}
		}})
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"own:look"}`))
	run, isErr := resultText(t, got[2])
	for _, want := range []string{`"count":1`, `"topic":"site_down"`, `"says":"[hidden]"`, "desk was not read."} {
		if isErr || !strings.Contains(run, want) {
			t.Errorf("no %s: %s", want, run)
		}
	}
	if strings.Contains(run, "ann@") || strings.Contains(run, `"connection"`) {
		t.Errorf("the finding is not hidden: %s", run)
	}
}

func TestAnOwnTaskWaitsWhenOneOfItsActionsAlwaysDoes(t *testing.T) {
	cfg, st, _, removed := ownConfig(t, true)
	run := `{"task":"own:tidy"}`
	got := stepSession(t, cfg, initialize, call(2, "run_task", run), func() {
		if *removed != 0 {
			t.Error("it ran before the approval")
		}
	}, decide(t, st, true), call(3, "run_task", run))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("held: %s", text)
	}
	if text, isErr := resultText(t, got[3]); isErr || *removed != 1 {
		t.Fatalf("approved: %s", text)
	}
}
