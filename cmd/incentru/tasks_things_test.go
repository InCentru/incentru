// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/tasks"
)

const everyoneTask = `{"version":2,"name":"Everyone in one group","systems":{"dir":{"integration":"ldap"}},"steps":[
 {"key":"group","system":"dir","action":"search","input":{"filter":{"always":"(&(objectClass=groupOfNames)(cn=engineering))"}}},
 {"key":"people","system":"dir","action":"search","input":{"filter":{"always":"(objectClass=inetOrgPerson)"}}},
 {"key":"each","each":{"step":"people","list":"rows","steps":[
   {"key":"add","system":"dir","action":"group_add_member","input":{"member_dn":{"item":"dn"},"group_dn":{"from":{"step":"group","value":"rows.dn"}}}}]}}]}`

func TestATaskGoesThroughAListFromTheCommandLine(t *testing.T) {
	env, _ := startIndexedDemo(t)
	files := filepath.Join(env["INCENTRU_STATE_DIR"], tasks.FilesDir)
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "everyone.json"), []byte(everyoneTask), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := invoke(t, env, "tasks", "show", "own:everyone")
	if code != 0 || !strings.Contains(out, "@each\tFor each one in a list") || !strings.Contains(out, "      @add\tAdd a group member, on staff-directory") ||
		!strings.Contains(out, "Person: dn of each one") {
		t.Fatalf("show: %d %s%s", code, out, errOut)
	}
	code, out, errOut = invoke(t, env, "tasks", "run", "own:everyone", "--yes")
	m := regexp.MustCompile(`Run ([0-9a-f]+): done`).FindStringSubmatch(out)
	if code != 0 || m == nil || !strings.Contains(out, "7 changes in 1 system") || !strings.Contains(out, "Will change: 7, Already so: 5") ||
		!strings.Contains(out, "Changed: 7, Already so: 5") {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	for _, step := range []struct {
		args string
		code int
		want string
	}{
		{"stop", 1, "the run is not running"},
		{"go-on", 1, "the run is not paused"},
		{"undo --thing x", 2, "--thing is a number"},
		{"undo --thing nothing/1", 2, "no list called"},
		{"undo --outcome good", 2, "--outcome is made, changed, failed or check"},
		{"undo --outcome made", 1, "nothing here can be undone"},
		{"undo --thing each/1", 0, "Changed: 6, Undone: 1, Already so: 5"},
		{"undo", 0, "Undone: 7, Already so: 5"},
		{"undo", 1, "nothing here can be undone"},
	} {
		words := strings.Fields(step.args)
		args := append([]string{"tasks", words[0], m[1]}, words[1:]...)
		if code, out, errOut := invoke(t, env, args...); code != step.code || !strings.Contains(out+errOut, step.want) {
			t.Errorf("%s: %d %s%s", step.args, code, out, errOut)
		}
	}
	if code, out, errOut := invoke(t, env, "tasks", "run", "own:everyone", "--yes"); code != 0 || !strings.Contains(out, "7 changes in 1 system") {
		t.Errorf("after the undo: %d %s%s", code, out, errOut)
	}
}
