// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

const jobModule = `{"contract":1,"key":"site","name":"Site","kind":"builtin","version":"1","language":10,"actions":{
 "list_users":{"title":"List users","read_only":true,"input_schema":{"type":"object","properties":{"since":{"type":"string"}}},
  "output_schema":{"type":"object","properties":{"users":{"type":"array","items":{"type":"object","properties":{
   "user_id":{"type":"integer"},"username":{"type":"string"},"registered":{"type":"string"},"born":{"type":"string"},"about":{"type":"string"},"api_token":{"type":"string"}}}}}}},
 "remove_user":{"title":"Remove a user","input_schema":{"type":"object","properties":{"user_id":{"type":"string"},"count":{"type":"integer"},"role":{"type":"string","enum":["editor","author"]}}}},
 "write_post":{"title":"Write a post","input_schema":{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]},
  "output_schema":{"type":"object","properties":{"id":{"type":"integer"},"title":{"type":"string"}}}},
 "read_post":{"title":"Read a post","read_only":true,"input_schema":{"type":"object","properties":{}},
  "output_schema":{"type":"object","properties":{"title":{"type":"string"}}}}}}`

// jobSite is a system with users and one post, on the connections site and shop.
type jobSite struct {
	m           *contract.Module
	users       []any
	title       any
	calls       []string
	fail        string
	previewPost bool
	// moves says somebody changes the post right after its preview read it.
	moves bool
	mu    sync.Mutex
}

func (j *jobSite) Manifest() connector.Manifest {
	m := connector.Manifest{Key: "site", Version: "1.0.0"}
	for _, k := range []string{"list_users", "remove_user", "write_post", "read_post"} {
		m.Actions = append(m.Actions, connector.Action{Key: k, ReadOnly: j.m.Actions[k].ReadOnly})
	}
	return m
}

func (j *jobSite) Module() *contract.Module { return j.m }

func (j *jobSite) Invoke(context.Context, connector.Call) (map[string]any, error) { return nil, nil }

func (j *jobSite) run(_ context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	inv := t.GetInvoke()
	var in map[string]any
	_ = json.Unmarshal(inv.GetInputJson(), &in)
	out := map[string]any{}
	if !t.GetDryRun() {
		j.calls = append(j.calls, map[string]string{"c1": "site", "c2": "shop"}[inv.GetConnection().GetId()]+" "+inv.GetAction()+" "+compactJSON(in))
		if j.fail == inv.GetAction() {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "refused: " + compactJSON(in)}}}}, compactJSON(in)
		}
		switch inv.GetAction() {
		case "list_users":
			out["users"] = j.users
		case "write_post":
			j.title = in["title"]
			out["id"], out["title"] = 7, j.title
		case "read_post":
			out["title"] = j.title
		}
	}
	raw, _ := json.Marshal(out)
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
}

// changes are the calls that were not reads.
func (j *jobSite) changes() []string {
	return slices.DeleteFunc(slices.Clone(j.calls), func(c string) bool {
		return strings.Contains(c, " list_users ") || strings.Contains(c, " read_post ")
	})
}

func user(id int, name, registered string) map[string]any {
	return map[string]any{"user_id": id, "username": name, "registered": registered, "born": "1987-04-0" + fmt.Sprint(id%9+1),
		"about": "Writes about " + name, "api_token": "tok-" + name}
}

func jobConfig(t *testing.T) (Config, *approval.Store, *jobSite, *local.Data) {
	t.Helper()
	m, err := contract.Parse([]byte(jobModule))
	if err != nil {
		t.Fatal(err)
	}
	j := &jobSite{m: m, users: []any{user(1, "janedoe", "2020-01-01"), user(2, "xk7qzp92", "2020-01-02"), user(3, "maria.pop", "2099-01-01")}, title: "Hello"}
	data := &local.Data{Connections: []local.Connection{{ID: "c1", Name: "site", Connector: "site"}, {ID: "c2", Name: "shop", Connector: "site"}}}
	set := masking.Default("")
	org := masking.Classed{Class: masking.Organisational, Source: masking.SourceConnector}
	set.Schemas = shopClasses{"user_id": org, "registered": org, "title": org, "about": org, "id": org}
	cfg := Config{Load: func() (local.Data, error) { return *data, nil }, Registry: connector.NewRegistry(j), Run: j.run, Masking: set, Rows: 20,
		Approvals: approvals(t), ApprovalLink: func(id string) string { return "http://127.0.0.1:7/#approvals/" + id },
		TaskLink: func(id string) string { return "http://127.0.0.1:7/#task/" + id }}
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tasks = tasks.New(tasks.Config{Run: j.run, Store: tasks.NewStore(t.TempDir(), env), Own: tasks.NewOwnStore(t.TempDir(), nil), Written: tasks.NewWrittenStore(t.TempDir(), env),
		ReadOnly: func() bool { return false },
		Conns: func() ([]tasks.Conn, error) {
			var out []tasks.Conn
			for _, c := range data.Connections {
				out = append(out, tasks.Conn{Connection: c, C: j})
			}
			return out, nil
		}})
	return cfg, cfg.Approvals, j, data
}

const listUsers = `{"key":"list","system":"site","action":"list_users"}`

func removeWhere(where string) string {
	return `{"job":{"name":"Spam","steps":[` + listUsers + `,{"key":"remove","system":"site","action":"remove_user",
	 "each":{"step":"list","list":"users","where":[` + where + `]},"input":{"user_id":{"item":"user_id"}}}]}}`
}

var writtenID = regexp.MustCompile(`written:[0-9a-f]{16}`)

// sameAnswer is the text of an answer without what differs between two jobs: their ids.
func sameAnswer(t *testing.T, r map[string]any) string {
	t.Helper()
	raw := compactJSON(r["result"])
	return regexp.MustCompile(`approvals/[^"\\ .]+`).ReplaceAllString(writtenID.ReplaceAllString(raw, "written:x"), "approvals/x")
}

func TestAJobWaitsForOneApprovalAndRunsByItsID(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := removeWhere(`{"field":"registered","is":"older_than_days","value":30}`)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), func() {
		if len(j.changes()) != 0 {
			t.Error("it changed something before the approval")
		}
		list, _ := st.List()
		if len(list) != 1 || len(list[0].Steps) != 2 || !strings.Contains(list[0].Input, "written:") {
			t.Errorf("the approval: %+v", list)
		}
	}, decide(t, st, true), call(3, "run_task", job), call(4, "run_task", `{"task":"written:0123456789abcdef"}`))
	text := compactJSON(got[2]["result"])
	if !strings.Contains(text, "Not run yet") || !strings.Contains(text, "once it is approved, call run_task with `task`") || !strings.Contains(text, writtenWaits) {
		t.Fatalf("held: %s", text)
	}
	text, isErr := resultText(t, got[3])
	if isErr || !strings.Contains(text, `"items":2`) || !strings.Contains(text, `"state":"done"`) || !strings.Contains(text, "#task/written:") {
		t.Fatalf("run: %s", text)
	}
	if want := []string{`site remove_user {"user_id":"1"}`, `site remove_user {"user_id":"2"}`}; !slices.Equal(j.changes(), want) {
		t.Fatalf("ran %q", j.changes())
	}
	if len(cfg.Tasks.Written().List()) != 1 {
		t.Error("the same job sent twice is kept twice")
	}
	if text := compactJSON(got[4]); !strings.Contains(text, "there is no task") {
		t.Fatalf("a job that is not there: %s", text)
	}

	// The id runs it again in the chat that wrote it, and in no other.
	id := tasks.PrefixWritten + cfg.Tasks.Written().List()[0].ID
	got = stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"`+id+`"}`))
	if text := compactJSON(got[2]); !strings.Contains(text, "there is no task") {
		t.Fatalf("another chat's job: %s", text)
	}
}

// A job that asks for something can be handed over without an example of it: it is kept, nothing is
// read, and the AI tool learns what the job asks for.
func TestAJobIsKeptWithoutWhatItAsksFor(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	cfg.TaskLink = func(id string) string { return "http://app/#task/" + id }
	job := `"job":{"name":"Welcome","inputs":[{"key":"new_title","required":true}],"steps":[{"system":"site","action":"write_post","input":{"title":{"ask":"new_title"}}}]}`
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"dry_run":true,`+job+`}`), call(3, "run_task", `{`+job+`}`),
		call(4, "run_task", `{"dry_run":true,"inputs":{"new_title":"Hello"},`+job+`}`))
	for _, i := range []float64{2, 3} {
		text, isErr := resultText(t, got[i])
		if isErr || !strings.Contains(text, `"new_title":{"title":"New title","type":"string"}`) || !strings.Contains(text, "http://app/#task/written:") || !strings.Contains(text, "Nothing was read or changed") {
			t.Errorf("call %v without the input: %v %s", i, isErr, text)
		}
	}
	if text, isErr := resultText(t, got[4]); isErr || strings.Contains(text, "not_tried") || !strings.Contains(text, `"keep"`) {
		t.Errorf("with the input: %v %s", isErr, text)
	}
	if kept := cfg.Tasks.Written().List(); len(kept) != 1 || kept[0].Task.Inputs[0].Label != "New title" || len(j.changes()) != 0 {
		t.Errorf("kept %+v, changed %q", kept, j.changes())
	}
}

// A job that picks by a hidden value would tell the AI tool about it by what it does: whether it
// finds nothing, one or all. The answer is the same for all of them, and nothing is read.
func TestAJobCannotTellAHiddenValueByWhatItPicks(t *testing.T) {
	for _, pair := range [][2]string{
		{`{"field":"username","is":"is","value":"janedoe"}`, `{"field":"username","is":"is","value":"nobody"}`},
		{`{"field":"username","is":"starts_with","value":"j"}`, `{"field":"username","is":"starts_with","value":"q"}`},
		{`{"field":"username","is":"contains_not","value":"a"}`, `{"field":"username","is":"empty"}`},
		{`{"field":"username","is":"looks","value":"random"}`, `{"field":"username","is":"looks","value":"number"}`},
		{`{"field":"username","is":"looks","value":"promotional word"}`, `{"field":"username","is":"looks","value":"word"}`},
		{`{"field":"born","is":"older_than_days","value":3660}`, `{"field":"born","is":"newer_than_days","value":1}`},
		{`{"field":"api_token","is":"starts_with","value":"tok"}`, `{"field":"api_token","is":"starts_with","value":"x"}`},
		{`{"field":"registered","is":"is","value":"[name 1]"}`, `{"field":"registered","is":"is_not","value":"[name 1]"}`},
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), func() { j.calls = nil },
			call(3, "run_task", removeWhere(pair[0])), call(4, "run_task", removeWhere(pair[1])),
			call(5, "run_task", strings.Replace(removeWhere(pair[0]), `{"job"`, `{"dry_run":true,"job"`, 1)))
		a, b, c := sameAnswer(t, got[3]), sameAnswer(t, got[4]), sameAnswer(t, got[5])
		if a != b || a != c || !strings.Contains(a, "only the user can run it") {
			t.Errorf("%s: the answers differ:\n%s\n%s\n%s", pair[0], a, b, c)
		}
		if len(j.calls) != 0 {
			t.Errorf("%s: it read %q", pair[0], j.calls)
		}
		if n := len(cfg.Tasks.Written().List()); n != 2 {
			t.Errorf("%d jobs kept for the user", n)
		}
	}
}

// The same holds for a task a person saved.
func TestASavedTaskThatPicksByAHiddenValueIsForTheUser(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	for id, value := range map[string]string{"match": "janedoe", "none": "nobody"} {
		task, err := contract.ParseOwnTask([]byte(`{"name":"Spam","systems":{"site":{"integration":"site","name":"site"}},"steps":[` + listUsers + `,
		 {"key":"remove","system":"site","action":"remove_user","each":{"step":"list","list":"users","where":[{"field":"username","is":"is","value":"` + value + `"}]},"input":{"user_id":{"item":"user_id"}}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		task.ID = id
		if _, err := cfg.Tasks.Own().Save(task); err != nil {
			t.Fatal(err)
		}
	}
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"own:match"}`), call(3, "run_task", `{"task":"own:none","dry_run":true}`), call(4, "tasks", `{"search":"spam"}`))
	if a, b := sameAnswer(t, got[2]), sameAnswer(t, got[3]); a != b || !strings.Contains(a, "only the user can run it") || len(j.calls) != 0 {
		t.Fatalf("answers: %s\n%s\n%q", a, b, j.calls)
	}
	if text, _ := resultText(t, got[4]); strings.Count(text, "the user only") != 2 || strings.Contains(text, "janedoe") {
		t.Fatalf("listed: %s", text)
	}
}

// A field sent as it is can hold a name the chat hides. Such a value meets no condition, whichever
// it is, so what is left out does not tell what it holds.
func TestAHiddenNameInAPlainFieldMeetsNoCondition(t *testing.T) {
	for _, where := range []string{`{"field":"about","is":"contains","value":"jane"}`, `{"field":"about","is":"contains_not","value":"jane"}`, `{"field":"about","is":"not_empty"}`} {
		cfg, _, _, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", removeWhere(where)))
		if text, _ := resultText(t, got[2]); !strings.Contains(text, "nothing to do") {
			t.Errorf("%s: %s", where, text)
		}
	}
}

func TestAHiddenValueAJobMovesComesBackHidden(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := `{"job":{"steps":[` + listUsers + `,{"key":"post","system":"site","action":"write_post","input":{"title":{"from":{"step":"list","value":"users.username"}}}},
	 {"key":"back","system":"site","action":"read_post"}],"results":{"post":[],"back":["title"]}}}`
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), decide(t, st, true), call(3, "run_task", job), call(4, "read_site__read_post", `{"input":{}}`))
	if j.title != "janedoe" {
		t.Fatalf("the post is called %v", j.title)
	}
	for id, want := range map[float64]int{3: 2, 4: 1} {
		text := compactJSON(got[id]["result"])
		if strings.Contains(text, "janedoe") || strings.Count(text, "[name 1]") != want {
			t.Errorf("answer %v: %s", id, text)
		}
	}
}

func TestAJobsErrorsHoldNoHiddenValue(t *testing.T) {
	for _, input := range []string{`"count":{"item":"username"}`, `"role":{"item":"username"}`, `"role":{"from":{"step":"list","value":"users.username"}},"user_id":{"item":"user_id"}`,
		`"user_id":{"item":"username"}`} {
		cfg, st, j, _ := jobConfig(t)
		j.fail = "remove_user"
		job := strings.Replace(removeWhere(""), `"user_id":{"item":"user_id"}`, input, 1)
		items := []any{initialize, call(2, "run_task", job)}
		if strings.HasPrefix(input, `"user_id"`) {
			items = append(items, decide(t, st, true), call(3, "run_task", job))
		}
		got := stepSession(t, cfg, items...)
		for id, r := range got {
			if text := compactJSON(r); strings.Contains(text, "janedoe") || strings.Contains(text, "xk7") {
				t.Errorf("%s: answer %v holds a name: %s", input, id, text)
			}
		}
		if last := got[3]; last != nil && !strings.Contains(compactJSON(last), userSees) {
			t.Errorf("the failure: %v", last)
		}
	}
}

func TestAJobCarriesAValueOnlyWhereAFlowAllows(t *testing.T) {
	job := `{"job":{"steps":[` + listUsers + `,{"key":"post","system":"shop","action":"write_post","input":{"title":{"from":{"step":"list","value":"users.FIELD"}}}}]}}`
	each := `{"job":{"steps":[` + listUsers + `,{"key":"post","system":"shop","action":"write_post","each":{"step":"list","list":"users"},"input":{"title":{"item":"FIELD"}}}]}}`
	for _, job := range []string{job, each} {
		cfg, st, j, data := jobConfig(t)
		hidden, inPlain := strings.Replace(job, "FIELD", "username", 1), strings.Replace(job, "FIELD", "about", 1)
		got := stepSession(t, cfg, initialize, call(2, "run_task", hidden))
		if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "--allow-flow shop:name") || len(j.calls) != 0 {
			t.Fatalf("without a flow: %s %q", text, j.calls)
		}
		// A field sent as it is, with a hidden name in it, is stopped once it is read.
		got = stepSession(t, cfg, initialize, call(2, "run_task", inPlain))
		if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "may not be used in shop") || strings.Contains(text, "jane") || len(j.changes()) != 0 {
			t.Fatalf("a name in a plain field: %s", text)
		}
		data.Connections[0].Flows = []local.Flow{{To: "c2"}}
		got = stepSession(t, cfg, initialize, call(2, "run_task", hidden), decide(t, st, true), call(3, "run_task", hidden))
		if text, isErr := resultText(t, got[3]); isErr || strings.Contains(text, "janedoe") || !strings.Contains(j.changes()[0], "janedoe") {
			t.Fatalf("with a flow: %s %q", text, j.changes())
		}
	}
	// A placeholder in always is held to the same rule.
	cfg, _, j, _ := jobConfig(t)
	got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`),
		call(3, "run_task", `{"job":{"steps":[{"system":"shop","action":"write_post","input":{"title":{"always":"For [name 1]"}}}]}}`))
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "--allow-flow") || len(j.changes()) != 0 {
		t.Fatalf("a placeholder: %s", text)
	}
}

func TestAJobNeverUsesACredential(t *testing.T) {
	for _, step := range []string{`"input":{"title":{"from":{"step":"list","value":"users.api_token"}}}`, `"each":{"step":"list","list":"users"},"input":{"title":{"item":"api_token"}}`} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", `{"job":{"steps":[`+listUsers+`,{"key":"post","system":"site","action":"write_post",`+step+`}]}}`))
		if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "never given to an AI tool") || len(j.calls) != 0 {
			t.Errorf("%s: %s", step, text)
		}
	}
}

func TestAJobStaysInsideTheLocks(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	cfg.Locks = locks.Locks{ReadOnly: true}
	got := stepSession(t, cfg, initialize, call(2, "run_task", removeWhere("")), call(3, "tasks", `{"write":["site/list_users"]}`))
	if got[2]["error"] == nil || len(j.calls) != 0 {
		t.Fatalf("run_task under read_only: %v", got[2])
	}
	if text, _ := resultText(t, got[3]); strings.Contains(text, "format") {
		t.Fatalf("the format is explained where no job can run: %s", text)
	}

	cfg, _, j, _ = jobConfig(t)
	cfg.AIChanges = func() (*agentv2.AiChanges, error) { return &agentv2.AiChanges{RequireApproval: true}, nil }
	cfg.NodeID = "n1"
	got = stepSession(t, cfg, initialize, call(2, "run_task", removeWhere("")))
	if text := compactJSON(got[2]); strings.Contains(text, "approvals/") || len(j.changes()) != 0 {
		t.Fatalf("in an organisation that approves changes: %s", text)
	}
	cfg, _, j, _ = jobConfig(t)
	got = stepSession(t, cfg, initialize, call(2, "run_task", strings.Replace(removeWhere(""), `{"job"`, `{"at":"2099-01-01T00:00:00Z","job"`, 1)))
	if text := compactJSON(got[2]); !strings.Contains(text, "runs at once") || len(j.calls) != 0 {
		t.Fatalf("at another time: %s", text)
	}
}

func TestAJobWithAnUnknownPlaceholderStopsBeforeItIsSaved(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := `{"job":{"steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"always":"[name 99]"}}}]}}`
	got := session(t, cfg, initialize, call(2, "run_task", job))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "[name 99]") {
		t.Fatalf("unknown placeholder: %s", text)
	}
	if list, err := st.List(); err != nil || len(list) != 0 || len(j.calls) != 0 || len(cfg.Tasks.Written().List()) != 0 {
		t.Fatalf("job saved, held or run: %v %v %v", list, j.calls, err)
	}
}

// Under the owner's no_reveal lock no value behind a placeholder is kept, so no job holds one.
func TestAJobKeepsNoValueUnderNoReveal(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	cfg.Locks = locks.Locks{NoReveal: true}
	post := func(input, more string) string {
		return `{"job":{"steps":[{"key":"post","system":"site","action":"write_post","input":{"title":` + input + `}}]` + more
	}
	ask := post(`{"ask":"who"}`, `,"inputs":[{"key":"who","label":"Who","type":"text"}]},"inputs":{"who":"[name 1]"}}`)
	got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`),
		call(3, "run_task", post(`{"always":"[name 1]"}`, `}}`)), func() {
			if kept := cfg.Tasks.Written().List(); len(kept) != 0 {
				t.Errorf("kept: %+v", kept)
			}
		}, call(4, "run_task", ask), decide(t, st, true), call(5, "run_task", ask))
	if text, _ := resultText(t, got[3]); !strings.Contains(text, "keeps no value behind a placeholder") {
		t.Fatalf("a job with a placeholder: %s", text)
	}
	if text, isErr := resultText(t, got[5]); isErr || j.title != "janedoe" || strings.Contains(text, "janedoe") {
		t.Fatalf("a job that asks for it: %v %s", j.title, text)
	}
	for _, w := range cfg.Tasks.Written().List() {
		if strings.Contains(compactJSON(w), "janedoe") {
			t.Errorf("the job holds the value: %+v", w)
		}
	}
}

func TestAJobGivesOnlyTheResultsItAskedFor(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	two := `{"job":{"steps":[` + listUsers + `,{"key":"read","system":"site","action":"read_post"}]RESULTS}}`
	got := stepSession(t, cfg, initialize, call(2, "run_task", strings.Replace(two, "RESULTS", "", 1)),
		call(3, "run_task", strings.Replace(two, "RESULTS", `,"results":{"list":["user_id","username"]}`, 1)),
		call(4, "run_task", strings.Replace(two, "RESULTS", `,"results":{"list":["nothing"]}`, 1)),
		call(5, "run_task", `{"job":{"steps":[{"key":"a","system":"site","action":"no_such"},{"key":"b","system":"site","action":"remove_user","input":{"wrong":{"always":1}}}]}}`))
	if text, _ := resultText(t, got[2]); !strings.Contains(text, "Hello") || strings.Contains(text, "registered") {
		t.Errorf("the last step: %s", text)
	}
	if text, _ := resultText(t, got[3]); strings.Contains(text, "Hello") || strings.Contains(text, "registered") || !strings.Contains(text, "[name 1]") {
		t.Errorf("two fields of the first: %s", text)
	}
	if text, isErr := resultText(t, got[4]); isErr || !strings.Contains(text, "registered") || !strings.Contains(text, "No item has the field nothing") {
		t.Errorf("a field that is not there: %s", text)
	}
	if text := compactJSON(got[5]); !strings.Contains(text, "Step 1: site has no no_such.") || !strings.Contains(text, "Step 2:") {
		t.Errorf("every problem at once: %s", text)
	}
}

func TestTheFormatIsExplainedWhenAskedFor(t *testing.T) {
	cfg, _, site, _ := jobConfig(t)
	site.users = append(site.users, user(4, "seo-rank-fast", "2026-03-01"))
	cfg.Masking.Exceptions = []masking.Exception{{Field: "username", Rule: masking.Hints}}
	got := stepSession(t, cfg, initialize, call(2, "tasks", `{"write":["site/list_users","site/nothing"]}`),
		call(3, "run_task", strings.Replace(removeWhere(`{"field":"username","is":"looks","value":["random","promotional word"]}`), `{"job"`, `{"dry_run":true,"job"`, 1)))
	text, _ := resultText(t, got[2])
	var res struct {
		Format  string
		Actions map[string]struct {
			Gives_lists   map[string][]string
			Hidden, Hints []string
		}
	}
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatal(err)
	}
	a := res.Actions["site/list_users"]
	if !slices.Contains(a.Gives_lists["users"], "user_id") || !slices.Contains(a.Hidden, "users.born") || slices.Contains(a.Hidden, "users.user_id") ||
		!slices.Equal(a.Hints, []string{"users.username"}) || !strings.Contains(text, "not_found") {
		t.Fatalf("explained: %s", text)
	}
	if n := utf8.RuneCountInString(writeFormat); n > 6300 {
		t.Errorf("the format takes %d characters", n)
	}
	for _, w := range slices.Concat(contract.OwnConditions, contract.OwnLooks, contract.OwnMailDomains) {
		if !strings.Contains(writeFormat, w) {
			t.Errorf("the format does not name %q", w)
		}
	}
	_, rest, _ := strings.Cut(writeFormat, "A step can work on a list, with no action: ")
	step, _, _ := strings.Cut(rest, ". do: ")
	if _, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Sales","systems":{"dir":{"integration":"ldap"}},"steps":[{"key":"find","system":"dir","action":"search"},` + step + `]}`)); err != nil {
		t.Errorf("the list step of the format: %v", err)
	}
	// With the facts the hints rule gives, what a value looks like may be picked by.
	if text, _ := resultText(t, got[3]); !strings.Contains(text, `"items":2`) {
		t.Errorf("picked by what it looks like: %s", text)
	}
}

func TestAResultCanBeAFieldOfTheAnswerOrOfItsLists(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	conns, err := cfg.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := &server{cfg: cfg, table: masking.NewTable()}
	const raw = `{"total":"9.50","title":"Week","top":[{"id":1,"title":"Mug"}],"users":[{"user_id":4,"username":"janedoe"}],"says":["ok"]}`
	for _, c := range []struct {
		fields []string
		want   string
	}{
		{[]string{"total"}, `{"total":"9.50"}`},
		{[]string{"total", "top"}, `{"top":[{"id":1,"title":"Mug"}],"total":"9.50"}`},
		{[]string{"title", "users.username"}, `{"title":"Week","users":[{"username":"[name 1]"}]}`},
		{[]string{"user_id"}, `{"users":[{"user_id":4}]}`},
	} {
		if got, _, err := s.maskResult(&conns.Connections[0], []byte(raw), c.fields); err != nil || got != c.want {
			t.Errorf("%q: %s, %v", c.fields, got, err)
		}
	}
	if _, _, err := s.maskResult(&conns.Connections[0], []byte(raw), []string{"total", "colour"}); err == nil {
		t.Error("a field that is not there is not told")
	}
}

// Every session reads the tools, so what they say of jobs is kept short.
func TestJobsAddLittleToASessionThatDoesNotUseThem(t *testing.T) {
	props := compactJSON(map[string]any{"job": jobArg, "write": writeArg})
	if n := utf8.RuneCountInString(props + aboutWriting + aboutJobs); n > 500 {
		t.Errorf("jobs add %d characters to every session", n)
	}
}

// A list read after a change is picked from while the job runs, by the same rule.
func TestAJobPicksByWhatTheAIToolSeesAlsoWhileItRuns(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := `{"job":{"steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"always":"Cleaning"}}},` + listUsers + `,
	 {"key":"remove","system":"site","action":"remove_user","each":{"step":"list","list":"users","where":[WHERE]},"input":{"user_id":{"item":"user_id"}}}]}}`
	plain := strings.Replace(job, "WHERE", `{"field":"registered","is":"starts_with","value":"2020"}`, 1)
	named := strings.Replace(job, "WHERE", `{"field":"about","is":"contains_not","value":"jane"}`, 1)
	got := stepSession(t, cfg, initialize, call(2, "run_task", plain), decide(t, st, true), call(3, "run_task", plain),
		call(4, "run_task", named), decide(t, st, true), call(5, "run_task", named))
	if text, isErr := resultText(t, got[3]); isErr || !strings.Contains(text, `"items":2`) {
		t.Fatalf("by a plain field: %s", text)
	}
	if text, isErr := resultText(t, got[5]); isErr || !strings.Contains(text, "nothing to do") || len(j.changes()) != 4 {
		t.Fatalf("by a hidden name in a plain field: %s %q", text, j.changes())
	}
}

// A job done several times that no task does is named by its steps, where it could be written.
func TestUsualJobsWithoutATaskAreNamedByTheirSteps(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	cfg.UsualJobs = func() []repeats.Job {
		return []repeats.Job{{Key: "steps:a", Calls: 4, Steps: []repeats.Step{{Connection: "site", Action: "list_users"}, {Connection: "shop", Action: "write_post"}}},
			{Key: "steps:b", Calls: 4, Steps: []repeats.Step{{Connection: "gone", Action: "list_users"}, {Connection: "shop", Action: "write_post"}}}}
	}
	list := func() string {
		text, _ := resultText(t, stepSession(t, cfg, initialize, call(2, "connections", `{}`))[2])
		return text
	}
	if text := list(); !strings.Contains(text, `"usual_jobs":[{"steps":["site/list_users","shop/write_post"]}]`) {
		t.Errorf("connections: %s", text)
	}
	cfg.Locks = locks.Locks{ReadOnly: true}
	if text := list(); strings.Contains(text, "usual_jobs") {
		t.Errorf("under read_only: %s", text)
	}
}

func (j *jobSite) PreviewPlan(action string, in map[string]any) *connector.PreviewPlan {
	if !j.previewPost || action != "write_post" {
		return nil
	}
	return &connector.PreviewPlan{Read: "read_post", ReadInput: map[string]any{}, Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
		row := connector.PreviewRow{Field: "Title", After: fmt.Sprint(in["title"])}
		if before != nil {
			row.Before, row.HasBefore = fmt.Sprint(before["title"]), true
			if j.moves {
				j.title = "Changed"
			}
		}
		return "", []connector.PreviewRow{row}, nil
	}}
}

func TestAJobWithNoApprovedChangesReturnsItsRead(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	j.previewPost, j.moves = true, true
	job := `{"job":{"steps":[{"key":"read","system":"site","action":"read_post"},{"key":"write","system":"site","action":"write_post","input":{"title":{"from":{"step":"read","value":"title"}}}}],"results":{"read":["title"]}}}`
	got := stepSession(t, cfg, initialize, call(2, "run_task", job))
	text, failed := resultText(t, got[2])
	if !failed || !strings.Contains(text, "Hello") || !strings.Contains(text, "Run the job again") || len(j.changes()) != 0 {
		t.Errorf("%s, calls %v", text, j.calls)
	}
}

// A later step needs what the write gives, so the write is sent, and approved, although the
// system already is so.
func TestAJobAsksForAWriteThatALaterStepReads(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	j.previewPost = true
	job := `{"job":{"steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"always":"Hello"}}},
	 {"key":"list","system":"site","action":"list_users","input":{"since":{"from":{"step":"post","value":"title"}}}}]}}`
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), func() {
		list, _ := st.List()
		if len(list) != 1 || len(list[0].Steps) != 1 || !strings.Contains(list[0].Preview.Summary, "1 change in 1 system") || len(j.changes()) != 0 {
			t.Errorf("approval %+v, calls %q", list, j.calls)
		}
	}, decide(t, st, true), call(3, "run_task", job))
	if text, failed := resultText(t, got[3]); failed || strings.Contains(text, "Run the job again") {
		t.Errorf("run: %s", text)
	}
	if want := []string{`site write_post {"title":"Hello"}`}; !slices.Equal(j.changes(), want) || !slices.Contains(j.calls, `site list_users {"since":"Hello"}`) {
		t.Errorf("calls %q", j.calls)
	}
	runs, err := cfg.Tasks.Runs()
	if err != nil || len(runs) != 1 {
		t.Fatalf("%v %v", runs, err)
	}
	if it := runs[0].Plan.Systems[0].Steps[0].Items[0]; !it.Unchanged || it.CanUndo() {
		t.Errorf("a write that changed nothing can be undone: %+v", it)
	}
}

func TestJobApprovalDescribesTheChangeWithoutTheSuggestedName(t *testing.T) {
	cfg, st, _, _ := jobConfig(t)
	job := `{"job":{"name":"Only read","steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"always":"Welcome"}}}]}}`
	stepSession(t, cfg, initialize, call(2, "run_task", job))
	list, err := st.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	c := list[0]
	if c.Preview.Summary != "A job from your AI tool: 1 change in 1 system" || c.Task != tasks.WrittenTitle || c.Title != tasks.WrittenTitle {
		t.Errorf("approval %q, task %q, title %q", c.Preview.Summary, c.Task, c.Title)
	}
	if ro := c.Preview.SummaryMsg.In("ro", nil); ro != "O sarcină de la instrumentul tău AI: 1 modificare în 1 sistem" {
		t.Errorf("in Romanian %q", ro)
	}

	p, err := cfg.Tasks.Plan(t.Context(), c.Action, tasks.Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Title, "Only read") {
		t.Errorf("run title %q", p.Title)
	}
}

func TestAnActionNamesWhatAJobCanAskForByName(t *testing.T) {
	a := &contract.Action{InputSchema: map[string]any{"properties": map[string]any{
		"text": map[string]any{"type": "string"}, "who": map[string]any{"type": "string", "x-kind": "person"},
		"channel": map[string]any{"type": "string", "x-kind": "other"},
		"issue":   map[string]any{"type": "string", "x-kind": "ticket", "x-within": "channel"}}}}
	if got := byName(a); !slices.Equal(got, []string{"channel", "who"}) {
		t.Errorf("by name: %v", got)
	}
	if got := byName(nil); got != nil {
		t.Errorf("an unknown action: %v", got)
	}
}

// An id the system gives as a number goes back to the same system, though the AI tool sees neither.
func TestAJobPassesAHiddenNumberOn(t *testing.T) {
	for _, step := range []string{
		`"input":{"user_id":{"from":{"step":"list","value":"users.user_id","take":"first"}}}`,
		`"each":{"step":"list","list":"users"},"input":{"user_id":{"item":"user_id"}}`,
	} {
		for _, version := range []string{"", `"version":2,`} {
			cfg, _, _, _ := jobConfig(t)
			delete(cfg.Masking.Schemas.(shopClasses), "user_id")
			got := stepSession(t, cfg, initialize, call(2, "run_task", `{"dry_run":true,"job":{`+version+`"steps":[`+listUsers+`,
			 {"key":"gone","system":"site","action":"remove_user",`+step+`}]}}`))
			if text, isErr := resultText(t, got[2]); isErr || !strings.Contains(text, "would run") {
				t.Errorf("%s %s: %s", version, step, text)
			}
		}
	}
}

func TestAJobSentAsBrokenTextSaysWhereItBreaks(t *testing.T) {
	for text, want := range map[string]string{
		`{"steps":[{"key":"set","input":{"dn":{"always":"x"},"system":"site"}],"version":2}`: `"system\":\"site\"}": invalid character ']'`,
		`{"steps":[{"key":"set"}]`: "a } or ] is missing at its end",
	} {
		var job map[string]any
		if got := brokenJob(text, json.NewDecoder(strings.NewReader(text)).Decode(&job)); !strings.Contains(got, want) {
			t.Errorf("%s:\n%s\nwant %s", text, got, want)
		}
	}
}
