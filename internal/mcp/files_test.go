// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
)

// fileRig is jobConfig with a place for files.
func fileRig(t *testing.T) (Config, *jobSite, *local.Data, *files.Store) {
	t.Helper()
	cfg, _, j, data := jobConfig(t)
	key, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Files = files.New(t.TempDir(), key)
	return cfg, j, data, cfg.Files
}

func give(t *testing.T, st *files.Store, name, content string, shown ...string) files.File {
	t.Helper()
	f, err := st.Add(t.Context(), name, strings.NewReader(content), files.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range shown {
		if err := st.Show(f.Name, column, true); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// askFiles calls the files tool with each of args in one session and returns the texts.
func askFiles(t *testing.T, cfg Config, args ...string) []string {
	t.Helper()
	items := []any{initialize}
	for i, a := range args {
		items = append(items, call(i+2, "files", a))
	}
	got := stepSession(t, cfg, items...)
	out := make([]string, len(args))
	for i := range args {
		r := got[float64(i+2)]
		if r["error"] != nil {
			out[i] = compactJSON(r["error"])
			continue
		}
		out[i], _ = resultText(t, r)
	}
	return out
}

// What an AI tool is told about a condition on a column it can't read is the same whatever the column
// holds, so it can't find a value by guessing.
func TestAConditionOnAHiddenColumnTellsNothing(t *testing.T) {
	for _, where := range []string{
		`{"field":"Email","is":"is","value":"ann@example.org"}`, `{"field":"Email","is":"contains","value":"ann"}`,
		`{"field":"Email","is":"starts_with","value":"a"}`, `{"field":"Email","is":"is_not","value":"ann@example.org"}`,
		`{"field":"Email","is":"is","value":["ann@example.org","bob@example.org"]}`, `{"field":"Email","is":"is","value":"[email 99]"}`,
	} {
		var said []string
		for _, content := range []string{"Email,Plan\nann@example.org,full\n", "Email,Plan\nzed@example.org,full\n"} {
			cfg, _, _, st := fileRig(t)
			give(t, st, "list.csv", content)
			got := askFiles(t, cfg, `{"file":"list.csv","where":[`+where+`]}`, `{"file":"list.csv","where":[`+where+`],"count_by":"Plan"}`,
				`{"file":"list.csv","where":[`+where+`],"save_as":"found"}`)
			said = append(said, strings.Join(got, "\n"))
			if all, _ := st.List(); len(all) != 1 {
				t.Errorf("%s saved a file", where)
			}
		}
		if said[0] != said[1] || !strings.Contains(said[0], "incentru files column") {
			t.Errorf("%s:\n%s\n%s", where, said[0], said[1])
		}
	}
}

func TestAHiddenColumnCanBeAskedAboutByItsPlaceholders(t *testing.T) {
	cfg, _, _, st := fileRig(t)
	give(t, st, "list.csv", "Email,Plan\nann@example.org,full\n,full\nbob@example.org,basic\nANN@example.org,basic\n")
	got := askFiles(t, cfg, `{"file":"list.csv"}`, `{"file":"list.csv","where":[{"field":"Email","is":"empty"}]}`,
		`{"file":"list.csv","where":[{"field":"Email","is":"not_empty"}]}`, `{"file":"list.csv","where":[{"field":"Email","is":"is","value":"[email 1]"}]}`)
	for i, want := range []string{`"rows":4`, `"count":1`, `"count":3`, `"count":2`} {
		if !strings.Contains(got[i], want) {
			t.Errorf("answer %d has no %s: %s", i, want, got[i])
		}
		if strings.Contains(strings.ToLower(got[i]), "@example.org") {
			t.Errorf("answer %d has an address: %s", i, got[i])
		}
	}
}

// A name that a hidden column holds stays hidden in a column the AI tool reads, and is not found there
// by asking for it.
func TestAHiddenValueInAReadableColumnStaysHidden(t *testing.T) {
	cfg, _, _, st := fileRig(t)
	give(t, st, "list.csv", "Email,Room\nann@example.org,ann@example.org\nbob@example.org,Blue\n", "Room")
	got := askFiles(t, cfg, `{"file":"list.csv","rows":5}`, `{"file":"list.csv","where":[{"field":"Room","is":"contains","value":"ann"}]}`,
		`{"file":"list.csv","where":[{"field":"Room","is":"is","value":"Blue"}]}`, `{"file":"list.csv","count_by":"Room"}`,
		`{"file":"list.csv","fields":["Room"]}`)
	for i, text := range got {
		if strings.Contains(text, "ann@") {
			t.Errorf("answer %d shows it: %s", i, text)
		}
	}
	if !strings.Contains(got[1], `"count":0`) || !strings.Contains(got[2], `"count":1`) || !strings.Contains(got[3], "Blue") {
		t.Errorf("%s\n%s\n%s", got[1], got[2], got[3])
	}
}

func TestAListWithoutColumnNamesShowsNoValueAsAName(t *testing.T) {
	cfg, _, _, st := fileRig(t)
	give(t, st, "list.csv", "ann@example.org,Ann Lee\nbob@example.org,Bob Ray\n")
	for _, text := range askFiles(t, cfg, `{}`, `{"file":"list.csv"}`) {
		if strings.Contains(text, "ann@") || strings.Contains(text, "Ann Lee") {
			t.Errorf("%s", text)
		}
	}
}

// A lock and a password in a cell count before what the person shows.
func TestShowingAColumnKeepsPasswordsAndLocksInForce(t *testing.T) {
	cfg, _, _, st := fileRig(t)
	give(t, st, "list.csv", "Email,Password\nann@example.org,hunter2horse\n", "Email", "Password")
	text := askFiles(t, cfg, `{"file":"list.csv"}`)[0]
	if !strings.Contains(text, "ann@example.org") || strings.Contains(text, "hunter2horse") {
		t.Errorf("shown: %s", text)
	}
	cfg, _, _, st = fileRig(t)
	schemas := cfg.Masking.Schemas
	cfg.Masking = masking.Default("strict")
	cfg.Masking.Schemas = schemas
	give(t, st, "list.csv", "Email\nann@example.org\n", "Email")
	if text := askFiles(t, cfg, `{"file":"list.csv"}`)[0]; strings.Contains(text, "ann@") {
		t.Errorf("shown against a lock: %s", text)
	}
}

const matchUsers = `"match":{"column":"%s","connection":"site","action":"list_users","field":"%s"}`

func TestComparingWithASystem(t *testing.T) {
	cfg, j, _, st := fileRig(t)
	var entries []activity.Entry
	cfg.Activity = func(e activity.Entry) { entries = append(entries, e) }
	give(t, st, "list.csv", "Login,Plan\nJaneDoe,full\nnobody,full\n,full\nmaria.pop ,basic\n", "Plan")
	got := askFiles(t, cfg, `{"file":"list.csv",`+fmt.Sprintf(matchUsers, "Login", "username")+`}`,
		`{"file":"list.csv","where":[{"field":"in site","is":"is","value":"yes"}],"count_by":"Plan"}`,
		`{"file":"list.csv","where":[{"field":"in site","is":"is","value":"no"}],"fields":["Plan","in site"],"save_as":"missing"}`)
	var m map[string]any
	if err := json.Unmarshal([]byte(got[0]), &m); err != nil {
		t.Fatal(got[0])
	}
	if m["in"] != 2.0 || m["not_in"] != 1.0 || m["empty"] != 1.0 || m["column"] != "in site" {
		t.Fatalf("compared: %s", got[0])
	}
	if !strings.Contains(got[1], `"count":2`) || !strings.Contains(got[2], `"rows":1`) {
		t.Fatalf("%s\n%s", got[1], got[2])
	}
	if len(j.calls) != 1 || j.calls[0] != "site list_users {}" {
		t.Errorf("the system got %q", j.calls)
	}
	if !slices.ContainsFunc(entries, func(e activity.Entry) bool { return e.Action == filesMatch && e.File == "list.csv" && e.OK }) ||
		!slices.ContainsFunc(entries, func(e activity.Entry) bool { return e.Connection == "site" && e.Action == "list_users" }) {
		t.Errorf("the activity log: %+v", entries)
	}
	text := askFiles(t, cfg, `{"file":"missing"}`)[0]
	if !strings.Contains(text, `"in site":"no"`) {
		t.Errorf("the saved file: %s", text)
	}
}

// A comparison of a column the AI tool reads with values it doesn't see would tell it those values.
func TestComparingReadableWithHiddenIsRefused(t *testing.T) {
	for _, logins := range []string{"janedoe\nnobody\n", "someone\nnobody\n"} {
		cfg, _, _, st := fileRig(t)
		give(t, st, "list.csv", "Login\n"+logins, "Login")
		got := askFiles(t, cfg, `{"file":"list.csv",`+fmt.Sprintf(matchUsers, "Login", "username")+`}`, `{"file":"list.csv","count_by":"in site"}`)
		if !strings.HasPrefix(got[0], "Not compared") || strings.Contains(got[1], "yes") {
			t.Errorf("%s\n%s", got[0], got[1])
		}
	}
}

func TestAListThatCantBeReadGivesNoAnswer(t *testing.T) {
	cfg, j, _, st := fileRig(t)
	j.fail = "list_users"
	give(t, st, "list.csv", "Login\njanedoe\nnobody\n")
	got := askFiles(t, cfg, `{"file":"list.csv",`+fmt.Sprintf(matchUsers, "Login", "username")+`}`)
	if !strings.HasPrefix(got[0], "Not compared") || strings.Contains(got[0], "not_in") {
		t.Errorf("%s", got[0])
	}
}

func TestOnlyActionsThatReadAreCompared(t *testing.T) {
	cfg, j, _, st := fileRig(t)
	give(t, st, "list.csv", "Login\njanedoe\n")
	got := askFiles(t, cfg, `{"file":"list.csv","match":{"column":"Login","connection":"site","action":"remove_user","field":"user_id"}}`)
	if len(j.calls) != 0 || !strings.Contains(got[0], "only reads") {
		t.Errorf("%s: %q", got[0], j.calls)
	}
}

// A path opens a file in the folder of a connection. Every other path gets one answer, which doesn't
// say whether there is a file.
func TestAPathOpensOnlyTheFolderOfAConnection(t *testing.T) {
	cfg, _, data, _ := fileRig(t)
	folder, outside := t.TempDir(), t.TempDir()
	for path, content := range map[string]string{filepath.Join(folder, "staff.csv"): "Email,Plan\nann@example.org,full\n",
		filepath.Join(outside, "private.csv"): "Email\nzed@example.org\n"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "private.csv"), filepath.Join(folder, "link.csv")); err != nil {
		t.Fatal(err)
	}
	sheets := connector.Spreadsheet{}
	site, _ := cfg.Registry.Get("site")
	cfg.Registry = connector.NewRegistry(site, sheets)
	data.Connections = append(data.Connections, local.Connection{ID: "c3", Name: "lists", Connector: sheets.Manifest().Key, Config: map[string]any{"path": folder}})
	arg := func(path string) string { return `{"path":` + compactJSON(path) + `}` }
	got := askFiles(t, cfg, arg(filepath.Join(folder, "staff.csv")), arg("staff.csv"), arg(filepath.Join(outside, "private.csv")),
		arg(filepath.Join(folder, "link.csv")), arg(filepath.Join(folder, "missing.csv")), arg(folder+"/../"+filepath.Base(outside)+"/private.csv"))
	for _, text := range got[:2] {
		if !strings.Contains(text, `"rows":1`) || strings.Contains(text, "ann@") {
			t.Errorf("in the folder: %s", text)
		}
	}
	for i, text := range got[2:] {
		if text != noFile {
			t.Errorf("path %d: %s", i, text)
		}
	}
	if all, _ := cfg.Files.List(); len(all) != 1 {
		t.Errorf("%d files kept for one opened twice", len(all))
	}
}

// writePost is the name of the tool that writes a post.
func writePost(t *testing.T, cfg Config) string {
	t.Helper()
	got := stepSession(t, cfg, initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var names []string
	for _, x := range got[2]["result"].(map[string]any)["tools"].([]any) {
		name := x.(map[string]any)["name"].(string)
		if strings.HasSuffix(name, "site__write_post") {
			return name
		}
		names = append(names, name)
	}
	t.Fatalf("no tool writes a post: %q", names)
	return ""
}

// A value of a file goes to a system only where the person allowed it.
func TestAValueOfAFileNeedsAFlow(t *testing.T) {
	cfg, j, _, st := fileRig(t)
	cfg.Approvals = nil
	give(t, st, "list.csv", "Email\nann@example.org\n")
	post := func() string {
		got := stepSession(t, cfg, initialize, call(2, "files", `{"file":"list.csv"}`), call(3, writePost(t, cfg), `{"connection":"site","input":{"title":"[email 1]"}}`))
		return compactJSON(got[3])
	}
	if text := post(); !strings.Contains(text, "incentru files allow") || j.title != "Hello" {
		t.Fatalf("without a flow: %s, title %v", text, j.title)
	}
	if err := st.Allow("list.csv", "c1", []string{"email"}, true); err != nil {
		t.Fatal(err)
	}
	if text := post(); j.title != "ann@example.org" {
		t.Fatalf("with a flow: %s, title %v", text, j.title)
	}
}

// A file called like a connection doesn't stand in for it.
func TestAFileCalledLikeAConnectionStaysAFile(t *testing.T) {
	cfg, j, _, st := fileRig(t)
	of := give(t, st, "list.csv", "Login\njanedoe\n")
	if _, err := st.Create(files.Made{Name: "site", Columns: of.Sheets[0].Columns, Of: of},
		func(add func([]string) error) error { return add([]string{"janedoe"}) }); err != nil {
		t.Fatal(err)
	}
	got := askFiles(t, cfg, `{"file":"site",`+fmt.Sprintf(matchUsers, "Login", "username")+`}`)
	if !strings.Contains(got[0], `"in":1`) || len(j.calls) != 1 {
		t.Errorf("%s: %q", got[0], j.calls)
	}
}

func TestWhatTheFilesToolAddsIsShort(t *testing.T) {
	x := filesTool()
	raw := compactJSON(map[string]any{"name": x.name, "description": x.description, "inputSchema": x.schema})
	if n := len(raw) + len(aboutFiles); n > 1500 {
		t.Errorf("the tool and its line in the instructions have %d characters", n)
	}
}

// Where rules say who may do what, a person's AI tool gets only the files that person gave.
func TestEachPersonGetsTheirOwnFiles(t *testing.T) {
	cfg, _, _, st := fileRig(t)
	cfg.Rules = rules.Fixed(&contract.RulesDocument{People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Nodes: []string{"laptop"}}},
		Rules: []contract.Rule{priya("c1", contract.LevelLook)}}, "laptop")
	for by, name := range map[string]string{"priya": "mine.csv", "omar": "theirs.csv"} {
		if _, err := st.Add(t.Context(), name, strings.NewReader("Plan\nfull\n"), files.Options{By: by}); err != nil {
			t.Fatal(err)
		}
	}
	got := askFiles(t, cfg, `{}`, `{"file":"mine.csv"}`, `{"file":"theirs.csv"}`)
	if !strings.Contains(got[0], "mine.csv") || strings.Contains(got[0], "theirs") || !strings.Contains(got[1], `"rows":1`) || got[2] != noFile {
		t.Errorf("%s\n%s\n%s", got[0], got[1], got[2])
	}
}
