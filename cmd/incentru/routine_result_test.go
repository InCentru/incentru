// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/mailfind"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// emptyGroup takes every person of the directory out of a group.
const emptyGroup = `{"version":2,"name":"Empty a group","systems":{"dir":{"integration":"ldap"}},"stop_if":[{"more_than":2,"of":"removed"}],
 "tables":[{"key":"people","label":"People","id":"dn","columns":[{"key":"dn","label":"DN"},{"key":"cn","label":"Name"}],
  "from":{"system":"dir","action":"search","input":{"filter":{"always":"(objectClass=inetOrgPerson)"}},"list":"rows"}}],
 "steps":[{"key":"group","system":"dir","action":"search","input":{"filter":{"always":"(&(objectClass=groupOfNames)(cn=engineering))"}}},
  {"key":"each","each":{"table":"people","steps":[
   {"key":"leave","system":"dir","action":"group_remove_member","input":{"member_dn":{"item":"dn"},"group_dn":{"from":{"step":"group","value":"rows.dn"}}}}]}}],
 "result":{"columns":[{"name":"Name","value":{"item":"cn"}}]}}`

func writeState(t *testing.T, folder, name, text string) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestATaskStopsOnTheCommandLine(t *testing.T) {
	env, directory := startIndexedDemo(t)
	writeState(t, filepath.Join(directory, tasks.FilesDir), "empty.json", emptyGroup)
	if code, out, errOut := invoke(t, env, "tasks", "run", "own:empty", "--yes"); code != 1 || !strings.Contains(out+errOut, "At most 2 are allowed.") || !strings.Contains(out+errOut, "--over-brake") {
		t.Errorf("--yes alone: %d %s%s", code, out, errOut)
	}
	code, out, errOut := invoke(t, env, "tasks", "run", "own:empty", "--yes", "--over-brake")
	if code != 0 || !regexp.MustCompile(`Run [0-9a-f]+: done`).MatchString(out) {
		t.Errorf("--over-brake: %d %s%s", code, out, errOut)
	}
}

// The people of the result are not in the index, so only the privacy settings say what to hide.
func TestARoutineEmailsAResultWithoutNames(t *testing.T) {
	conf := trusted(t)
	if conf == nil {
		return
	}
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog(), now: time.Now}
	relay := &mailRelay{user: "ada@example.org", password: "app-pass"}
	got, err := client.SetUpEmail(context.Background(), ops, &sync.Mutex{}, client.EmailEdit{Address: "ada@example.org", Password: "app-pass", Tell: true,
		Send: &mailfind.Server{Host: "127.0.0.1", Port: relay.listen(t, conf), Security: "tls", User: "ada@example.org"}})
	if err != nil || got.Problem != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if err := os.RemoveAll(filepath.Join(directory, "index")); err != nil {
		t.Fatal(err)
	}
	writeState(t, filepath.Join(directory, tasks.FilesDir), "empty.json", strings.Replace(emptyGroup, `"more_than":2`, `"more_than":50`, 1))
	routine := `{"name":"Nightly","ask_first":false,"when":{"schedule":{"every":"day","at":"02:00"}},"do":[{"task":{"id":"own:empty"}},{"result":{"save":"nightly-people","email":true,"as_they_are":REAL}}]}`
	mailed := func(real string) string {
		t.Helper()
		writeState(t, filepath.Join(directory, routines.FilesDir), "nightly.json", strings.Replace(routine, "REAL", real, 1))
		if code, out, errOut := invoke(t, env, "routines", "run", "nightly"); code != 0 || !strings.Contains(out, "Sent the result by email.") {
			t.Fatalf("the run: %d %s%s", code, out, errOut)
		}
		mail := relay.last()
		m := regexp.MustCompile(`(?s)name="?nightly-people\.csv"?.*?\r\n\r\n([A-Za-z0-9+/=\r\n]+)`).FindStringSubmatch(mail)
		if m == nil {
			t.Fatalf("nothing is attached: %s", mail)
		}
		b, err := base64.StdEncoding.DecodeString(strings.NewReplacer("\r", "", "\n", "").Replace(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(mail, m[1], "") + string(b)
	}
	masked := mailed("false")
	if !strings.Contains(masked, "[name 1]") || !strings.Contains(masked, "Changed") {
		t.Errorf("the masked mail: %s", masked)
	}
	if code, out, errOut := invoke(t, env, "tasks", "undo", lastRunID(t, env)); code != 0 {
		t.Fatalf("undo: %d %s%s", code, out, errOut)
	}
	real := mailed("true")
	names := regexp.MustCompile(`(?m)^"?([A-Z][^,\r\n"]+ [^,\r\n"]+)"?,(?:Changed|Already so)`).FindAllStringSubmatch(real, -1)
	if len(names) < 3 {
		t.Fatalf("the mail with names: %s", real)
	}
	for _, n := range names {
		if strings.Contains(masked, n[1]) {
			t.Errorf("the masked mail holds %s", n[1])
		}
	}
}

func lastRunID(t *testing.T, env map[string]string) string {
	t.Helper()
	_, out, _ := invoke(t, env, "tasks", "runs")
	id := regexp.MustCompile(`[0-9a-f]{16,}`).FindString(out)
	if id == "" {
		t.Fatalf("no run: %s", out)
	}
	return id
}

func TestApplyRefusesAScheduleWithoutARule(t *testing.T) {
	env, directory := startIndexedDemo(t)
	writeState(t, filepath.Join(directory, tasks.FilesDir), "empty.json", strings.Replace(emptyGroup, `"stop_if":[{"more_than":2,"of":"removed"}],`, "", 1))
	routine := func(stop string) string {
		return "routines:\n  - id: nightly-groups\n    name: Nightly groups\n    when: {schedule: {every: day, at: \"02:00\"}}\n    do: [{task: {id: \"own:empty\"" + stop + "}}]\n"
	}
	file := filepath.Join(directory, "routines.d", "nightly-groups.json")
	code, out, errOut := runApplyTest(t, env, routine(""))
	if _, err := os.Stat(file); code != 1 || !strings.Contains(errOut, "stop_if") || err == nil {
		t.Fatalf("without a rule: %d %s%s", code, out, errOut)
	}
	code, out, errOut = runApplyTest(t, env, routine(", stop_if: [{more_than: 2, of: removed}]"))
	if _, err := os.Stat(file); code != 0 || err != nil {
		t.Fatalf("with a rule: %d %s%s", code, out, errOut)
	}
}
