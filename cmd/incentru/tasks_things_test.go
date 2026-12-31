// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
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

func TestTheAppGoesThroughAListAndUndoesAPart(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog(), now: time.Now}
	ctx := context.Background()

	look, err := ops.OpenOwnTask(ctx, everyoneTask, nil)
	if err != nil || look.Problem != "" || len(look.Steps) != 3 {
		t.Fatalf("%v %+v", err, look)
	}
	if b := look.Steps[2]; !b.Known || !b.Changes || len(b.Steps) != 1 || !b.Steps[0].Known || len(b.Steps[0].Details) != 2 || b.Each[0] != "For each one from “"+look.Steps[1].Title+"” in "+look.Steps[1].Systems[0] {
		t.Errorf("the block: %+v", b)
	}
	if got, err := ops.SampleOwnTask(ctx, look.Task); err != nil || len(got.Steps) != 3 || len(got.Steps[2].Steps) != 1 {
		t.Errorf("tried on the first one: %v %+v", err, got)
	}
	saved, err := ops.SaveOwnTask(ctx, "", "", look.Task, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ops.PreviewTask(ctx, tasks.PrefixOwn+saved.ID, client.TaskRequest{})
	for ; err == nil && plan.Checking != nil; plan, err = ops.TaskCheck(ctx, plan.Checking.Key) {
	}
	if err != nil || plan.Changes != 7 || plan.Systems[2].Things == nil {
		t.Fatalf("%v %+v", err, plan)
	}
	sum := plan.Systems[2].Things
	if sum.Of != 12 || len(sum.Counts) != 2 || sum.Undo != "yes" {
		t.Errorf("%+v", sum)
	}
	some, err := ops.ListThings(ctx, "", sum.ID, client.ThingQuery{State: tasks.ThingWillChange})
	if err != nil || some.Found != 7 || some.Things[0].Name == "" {
		t.Fatalf("%v %+v", err, some)
	}
	if one, err := ops.ListThings(ctx, "", sum.ID, client.ThingQuery{Search: some.Things[0].Name}); err != nil || one.Found == 0 || one.Found == 12 {
		t.Errorf("searched: %v %+v", err, one)
	}
	if d, err := ops.ListThing(ctx, "", sum.ID, some.Things[0].N); err != nil || len(d.Systems) != 1 || d.Systems[0].Steps[0].Items[0].Preview == nil {
		t.Errorf("one: %v %+v", err, d)
	}

	// For an approval, only the lists of that change are read.
	st, _, err := ops.approvals()
	if err != nil {
		t.Fatal(err)
	}
	for id, status := range map[string]int{sum.ID: 0, "0123456789abcdef": http.StatusForbidden} {
		c, err := st.Add(approval.Change{Session: approval.NewID(), Tool: "run_task", Things: []approval.Things{{ID: id, Of: 12}}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = ops.ListThings(ctx, c.ID, sum.ID, client.ThingQuery{})
		_, oneErr := ops.ListThing(ctx, c.ID, sum.ID, 1)
		if statusOf(err) != status || statusOf(oneErr) != status {
			t.Errorf("a change about %s: %v, %v", id, err, oneErr)
		}
	}
	for _, id := range []string{"..", "..-..", "nothing", "%2e%2e"} {
		if _, err := ops.ListThings(ctx, "", id, client.ThingQuery{}); statusOf(err) != http.StatusNotFound {
			t.Errorf("%s: %v", id, err)
		}
	}

	run, err := ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	wait := func(state string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); run.State != state; time.Sleep(20 * time.Millisecond) {
			if run, err = ops.TaskRun(ctx, run.ID); err != nil || time.Now().After(end) {
				t.Fatalf("not %s: %v %+v", state, err, run)
			}
		}
	}
	wait(tasks.RunDone)
	if _, err := ops.StopTaskRun(ctx, run.ID); statusOf(err) != http.StatusConflict {
		t.Errorf("stopped when it was over: %v", err)
	}
	if _, err := ops.GoOnTaskRun(ctx, run.ID); statusOf(err) != http.StatusConflict {
		t.Errorf("went on when it was over: %v", err)
	}
	count := func(state string) int {
		v, err := ops.ListThings(ctx, "", sum.ID, client.ThingQuery{State: state})
		if err != nil {
			t.Fatal(err)
		}
		return v.Found
	}
	if n := count(tasks.ThingChanged); n != 7 || !run.CanUndo {
		t.Fatalf("%d changed: %+v", n, run)
	}
	if f, err := ops.ThingsResult(ctx, sum.ID, "csv"); err != nil || !strings.HasSuffix(f.Name, ".csv") || f.Data == "" {
		t.Errorf("saved: %v %+v", err, f.Name)
	}
	for _, step := range []struct {
		what client.UndoThings
		left int
	}{{client.UndoThings{Of: "each", Things: []int{some.Things[0].N}}, 6}, {client.UndoThings{Of: "all"}, 0}} {
		if run, err = ops.UndoThings(ctx, run.ID, step.what); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(20 * time.Second); run.State == tasks.RunUndoing && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if run, err = ops.TaskRun(ctx, run.ID); err != nil {
				t.Fatal(err)
			}
		}
		if n := count(tasks.ThingChanged); n != step.left || count(tasks.ThingUndone) != 7-step.left {
			t.Errorf("after the undo of %+v: %d", step.what, n)
		}
	}
}

// statusOf is the status an error of the app's calls answers with, 0 for none.
func statusOf(err error) int {
	if p := (*client.Problem)(nil); errors.As(err, &p) {
		return p.Status
	}
	if err != nil {
		return -1
	}
	return 0
}

func TestUndoGroupsFromAList(t *testing.T) {
	r := newBesideRig(t)
	cmd := func(args ...string) string {
		t.Helper()
		code, out, errOut := invoke(t, r.env, args...)
		if code != 0 {
			t.Fatalf("%v: %d %s%s", args, code, out, errOut)
		}
		return out
	}
	// Run the example as printed, including the spreadsheet and the two branches.
	doc, err := os.ReadFile("../../docs/tasks.md")
	if err != nil {
		t.Fatal(err)
	}
	var example string
	for _, block := range strings.Split(string(doc), "```") {
		if task, ok := strings.CutPrefix(block, "json\n"); ok && strings.Contains(task, `"Groups from a list"`) {
			example = task
		}
	}
	r.task(example)
	csv := "name,about,owner\n"
	for _, name := range []string{"engineering", "events", "training"} {
		csv += name + ",New description,\"uid=omar.haddad,ou=people,dc=example,dc=org\"\n"
	}
	r.file("groups.csv", csv)
	cmd("connection", "add", "spreadsheet", "--name", "groups-file", "--set", "path="+r.files)
	const groups = "ou=groups,dc=example,dc=org"
	check := func(engineering string, events, training bool) {
		t.Helper()
		res, err := r.ldap.Search(ldap.NewSearchRequest(groups, ldap.ScopeSingleLevel, ldap.NeverDerefAliases,
			0, 0, false, "(objectClass=groupOfNames)", []string{"cn", "description"}, nil))
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, e := range res.Entries {
			found[e.GetAttributeValue("cn")] = e.GetAttributeValue("description")
		}
		desc, kept := found["engineering"]
		_, hasEvents := found["events"]
		_, hasTraining := found["training"]
		if !kept || desc != engineering || hasEvents != events || hasTraining != training {
			t.Fatalf("groups after undo: %v", found)
		}
	}
	run := func() string {
		t.Helper()
		out := cmd("tasks", "run", "own:try", "--yes")
		m := regexp.MustCompile(`Run ([0-9a-f]+): done`).FindStringSubmatch(out)
		if m == nil || !strings.Contains(out, "Made: 2, Changed: 1") || strings.Contains(out, "can't be undone") {
			t.Fatal(out)
		}
		check("New description", true, true)
		return m[1]
	}
	id := run()
	if out := cmd("tasks", "undo", id); !strings.Contains(out, "Undone: 3") {
		t.Fatal(out)
	}
	check("", false, false)
	id = run()
	if out := cmd("tasks", "undo", id, "--outcome", "changed"); !strings.Contains(out, "Made: 2, Undone: 1") {
		t.Fatal(out)
	}
	check("", true, true)
	if out := cmd("tasks", "undo", id, "--thing", "groups/2"); !strings.Contains(out, "Made: 1, Undone: 2") {
		t.Fatal(out)
	}
	check("", false, true)
	// A later edit to an unrelated attribute protects the whole entry.
	change := ldap.NewModifyRequest("cn=training,"+groups, nil)
	change.Add("member", []string{"uid=ann.lee,ou=people,dc=example,dc=org"})
	if err := r.ldap.Modify(change); err != nil {
		t.Fatal(err)
	}
	out := cmd("tasks", "undo", id)
	if !strings.Contains(out, "member") || !strings.Contains(out, "Made: 1, Undone: 2") {
		t.Fatal(out)
	}
	check("", false, true)
}
