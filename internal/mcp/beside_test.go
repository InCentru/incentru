// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/scripts"
	"github.com/InCentru/incentru/internal/tasks"
)

// besideScript saves a script and the task that replaces it, and returns their ids.
func besideScript(t *testing.T, cfg Config, task string) (script, own string) {
	t.Helper()
	st := scripts.Store{WrittenStore: cfg.Tasks.Written()}
	p, err := (scripts.Reader{}).Clean(scripts.Source{Name: "users.py", Raw: []byte("print('users')"), KeepOriginal: true})
	if err != nil {
		t.Fatal(err)
	}
	x, err := st.Save(p)
	if err != nil {
		t.Fatal(err)
	}
	job, err := contract.ParseOwnTask([]byte(strings.Replace(task, "SCRIPT", x.ID, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if job, err = cfg.Tasks.Own().Save(job); err != nil {
		t.Fatal(err)
	}
	return x.ID, tasks.PrefixOwn + job.ID
}

// savedOf is what the AI tool gets of the saved task.
func savedOf(t *testing.T, r map[string]any) map[string]any {
	t.Helper()
	content := r["result"].(map[string]any)["content"].([]any)
	var out struct{ Saved map[string]any }
	if err := json.Unmarshal([]byte(content[0].(map[string]any)["text"].(string)), &out); err != nil {
		t.Fatal(err)
	}
	return out.Saved
}

func TestAnAIToolReadsHowATaskComparedWithoutItsValues(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	j.users = []any{user(1, "janeMarker", "2020-01-01"), user(2, "omarMarker", "2020-01-02"), user(3, "mariaMarker", "2020-01-03"), user(4, "linMarker", "2020-01-04")}
	script, task := besideScript(t, cfg, `{"name":"Users","script":{"id":"SCRIPT","name":"users.py"},"steps":[{"key":"list","system":"site","action":"list_users"}],"systems":{"site":{"integration":"site","id":"c1"}}}`)
	ctx := context.Background()
	b, err := cfg.Tasks.ReadScriptFile(ctx, task, "secretMarker.csv", []byte("user_id,username,wage\n1,janeM,90001\n2,omarM,90002\n3,maria,90003\n9,otherMarker,90004\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Tasks.CompareFile(ctx, b.ID, "user_id", nil, tasks.BesideGiven{}); err != nil {
		t.Fatal(err)
	}
	wait, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	if b, _, err = cfg.Tasks.WaitBeside(wait, b.ID); err != nil || b.Verdict != tasks.BesideDifferent {
		t.Fatalf("%+v %v", b, err)
	}
	ask := call(2, "tasks", `{"script":"`+script+`"}`)
	r := stepSession(t, cfg, initialize, ask)[2]
	raw := compactJSON(r)
	for _, hidden := range []string{"Marker", "janeM", "omarM", "9000"} {
		if strings.Contains(raw, hidden) {
			t.Errorf("%s got out: %s", hidden, raw)
		}
	}
	saved := savedOf(t, r)
	got := compactJSON(saved)
	for _, want := range []string{`"different":3`, `"only_script":1`, `"only_task":1`, "The script cuts at 5 letters.", `"field":"Username"`, `"script":"[`, `"task":"[`, `"action":"list_users"`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	for _, g := range saved["beside"].(map[string]any)["groups"].([]any) {
		if list, _ := g.(map[string]any)["examples"].([]any); len(list) > besideExamples {
			t.Errorf("%d examples", len(list))
		}
	}

	cfg.Locks.NoReveal = true
	r = stepSession(t, cfg, initialize, ask)[2]
	if raw = compactJSON(savedOf(t, r)); strings.Contains(raw, "examples") || strings.Contains(raw, `"job":`) || !strings.Contains(raw, "The script cuts at") {
		t.Errorf("without stand-ins: %s", raw)
	}
}

func TestASavedTaskHasNoValuesForAnAITool(t *testing.T) {
	const head = `{"version":2,"name":"Users","script":{"id":"SCRIPT","name":"users.py"},"systems":{"site":{"integration":"site","id":"c1"}},`
	t.Run("placeholders", func(t *testing.T) {
		cfg, _, j, _ := jobConfig(t)
		script, _ := besideScript(t, cfg, head+`"inputs":[{"key":"title","label":"Title","type":"text","default":"defaultMarker"}],"steps":[
		 {"key":"list","system":"site","action":"list_users","input":{"since":{"text":"Since 2020 at \\\\srvMarker\\share of {ask.title}"}}},
		 {"key":"gone","system":"site","action":"remove_user","input":{"user_id":{"always":"7"},"role":{"always":"editor"}}},
		 {"key":"each","each":{"step":"list","list":"users","where":[{"field":"username","is":"is","value":["nameMarker"]},{"field":"registered","is":"older_than_days","value":30}]},
		  "system":"site","action":"remove_user","input":{"user_id":{"item":"user_id"}}}]}`)
		var job map[string]any
		r := stepSession(t, cfg, initialize, call(2, "tasks", `{"script":"`+script+`"}`))[2]
		saved := savedOf(t, r)
		job, _ = saved["job"].(map[string]any)
		raw := compactJSON(saved)
		if job == nil || strings.Contains(raw, "Marker") || saved["job_lacks"] == nil {
			t.Fatalf("%s", raw)
		}
		for _, want := range []string{"{ask.title}", `"value":30`, `"field":"username"`} {
			if !strings.Contains(raw, want) {
				t.Errorf("no %s in %s", want, raw)
			}
		}
		// The same session can send it back: every placeholder stands for its value again.
		again := stepSession(t, cfg, initialize, call(2, "tasks", `{"script":"`+script+`"}`), call(3, "run_task", compactJSON(map[string]any{"job": job, "dry_run": true})))
		back := cfg.Tasks.Written().List()
		if len(back) != 1 {
			t.Fatalf("%d jobs: %v", len(back), again[3])
		}
		sent := compactJSON(back[0].Task)
		for _, want := range []string{"srvMarker", "Since 2020", "nameMarker"} {
			if !strings.Contains(sent, want) {
				t.Errorf("no %s in %s", want, sent)
			}
		}
		if len(j.changes()) > 0 {
			t.Errorf("changed: %v", j.changes())
		}
	})
	t.Run("a formula", func(t *testing.T) {
		cfg, _, _, _ := jobConfig(t)
		script, _ := besideScript(t, cfg, head+`"steps":[{"key":"list","system":"site","action":"list_users"},
		 {"key":"gone","system":"site","action":"remove_user","input":{"user_id":{"formula":"size(steps.list.users) > 3 ? 'ana@formulaMarker.example.org' : 'nobody'"}}}]}`)
		saved := savedOf(t, stepSession(t, cfg, initialize, call(2, "tasks", `{"script":"`+script+`"}`))[2])
		if raw := compactJSON(saved); strings.Contains(raw, "Marker") || saved["job"] != nil || saved["job_hidden"] == nil {
			t.Error(raw)
		}
	})
}
