// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/tasks"
)

const staffTask = `{"version":2,"name":"Staff in one group","systems":{"dir":{"integration":"ldap"}},
 "tables":[{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login","required":true}]},
  {"key":"accounts","label":"Accounts","id":"uid","columns":[{"key":"uid","label":"Login"},{"key":"dn","label":"Entry"}],
   "from":{"system":"dir","action":"search","list":"rows","input":{"filter":{"always":"(objectClass=inetOrgPerson)"},"page_size":{"always":5}}}}],
 "steps":[
 {"key":"group","system":"dir","action":"search","input":{"filter":{"always":"(&(objectClass=groupOfNames)(cn=engineering))"}}},
 {"key":"found","list":{"table":"staff","do":"lookup","by":"login","in":{"table":"accounts","by":"uid"},"as":"account"}},
 {"key":"each","each":{"step":"found","list":"items","steps":[
   {"key":"add","system":"dir","action":"group_add_member","input":{"member_dn":{"item":"account.dn"},"group_dn":{"from":{"step":"group","value":"rows.dn"}}}}]}}]}`

// compareTask tells who of a file has no account in the directory, and the other way around.
const compareTask = `{"version":2,"name":"Who has no account","systems":{"dir":{"integration":"ldap"}},
 "tables":[{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login"}]},
  {"key":"accounts","label":"Accounts","columns":[{"key":"uid","label":"Login"}],
   "from":{"system":"dir","action":"search","list":"rows","input":{"filter":{"always":"(objectClass=inetOrgPerson)"}}}}],
 "steps":[{"key":"diff","list":{"do":"compare","first":{"table":"staff","by":"login"},"second":{"table":"accounts","by":"uid"}}}]}`

func TestTheCommandLineComparesTwoLists(t *testing.T) {
	env, _ := startIndexedDemo(t)
	files := filepath.Join(env["INCENTRU_STATE_DIR"], tasks.FilesDir)
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	csv := filepath.Join(t.TempDir(), "staff.csv")
	for name, text := range map[string]string{filepath.Join(files, "who.json"): compareTask, csv: "login\nomar.haddad\nnobody.here\n"} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for args, want := range map[string]string{
		"":                                      "Set apart 1 11 0 1 0 ",
		"--only nobody.here":                    "Set apart 1 0 0 0 0 ",
		"--only who.is.this":                    "None of those you chose is in Staff or Accounts.",
		"--only omar.haddad --only nobody.here": "Set apart 1 0 0 1 0 ",
	} {
		_, out, errOut := invoke(t, env, append([]string{"tasks", "run", "own:who", "--rows", csv}, strings.Fields(args)...)...)
		if !strings.Contains(strings.Join(strings.Fields(out+errOut), " "), want) {
			t.Errorf("%s: %s%s", args, out, errOut)
		}
	}
}

func TestATaskTakesTheRowsOfAFileFromTheCommandLine(t *testing.T) {
	env, _ := startIndexedDemo(t)
	files := filepath.Join(env["INCENTRU_STATE_DIR"], tasks.FilesDir)
	write := func(name, text string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	task := write(filepath.Join(files, "staff.json"), staffTask)
	dir := t.TempDir()
	for _, args := range [][]string{{"tasks", "show", "own:staff"}, {"tasks", "check", task}} {
		if code, out, errOut := invoke(t, env, args...); code != 0 || !strings.Contains(out, "staff\tStaff, from a file you give: --rows staff=<file>") ||
			!strings.Contains(out, "login\tLogin (text, names the row, required)") || !strings.Contains(out, "accounts\tAccounts, from ") {
			t.Fatalf("%v: %d %s%s", args, code, out, errOut)
		}
	}
	csv := write(filepath.Join(dir, "staff.csv"), "Person,Room\nomar.haddad,1\nnobody.here,2\namara.okafor,3\n,4\n")
	result := filepath.Join(dir, "result.csv")
	run := func(more ...string) (int, string) {
		t.Helper()
		code, out, errOut := invoke(t, env, append([]string{"tasks", "run", "own:staff"}, more...)...)
		return code, out + errOut
	}
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"", 1, "Give the rows of Staff"},
		{"--rows " + csv, 1, "Staff has no column Login. It has Person, Room."},
		{"--rows " + csv + " --column Person", 2, "--column is"},
		{"--rows " + csv + " --column Person=accounts.uid", 2, "for a table without --rows"},
		{"--rows " + csv + " --rows staff=" + csv, 2, "twice"},
		{"--rows " + csv + " --save result.txt", 2, ".xlsx or .csv"},
		{"--first 1 --only-failed", 2, "not together"},
		{"--first 1 --only omar.haddad", 2, "not together"},
		{"--rows " + csv + " --column Person=login --only-failed", 1, "nothing failed the last time"},
	} {
		if code, out := run(strings.Fields(c.args)...); code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: %d %s", c.args, code, out)
		}
	}
	code, out := run("--rows", csv, "--column", "Person=login", "--first", "1", "--yes")
	if code != 0 || !strings.Contains(out, "Already so: 1, Not chosen: 3") {
		t.Fatalf("the first one: %d %s", code, out)
	}
	if code, out := run("--rows", csv, "--column", "Person=login", "--only", "AMARA.okafor", "--only", "omar.haddad"); !strings.Contains(out, "Not chosen: 2") {
		t.Errorf("two by name: %d %s", code, out)
	}
	code, out = run("--rows", "staff="+csv, "--column", "Person=staff.login", "--save", result, "--yes")
	if code != 0 || !strings.Contains(out, "Staff: 4 rows from staff.csv") || !strings.Contains(out, "Accounts: 12 rows from ") ||
		!strings.Contains(out, "Can't be done: 2, Changed: 1, Already so: 1") || !strings.Contains(out, "nobody.here (row 3)") {
		t.Fatalf("all: %d %s", code, out)
	}
	b, err := os.ReadFile(result)
	if err != nil || !strings.Contains(string(b), "4,amara.okafor,Changed") || !strings.Contains(string(b), "5,,Can't be done,There is nothing for Login.") {
		t.Errorf("the result: %v\n%s", err, b)
	}
	if code, out := run("--rows", csv, "--column", "Person=login", "--save", result, "--yes"); code != 1 || !strings.Contains(out, "is there already") {
		t.Errorf("a result over another: %d %s", code, out)
	}
	if code, out := run("--rows", csv, "--column", "Person=login", "--only-failed"); !strings.Contains(out, "Can't be done: 2, Not chosen: 2") {
		t.Errorf("those that failed: %d %s", code, out)
	}
}

// The example in the documentation reads a spreadsheet of the demo's shared files and its directory.
func TestTheExampleOfATaskWithTablesRuns(t *testing.T) {
	raw, err := os.ReadFile("../../docs/tasks.md")
	if err != nil {
		t.Fatal(err)
	}
	example := ""
	for _, block := range strings.Split(string(raw), "```") {
		if doc, ok := strings.CutPrefix(block, "json\n"); ok && strings.Contains(doc, `"tables"`) {
			example = doc
		}
	}
	r := exampleOrg(t)
	files := filepath.Join(r.env["INCENTRU_STATE_DIR"], tasks.FilesDir)
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "new-staff.json"), []byte(example), 0o600); err != nil {
		t.Fatal(err)
	}
	want(t, "the first run", r.run("own:new-staff"), "Staff: 14 rows from Read a spreadsheet in shared-files", "Accounts: 12 rows from Search entries in staff-directory",
		"2 changes in 1 system", "Made: 2")
	want(t, "the second run", r.run("own:new-staff"), "Accounts: 14 rows", "No changes")
}

func TestComparisonSidesInTheFileAndEditor(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog(), now: time.Now}
	ctx := context.Background()
	const doc = `{"version":2,"name":"Titles","systems":{"dir":{"integration":"ldap"}},
	"tables":[{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login"},{"key":"title","label":"Title"}]}],
	"stop_if":[{"more_than":5}],"steps":[
	{"key":"find","system":"dir","action":"search","input":{"filter":{"always":"(objectClass=inetOrgPerson)"}}},
	{"key":"diff","list":{"do":"compare","first":{"table":"staff","by":"login"},"second":{"step":"find","list":"rows","by":"uid"},"fields":["title"]}},
	{"key":"fix","each":{"step":"diff","list":"LIST","steps":[{"key":"set","system":"dir","action":"modify","input":{
	"dn":{"item":"second.dn"},"changes":{"formula":"{'title': {'op':'replace','values':[VALUE]}}"}}}]}}]}`
	for _, tc := range []struct {
		list, value, want string
		code              int
	}{
		{"only_second", "'New'", "Use item.dn", 1},
		{"different", "item.second.title", "item.first.title", 0},
		{"different", "lower(item.second.title)", "", 0},
	} {
		file := strings.NewReplacer("LIST", tc.list, "VALUE", tc.value).Replace(doc)
		path := filepath.Join(t.TempDir(), "titles.json")
		if err := os.WriteFile(path, []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := invoke(t, env, "tasks", "check", path)
		if code != tc.code || !strings.Contains(out+errOut, tc.want) || (tc.want == "" && strings.Contains(out, "Warning:")) {
			t.Errorf("%s: %d %s%s", tc.value, code, out, errOut)
		}
		look, err := ops.OpenOwnTask(ctx, file, nil)
		if err != nil {
			t.Fatal(err)
		}
		draft, err := ops.DraftOwnTask(ctx, look.Task)
		if err != nil {
			t.Fatal(err)
		}
		if tc.code != 0 {
			if !strings.Contains(look.Problem, tc.want) || len(draft.Problems) == 0 || !strings.Contains(draft.Problems[0].Says, tc.want) {
				t.Errorf("%s: %v", look.Problem, draft.Problems)
			}
		} else if look.Problem != "" || len(draft.Problems) != 0 || !strings.Contains(strings.Join(look.Warnings, " "), tc.want) || (tc.want == "") != (len(look.Warnings) == 0) || len(draft.Warnings) != len(look.Warnings) {
			t.Errorf("%s: %v %v %v %v", tc.value, look.Problem, draft.Problems, look.Warnings, draft.Warnings)
		} else if len(draft.Warnings) > 0 && (draft.Warnings[0].Step != "set" || draft.Warnings[0].Part != "input.changes") {
			t.Errorf("the warning is at %+v", draft.Warnings[0])
		}
	}
}
