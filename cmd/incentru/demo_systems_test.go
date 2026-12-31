// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// demoRig is Example Org with every sample system, its things listed.
type demoRig struct {
	t       *testing.T
	env     map[string]string
	ops     *nodeOps
	systems *demoSystems

	mu  sync.Mutex
	log bytes.Buffer
}

// newDemoRig starts Example Org in the state directory of env.
func newDemoRig(t *testing.T, env map[string]string, install demoInstall) *demoRig {
	t.Helper()
	r := startDemoRig(t, env, install)
	r.refresh()
	return r
}

func startDemoRig(t *testing.T, env map[string]string, install demoInstall) *demoRig {
	t.Helper()
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	r := &demoRig{t: t, env: env, ops: &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}}
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r.systems, err = startDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, install, func(line string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.log.WriteString(line + "\n")
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func exampleOrg(t *testing.T) *demoRig {
	t.Helper()
	return newDemoRig(t, standaloneEnv(t), func(context.Context, string) error { return nil })
}

func (r *demoRig) refresh() {
	r.t.Helper()
	if code, out, errOut := invoke(r.t, r.env, "index", "refresh"); code != 0 {
		r.t.Fatalf("index refresh: %d %s%s", code, out, errOut)
	}
}

// run runs a task with the inputs given as key=value and returns what it printed.
func (r *demoRig) run(task string, inputs ...string) string {
	r.t.Helper()
	args := []string{"tasks", "run", task, "--yes"}
	for _, in := range inputs {
		args = append(args, "--input", in)
	}
	code, out, errOut := invoke(r.t, r.env, args...)
	if code != 0 {
		r.t.Fatalf("%s: %d %s%s", task, code, out, errOut)
	}
	return out
}

// read is what a single reading action answers, as JSON.
func (r *demoRig) read(action string, input map[string]any) string {
	r.t.Helper()
	plan, err := r.ops.PreviewTask(context.Background(), "action:"+action, client.TaskRequest{Inputs: input})
	if err != nil || !plan.Report || len(plan.Results) == 0 {
		r.t.Fatalf("%s: %v %+v", action, err, plan)
	}
	b, _ := json.Marshal(plan)
	return string(b)
}

func (r *demoRig) data() (local.Data, error) {
	_, data, err := r.ops.open()
	return data, err
}

func (r *demoRig) wantLog(lines ...string) {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, want := range lines {
		if !strings.Contains(r.log.String(), want) {
			r.t.Errorf("the systems did not receive %q:\n%s", want, r.log.String())
		}
	}
}

func want(t *testing.T, what, out string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			t.Errorf("%s: want %q in\n%.2000s", what, p, out)
		}
	}
}

func TestDemoAnswersEveryReadOfItsIntegrations(t *testing.T) {
	r := exampleOrg(t)
	known := knownConnectors(r.ops.directory, nil)
	inputs := map[string]map[string]any{
		"helpdesk:get_ticket":          {"ticket_id": "1"},
		"helpdesk:find_user":           {"query": "mei.chen@example.org"},
		"helpdesk:get_group_member":    {"user_id": "1012", "group_id": "2001"},
		"helpdesk:list_group_members":  {"group_id": "2001"},
		"helpdesk:list_user_groups":    {"user_id": "1012"},
		"helpdesk:view_tickets":        {"view_id": 3001},
		"helpdesk:search_articles":     {"text": "vpn"},
		"helpdesk:get_article":         {"article_id": 3},
		"helpdesk:ticket_counts":       {"from": "2020-01-01", "to": "2099-01-01"},
		"devices:find_asset":           {"asset_tag": "LAP-0001"},
		"devices:find_user":            {"username_or_email": "mei.chen"},
		"devices:list_user_assets":     {"user_id": "11"},
		"devices:warranties_ending":    {"before": "2099-01-01"},
		"devices:asset_moves":          {"from": "2020-01-01", "to": "2099-01-01"},
		"chat:find_user_by_email":      {"email": "mei.chen@example.org"},
		"chat:find_user_by_username":   {"username": "mei.chen"},
		"chat:list_user_memberships":   {"user_id": "me"},
		"chat:quiet_channels":          {"quiet_since": time.Now().AddDate(0, -3, 0).Format(time.DateOnly)},
		"chat:get_channel":             {"channel_id": "TOWN"},
		"chat:list_channel_members":    {"channel_id": "TOWN"},
		"chat:list_channels":           {"team_id": "TEAM"},
		"shared-files:latest_backup":   {},
		"shared-files:list":            {"recursive": true},
		"shared-files:read_table":      {"path": "reports/staff.csv"},
		"shared-files:watch_new_files": {},
	}
	channels := r.read("chat:list_team_channels", nil)
	want(t, "channels", channels, "Town Square", "Summer party")
	data, err := r.data()
	if err != nil {
		t.Fatal(err)
	}
	town := data.Connections[data.Find("chat")].Config["announcement_channel"]
	inputs["chat:get_channel"]["channel_id"], inputs["chat:list_channel_members"]["channel_id"] = town, town
	inputs["chat:list_channels"]["team_id"] = demo.ChatTeam
	for name, key := range map[string]string{"helpdesk": "zendesk", "devices": "snipe_it", "chat": "mattermost", "shared-files": "files"} {
		c, ok := known.Get(key)
		if !ok {
			t.Fatalf("%s does not come with incentru", key)
		}
		for _, a := range c.Manifest().Actions {
			id := name + ":" + a.Key
			if !a.ReadOnly || a.Key == "get_job" || strings.HasPrefix(a.Key, "watch_") {
				continue
			}
			out := r.read(id, inputs[id])
			if strings.Contains(out, `"error"`) {
				t.Errorf("%s: %.600s", id, out)
			}
		}
	}
}

func TestDemoChangesShowInTheNextRead(t *testing.T) {
	r := exampleOrg(t)

	r.run("action:helpdesk:create_ticket", "description=The door sticks", "subject=Office door", "requester_email=ines.duarte@example.org")
	r.run("action:helpdesk:update_ticket", "ticket_id=11", "comment=We will oil it", "status=pending", "priority=high")
	want(t, "ticket 11", r.read("helpdesk:get_ticket", map[string]any{"ticket_id": "11"}), "Office door", "The door sticks", "pending", "high", "Ines Duarte")
	r.run("action:helpdesk:suspend_user", "user_id=1012")
	want(t, "suspended", r.read("helpdesk:find_user", map[string]any{"query": "ines.duarte@example.org"}), `true`)
	want(t, "search", r.read("helpdesk:search_tickets", map[string]any{"text": "requester:ines.duarte@example.org", "status": "unsolved"}), "Office door")
	r.wantLog(`opened ticket 11 for ines.duarte@example.org: "Office door"`, `reply "We will oil it"`)

	r.run("action:devices:check_in_asset", "asset_tag=LAP-0005")
	want(t, "returned", r.read("devices:find_asset", map[string]any{"asset_tag": "LAP-0005"}), "Engineering laptop")
	r.wantLog("took back LAP-0005 from tomas.rivera")

	r.run("task:chat:quiet_channels", "since="+time.Now().AddDate(0, -3, 0).Format(time.DateOnly))
	r.run("task:shared-files:old")
	r.run("action:shared-files:upload", "name=today.txt", "content=Nothing to report")
	want(t, "uploaded", r.read("shared-files:list", map[string]any{"recursive": true}), "today.txt")

	// What cannot be done changes nothing.
	call := func(method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, "http://"+r.systems.apiAddress+path, strings.NewReader(body))
		if strings.HasPrefix(path, "/api/") {
			req.SetBasicAuth("hana.sato@example.org/token", r.systems.api.Key)
		} else {
			req.Header.Set("Authorization", "Bearer "+r.systems.api.Devices.Key)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, out := call(http.MethodGet, "/api/v2/tickets/0", ""); code != http.StatusNotFound {
		t.Errorf("ticket 0: %d %s", code, out)
	}
	if code, out := call(http.MethodPost, "/api/v2/tickets", `{"ticket":{"comment":{"body":"Hello"},"assignee_id":1012}}`); code != http.StatusUnprocessableEntity {
		t.Errorf("a ticket for someone who is no agent: %d %s", code, out)
	}
	if code, out := call(http.MethodGet, "/api/v2/tickets/12", ""); code != http.StatusNotFound {
		t.Errorf("the refused ticket is there: %d %s", code, out)
	}

	// A deleted person's id is not given to somebody else.
	add := func(username string) string {
		_, out := call(http.MethodPost, "/devices/api/v1/users", `{"username":"`+username+`","first_name":"New"}`)
		var res struct{ Payload struct{ ID json.Number } }
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Payload.ID == "" {
			t.Fatalf("adding %s: %v %s", username, err, out)
		}
		return res.Payload.ID.String()
	}
	first := add("new.one")
	call(http.MethodDelete, "/devices/api/v1/users/"+first, "")
	if second := add("new.two"); second == first {
		t.Errorf("the id %s was used twice", first)
	}

	// Each part has a key of its own, and refuses another's.
	for _, c := range []struct{ path, user, password, bearer string }{
		{"/api/v2/users/me", "hana.sato@example.org/token", "wrong", ""},
		{"/devices/api/v1/users/me", "", "", r.systems.api.Key},
		{"/chat/api/v4/users/me", "", "", r.systems.api.Devices.Key},
		{"/files/", "hana.sato", r.systems.api.Key, ""},
	} {
		req, _ := http.NewRequest(http.MethodGet, "http://"+r.systems.apiAddress+c.path, nil)
		if c.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+c.bearer)
		} else {
			req.SetBasicAuth(c.user, c.password)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with another key: %s", c.path, res.Status)
		}
	}
}

// Each thing the first question offers has a task to run on Example Org.
func TestDemoRunsATaskForEachChoice(t *testing.T) {
	r := exampleOrg(t)
	want(t, "backup", r.run("task:shared-files:backup"), "Look at the newest backup")
	r.run("task:helpdesk:close_solved")
	r.wantLog("changed ticket 4: status closed", "changed ticket 10: status closed")
	r.run("task:devices:hand_out_laptop", "device=LAP-0013", "person=jonas.berg@example.org")
	r.wantLog("handed out LAP-0013 to jonas.berg")
	r.run("recipe:announcement", "title=Office closed", "message=We are closed on Friday.")
	r.wantLog(`chat: posted in Town Square: "**Office closed**`)

	report := r.run("recipe:helpdesk_report", "period=last_week")
	if !regexp.MustCompile(`Tickets, Opened: [1-9]\d* \(was [1-9]`).MatchString(report) {
		t.Errorf("tickets opened in both weeks: %s", report)
	}
	want(t, "report", report, "Tickets, Solved: 2 (was 1", "Ratings, Good: 1 (was 1", "Laptop will not start")
}

// Each check finds what Example Org has for it to find.
func TestDemoChecksFindSomething(t *testing.T) {
	r := exampleOrg(t)
	e, err := r.ops.routineEngine()
	if err != nil {
		t.Fatal(err)
	}
	data, err := r.data()
	if err != nil {
		t.Fatal(err)
	}
	for name, titles := range map[string][]string{
		"helpdesk": {`"key":"tickets_waiting","group":"worth_doing"`, `"key":"unhappy_customers","group":"worth_doing"`, "Ticket 10"},
		"devices": {"LAP-0009 Sales laptop 3", `"key":"unused_licences","group":"worth_doing"`, `"title":"Example Design"`,
			"LAP-0007 Engineering laptop 4", "Viktor Olsen"},
		"shared-files": {`"key":"backup_old","group":"fix_now"`},
	} {
		page, err := e.CheckUp(context.Background(), data.Connections[data.Find(name)].ID, tasks.By{})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(page)
		want(t, name, string(b), titles...)
	}
}

func TestReadyTasksPutUsedTasksFirstThenWiderOnes(t *testing.T) {
	r := exampleOrg(t)
	ctx := t.Context()
	e, err := r.ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	e.Settled(&tasks.Plan{Task: "recipe:announcement"}, tasks.By{}, "")
	list, err := r.ops.Tasks(ctx, "")
	if err != nil || len(list) == 0 || list[0].ID != "recipe:announcement" {
		t.Fatalf("used task first: %v", err)
	}
	for i := 2; i < len(list) && strings.HasPrefix(list[i].ID, "recipe:"); i++ {
		if len(list[i].Systems) > len(list[i-1].Systems) {
			t.Fatalf("%s should come before %s", list[i].ID, list[i-1].ID)
		}
	}
}

func TestCopyAndRunSomeoneIsLeaving(t *testing.T) {
	r := exampleOrg(t)
	ctx := t.Context()
	for _, key := range []string{"unknown", contract.RecipeJoining, contract.RecipeAdmins} {
		if _, err := r.ops.ReadyTask(ctx, key); err == nil {
			t.Fatalf("opened %q without a file", key)
		}
	}
	ro, err := r.ops.ReadyTask(i18n.WithLang(ctx, "ro"), "someone_leaving")
	if err != nil || ro.Task.Name != "Cineva pleacă" || ro.Questions[0].Label != "Cine pleacă" {
		t.Fatalf("Romanian task: %v %s", err, ro.Task.Name)
	}
	look, err := r.ops.ReadyTask(ctx, "someone_leaving")
	if err != nil || look.Problem != "" || look.Task.Name != "Someone is leaving" || len(look.Steps) != 1 || len(look.Steps[0].Parts) < 2 {
		t.Fatalf("open: %v %s %s", err, look.Problem, look.Task.Name)
	}
	saved, err := r.ops.SaveOwnTask(ctx, "", "", look.Task, nil)
	if err != nil || saved.Forms[0] != "word:someone_leaving" {
		t.Fatalf("save: %v %v", err, saved.Forms)
	}
	id := "own:" + saved.ID
	form, err := r.ops.TaskForm(ctx, id)
	if err != nil || len(form.Routines) != 1 || form.Routines[0].Suggested == nil {
		t.Fatalf("suggestions: %v %+v", err, form.Routines)
	}
	// No system of the example says who is leaving, so nothing would start it.
	if form.Routines[0].Available || form.Routines[0].Needs == "" {
		t.Fatalf("offers a routine nothing starts: %+v", form.Routines[0])
	}
	if f, err := r.ops.TaskForm(i18n.WithLang(ctx, "ro"), id); err != nil || f.Routines[0].When != "Când cineva este marcat ca plecând" {
		t.Fatalf("Romanian start: %v %+v", err, f.Routines)
	}
	suggestion := form.Routines[0].Suggested
	if suggestion.Do[0].Task.ID != id || suggestion.Do[0].Task.Input["person"] != "item" {
		t.Fatalf("what the routine runs: %+v", suggestion.Do[0].Task)
	}
	on, err := r.ops.SaveRoutine(ctx, client.RoutineSave{Routine: suggestion})
	if err != nil || !on.On || !on.Ask {
		t.Fatalf("routine: %v %+v", err, on)
	}
	if f, err := r.ops.TaskForm(ctx, id); err != nil || len(f.Routines) != 1 || f.Routines[0].ID != on.ID || !f.Routines[0].On {
		t.Fatalf("the routine on the task: %v %+v", err, f.Routines)
	}
	if says := form.Routines[0].Details[0].Says; says != "Taken from what starts it" {
		t.Fatalf("where the person comes from: %q", says)
	}
	renamed := *suggestion
	renamed.ID, renamed.Name = on.ID, "Leavers"
	if _, err := r.ops.SaveRoutine(ctx, client.RoutineSave{Routine: &renamed}); err != nil {
		t.Fatal(err)
	}
	if f, err := r.ops.TaskForm(ctx, id); err != nil || f.Routines[0].ID != on.ID {
		t.Fatalf("offers a renamed routine again: %v %+v", err, f.Routines)
	}
	r.run(id, "person=mei.chen@example.org", "successor=hana.sato@example.org")
}

func TestDemoSomeoneIsLeavingEverywhere(t *testing.T) {
	r := startDemoRig(t, standaloneEnv(t), func(context.Context, string) error { return nil })
	code, out, errOut := invoke(t, r.env, "tasks", "run", "recipe:someone_leaving", "--yes",
		"--input", "person=mei.chen@example.org", "--input", "successor=hana.sato@example.org")
	if code == 0 || !strings.Contains(errOut, "incentru index refresh") || strings.Contains(out, "not needed") {
		t.Fatalf("before reading the lists: %d %s%s", code, out, errOut)
	}
	if code, out, errOut := invoke(t, r.env, "tasks", "runs"); code != 0 || !strings.Contains(out, "No runs yet.") {
		t.Fatalf("run history before refresh: %d %s%s", code, out, errOut)
	}
	r.refresh()
	r.run("recipe:someone_leaving", "person=mei.chen@example.org", "successor=hana.sato@example.org")
	r.wantLog("uid=mei.chen,ou=people,dc=example,dc=org: set pwdAccountLockedTime",
		"changed ticket 7: assignee hana.sato@example.org", "changed ticket 8: assignee hana.sato@example.org",
		"helpdesk: suspended mei.chen@example.org",
		"took back LAP-0006 from mei.chen", "took back SCR-0001 from mei.chen",
		"chat: turned off the account of mei.chen", "website: ")
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.ContainsFunc(strings.Split(r.log.String(), "\n"), func(l string) bool {
		return strings.HasPrefix(l, "website") && strings.Contains(l, "mei")
	}) {
		t.Errorf("the website account was left alone:\n%s", r.log.String())
	}
}

// Undoing "Someone is leaving" gives the devices back to the person who had them, and says before and
// after that the tickets stay with the successor.
func TestDemoUndoingALeavingGivesTheDevicesBack(t *testing.T) {
	r := exampleOrg(t)
	r.run("recipe:someone_leaving", "person=mei.chen@example.org", "successor=hana.sato@example.org")
	r.wantLog("took back LAP-0006 from mei.chen", "took back SCR-0001 from mei.chen")
	ctx := context.Background()
	runs, err := r.ops.TaskRuns(ctx)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs: %v %+v", err, runs)
	}
	for _, preview := range []bool{true, false} {
		undo, err := r.ops.UndoTaskRun(ctx, runs[0].ID, nil, preview)
		if err != nil || len(undo.Steps) == 0 {
			t.Fatalf("undo: %v %+v", err, undo)
		}
		if len(undo.Stays) != 1 || undo.Stays[0].ID != "helpdesk/hand_over" {
			t.Errorf("preview %v, what stays: %+v", preview, undo.Stays)
		}
		for _, s := range undo.Steps {
			if !s.OK {
				t.Errorf("preview %v, a step: %+v", preview, s)
			}
		}
	}
	r.wantLog("handed out LAP-0006 to mei.chen", "handed out SCR-0001 to mei.chen")
}

func TestDemoSomeoneIsJoiningEverywhere(t *testing.T) {
	r := exampleOrg(t)
	ctx := context.Background()
	plan, err := r.ops.PreviewTask(ctx, joiningTask, client.TaskRequest{Inputs: map[string]any{
		"first_name": "Zoë", "last_name": "Müller", "colleague": "mei.chen@example.org",
		"device": map[string]any{"system": "devices", "id": "113", "title": "Spare laptop 1"}}})
	if err != nil || len(plan.Blocked) > 0 {
		t.Fatalf("plan: %v %+v", err, plan.Blocked)
	}
	var on []string
	for _, s := range plan.Systems {
		if !s.Off && s.LeftOut == "" {
			on = append(on, s.System)
		}
	}
	slices.Sort(on)
	if !slices.Equal(on, []string{"chat", "devices", "helpdesk", demoSuiteName, demoDirectoryName, "website-admin"}) {
		t.Fatalf("systems: %v", on)
	}
	run, err := r.ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, r.ops, run.ID); run.State != tasks.RunDone {
		b, _ := json.Marshal(run)
		t.Fatalf("run: %s", b)
	}
	r.wantLog("website: added the user zoe.muller (zoe.muller@example.org) as author",
		"devices: handed out LAP-0013 to zoe.muller", "helpdesk: added Zoë Müller <zoe.muller@example.org> as agent",
		"chat: added zoe.muller")

	made, err := r.ops.TaskPasswords(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	passwords := map[string]string{}
	for _, m := range made {
		passwords[m.System] = m.Password
	}
	directory, website := passwords[demoDirectoryName], passwords["website-admin"]
	if directory == "" || website == "" || directory == website {
		t.Fatalf("the directory and the website need a password each: %d made", len(made))
	}

	undo, err := r.ops.UndoTaskRun(ctx, run.ID, nil, false)
	if err != nil || slices.ContainsFunc(undo.Steps, func(u client.TaskUndoStep) bool { return !u.OK }) {
		t.Fatalf("undo: %v %+v", err, undo.Steps)
	}
	r.wantLog("website: removed the user zoe.muller", "devices: took back LAP-0013 from zoe.muller",
		"directory: deleted uid=zoe.muller", "chat: turned off the account of zoe.muller")
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range made {
		if strings.Contains(r.log.String(), m.Password) {
			t.Errorf("the log holds the password made for %s", m.System)
		}
	}
}

// Without a laptop picked, the task does not count one, and all it did can be undone.
func TestDemoSomeoneIsJoiningWithoutALaptop(t *testing.T) {
	r := exampleOrg(t)
	ctx := context.Background()
	plan, err := r.ops.PreviewTask(ctx, joiningTask, client.TaskRequest{Inputs: map[string]any{
		"first_name": "Ana", "last_name": "Pop", "colleague": "mei.chen@example.org"}})
	if err != nil || len(plan.Blocked) > 0 {
		t.Fatalf("plan: %v %+v", err, plan.Blocked)
	}
	run, err := r.ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, r.ops, run.ID); run.State != tasks.RunDone || run.Summary != plan.Summary {
		t.Errorf("run: %s, %q for a plan of %q", run.State, run.Summary, plan.Summary)
	}
	undo, err := r.ops.UndoTaskRun(ctx, run.ID, nil, false)
	if err != nil || len(undo.Steps) != plan.Changes || len(undo.Stays) != 0 {
		t.Errorf("undo of %d changes: %v %+v, what stays: %+v", plan.Changes, err, undo.Steps, undo.Stays)
	}
}

// A helpdesk that an earlier version added through the generic http connector becomes one the
// integration knows, and keeps its id, name and choices.
func TestDemoConvertsAnEarlierHelpdesk(t *testing.T) {
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := startPlainDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, nil, func(string) {}); err != nil {
		t.Fatal(err)
	}
	cancel()
	data, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := &data.Connections[data.Find("helpdesk")]
	c.Demo, c.Name, c.Index = "", "demo-api", &local.IndexSettings{Limit: 500}
	id := c.ID
	if err := store.Save(data); err != nil {
		t.Fatal(err)
	}

	r := newDemoRig(t, env, nil)
	if data, err = r.data(); err != nil {
		t.Fatal(err)
	}
	i := data.Find("demo-api")
	if i < 0 || data.Find("helpdesk") >= 0 {
		t.Fatalf("connections: %v", demoNames(data))
	}
	got := data.Connections[i]
	if got.ID != id || got.Connector != "zendesk" || got.Demo != "helpdesk" || got.Config["auth_type"] != nil || got.Index == nil || got.Index.Limit != 500 {
		t.Fatalf("converted: %+v", got)
	}
	want(t, "tickets", r.read("demo-api:list_tickets", nil), "Laptop will not start")
}

// The model gets a help article as written, with names hidden, and a ticket's text not at all.
func TestDemoSendsArticlesAndHoldsBackTickets(t *testing.T) {
	r := exampleOrg(t)
	if code, _, errOut := invoke(t, r.env, "settings", "masking", "--exception", "body=record@helpdesk", "--exception", "title=record@helpdesk", "--exception", "snippet=record@helpdesk"); code != 0 {
		t.Fatal(errOut)
	}
	session := func(tool string, input map[string]any) string {
		t.Helper()
		call, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call",
			"params": map[string]any{"name": "read_helpdesk__" + tool, "arguments": map[string]any{"input": input}}})
		withStdin(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`+"\n"+string(call)+"\n")
		code, out, errOut := invoke(t, r.env, "mcp", "--tools", "all")
		if code != 0 {
			t.Fatalf("mcp: %d %s", code, errOut)
		}
		return out
	}
	want(t, "article", session("get_article", map[string]any{"article_id": 1}), "Sign-in codes are sent to the alternative email on your account")
	want(t, "articles", session("search_articles", map[string]any{"text": "vpn"}), "Connect to the VPN", "Install the VPN app")
	for _, id := range []string{"1", "6"} {
		out := session("get_ticket", map[string]any{"ticket_id": id})
		for _, hidden := range []string{"Mei", "Tomas", "Lena", "example.org", "Chief Executive"} {
			if strings.Contains(out, hidden) {
				t.Errorf("ticket %s was sent with %q: %s", id, hidden, out)
			}
		}
	}
}

// checkStep previews a task as the app does, in language lang.
func (r *demoRig) checkStep(lang, task string, inputs map[string]any) client.TaskPlan {
	r.t.Helper()
	p, err := r.ops.PreviewTask(i18n.WithLang(context.Background(), lang), task, client.TaskRequest{Inputs: inputs})
	if err != nil {
		r.t.Fatal(task, err)
	}
	return p
}

// ids are the ids in the index that have a name, as whole words.
func (r *demoRig) ids() []*regexp.Regexp {
	r.t.Helper()
	st, err := openIndex(r.ops.directory)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []*regexp.Regexp
	add := func(id, name string) {
		// A one- or two-digit id also is a number of something.
		if name != "" && name != id && len(id) > 2 {
			out = append(out, regexp.MustCompile(`(^|[^\pL\pN_-])`+regexp.QuoteMeta(id)+`($|[^\pL\pN_-])`))
		}
	}
	for conn := range st.Stamps() {
		snap, err := st.Load(conn)
		if err != nil {
			r.t.Fatal(err)
		}
		for _, a := range snap.Accounts {
			add(a.ID, a.Name)
		}
		for _, g := range snap.Groups {
			add(g.ID, g.Name)
		}
		for _, rec := range snap.Records {
			// An order's or a ticket's number is what people call it.
			if !strings.Contains(rec.Title, rec.ID) {
				add(rec.ID, rec.Title)
			}
		}
	}
	return out
}

func TestACheckStepNamesWhatItChangesAndCountsOnlyThat(t *testing.T) {
	r := exampleOrg(t)
	ids := r.ids()
	noID := func(what, text string) {
		t.Helper()
		for _, id := range ids {
			if id.MatchString(text) {
				t.Errorf("%s shows an id (%s): %q", what, id, text)
				return
			}
		}
	}
	for _, c := range []struct {
		task   string
		inputs map[string]any
		en, ro []string
	}{
		{"recipe:someone_leaving", map[string]any{"person": "felix.novak@example.org", "successor": "priya.nair@example.org"},
			[]string{"Deactivate Felix Novak’s account", "Take back Sales laptop 3", "Stop Felix Novak from signing in",
				"Suspend Felix Novak’s account", "Turn off Felix Novak’s account", "Remove Felix Novak from sales"},
			[]string{"Dezactivează contul lui Felix Novak", "Primește înapoi Sales laptop 3", "Blochează autentificarea lui Felix Novak",
				"Suspendă contul lui Felix Novak", "Oprește contul lui Felix Novak", "Scoate Felix Novak din sales"}},
		{"recipe:someone_leaving", map[string]any{"person": "mei.chen@example.org", "successor": "hana.sato@example.org"},
			[]string{"Assign 2 tickets to Hana Sato", "Change Mei Chen’s role to Subscriber", "Take back Engineering screen 1"},
			[]string{"Atribuie 2 tichete lui Hana Sato", "Schimbă rolul lui Mei Chen în Abonat", "Primește înapoi Engineering screen 1"}},
		{"recipe:someone_joining", map[string]any{"first_name": "Ana", "last_name": "Pop", "login": "ana.pop", "email": "ana.pop@example.org",
			"colleague": "felix.novak@example.org"},
			[]string{"Make an account for Ana Pop", "Add Ana Pop to the team Example Org", "Add Ana Pop to the channel Sales", "Add Ana Pop to sales"},
			[]string{"Face un cont pentru Ana Pop", "Adaugă Ana Pop în echipa Example Org", "Adaugă Ana Pop în canalul Sales", "Adaugă Ana Pop în sales"}},
		{"task:devices:hand_out_laptop", map[string]any{"device": "LAP-0013", "person": "jonas.berg@example.org"},
			[]string{"Give Spare laptop 1 to Jonas Berg"}, []string{"Predă Spare laptop 1 lui Jonas Berg"}},
		{"task:staff-directory:unlock", map[string]any{"person": "priya.nair@example.org"},
			[]string{"Unlock Priya Nair’s account"}, []string{"Deblochează contul lui Priya Nair"}},
		{"recipe:refund_order", map[string]any{"order": "1038"},
			[]string{"Send money back for order #1038 (Lucas Moreau): 36.90 EUR"},
			[]string{"Trimite banii înapoi pentru comanda #1038 (Lucas Moreau): 36.90 EUR"}},
	} {
		for lang, want := range map[string][]string{"en": c.en, "ro": c.ro} {
			p := r.checkStep(lang, c.task, c.inputs)
			var said []string
			n := 0
			for _, sys := range p.Systems {
				for _, st := range sys.Steps {
					if !st.Changes || !st.On || st.Skipped || sys.LeftOut != "" || sys.Off {
						continue
					}
					if st.Later {
						n += max(1, len(st.Does))
						said = append(said, st.Does...)
						continue
					}
					for _, it := range st.Items {
						differs := false
						for _, row := range it.Preview.Rows {
							differs = differs || !row.HasBefore || row.Before != row.After
							noID(lang+" "+sys.System+" "+row.Field, row.Before)
							noID(lang+" "+sys.System+" "+row.Field, row.After)
						}
						if it.Same {
							continue
						}
						n++
						if !differs && len(it.Preview.Rows) > 0 {
							t.Errorf("%s: %q is counted and changes nothing", sys.System, it.Preview.Does)
						}
						said = append(said, it.Preview.Does)
						noID(lang+" "+sys.System, it.Preview.Target)
					}
				}
			}
			if p.Changes != n || n == 0 {
				t.Errorf("%s: %d changes counted, %d shown", c.task, p.Changes, n)
			}
			all := strings.Join(said, "\n")
			for _, s := range said {
				if s == "" {
					t.Errorf("%s: a change says nothing", c.task)
				}
				noID(lang, s)
			}
			for _, w := range want {
				if !strings.Contains(all, w) {
					t.Errorf("%s in %s does not say %q:\n%s", c.task, lang, w, all)
				}
			}
		}
	}
}

func TestJoiningCheckShowsWhenPasswordsAreMade(t *testing.T) {
	r := exampleOrg(t)
	inputs := map[string]any{"first_name": "Ana", "last_name": "Pop"}
	for _, lang := range []string{"en", "ro"} {
		p := r.checkStep(lang, joiningTask, inputs)
		want := tasks.MadeMarker
		if lang == "ro" {
			want = "(se generează la rulare)"
		}
		shown := map[string]bool{}
		roles := map[string]string{}
		for _, sys := range p.Systems {
			for _, step := range sys.Steps {
				for _, item := range step.Items {
					if item.Preview == nil {
						continue
					}
					for _, row := range item.Preview.Rows {
						if lang == "ro" && row.After == tasks.MadeMarker {
							t.Errorf("%s shows the English password marker", sys.System)
						}
						if row.Field == "Rol" {
							roles[sys.System] = row.After
						}
						if row.After == want {
							shown[sys.System] = true
						}
					}
				}
			}
		}
		if lang == "ro" && (roles["helpdesk"] != "Utilizator final" || roles["website-admin"] != "Abonat") {
			t.Errorf("roles on the Romanian check: %v", roles)
		}
		for _, system := range []string{"chat", "devices"} {
			if !shown[system] {
				t.Errorf("%s check for %s does not show %q", lang, system, want)
			}
		}
	}
}

func TestUndoingALeaverNamesThem(t *testing.T) {
	r := exampleOrg(t)
	ctx := context.Background()
	p := r.checkStep("en", "recipe:someone_leaving", map[string]any{"person": "felix.novak@example.org", "successor": "priya.nair@example.org"})
	run, err := r.ops.RunTask(ctx, p.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, r.ops, run.ID); run.State != tasks.RunDone {
		t.Fatalf("run: %+v", run)
	}
	undo, err := r.ops.UndoTaskRun(ctx, run.ID, nil, true)
	if err != nil || len(undo.Steps) == 0 {
		t.Fatalf("undo: %v %+v", err, undo)
	}
	ids := r.ids()
	for _, s := range undo.Steps {
		if s.Preview == nil {
			t.Errorf("%s says nothing: %s", s.ID, s.Message)
			continue
		}
		for _, id := range ids {
			if id.MatchString(s.Preview.Does) {
				t.Errorf("%s shows an id: %q", s.ID, s.Preview.Does)
			}
		}
	}
}

func TestAPartThatIsAlreadySoIsNotCountedSentOrUndone(t *testing.T) {
	r := exampleOrg(t)
	ctx := context.Background()
	leaving := map[string]any{"person": "felix.novak@example.org"}
	before := r.checkStep("en", "recipe:someone_leaving", leaving).Changes
	r.run("action:staff-directory:disable", "dn=uid=felix.novak,"+demo.PeopleDN)
	p := r.checkStep("en", "recipe:someone_leaving", leaving)
	if p.Changes != before-1 {
		t.Fatalf("%d changes before, %d with the account off already", before, p.Changes)
	}
	run, err := r.ops.RunTask(ctx, p.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, r.ops, run.ID); run.State != tasks.RunDone {
		t.Fatalf("run: %+v", run)
	}
	r.mu.Lock()
	sent := strings.Count(r.log.String(), "set pwdAccountLockedTime")
	r.mu.Unlock()
	if sent != 1 {
		t.Errorf("the account was turned off %d times", sent)
	}
	undo, err := r.ops.UndoTaskRun(ctx, run.ID, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range undo.Steps {
		if s.ID == "staff-directory/off" {
			t.Error("undo would turn on an account the task did not turn off")
		}
	}
}

func TestAnApprovalOfATaskSaysOnlyWhatRuns(t *testing.T) {
	r := exampleOrg(t)
	r.env["INCENTRU_APPROVE_CHANGES"] = "true"
	ai := approvalRigFor(t, r.env, func() string { return "" }).mcp()
	id := held(t, ai.call("run_task", map[string]any{"task": "recipe:someone_leaving", "inputs": map[string]any{"person": "felix.novak@example.org"}}))
	d, err := r.ops.Approval(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, s := range d.Steps {
		said = append(said, s.Summary)
	}
	all := strings.Join(said, "\n")
	if !strings.Contains(all, "Remove Felix Novak from sales (staff-directory)") {
		t.Errorf("the group is not named:\n%s", all)
	}
	if !strings.Contains(all, "Stop Felix Novak from signing in (devices)") || strings.Contains(all, "in in") {
		t.Errorf("the system is not shown beside the action:\n%s", all)
	}
	// Felix Novak has no account on the website, so nothing is done there.
	if strings.Contains(all, "editing rights") {
		t.Errorf("a system that is left out is listed:\n%s", all)
	}
	if want := r.checkStep("en", "recipe:someone_leaving", map[string]any{"person": "felix.novak@example.org"}).Changes; len(said) != want {
		t.Errorf("%d steps shown for %d changes:\n%s", len(said), want, all)
	}
}

// With everything hidden, a request keeps placeholders for the values and its own words whole. The
// person reads the real values in every text of it.
func TestARequestHidesValuesAndNotTheWordsAroundThem(t *testing.T) {
	r := exampleOrg(t)
	r.env["INCENTRU_APPROVE_CHANGES"] = "true"
	ai := approvalRigFor(t, r.env, func() string { return "" }).mcp()
	for _, person := range []string{"felix.novak", "priya.nair", "mei.chen"} {
		a := ai.call("read_staff-directory__search", map[string]any{"input": map[string]any{"filter": "(uid=" + person + ")"}})
		if a.isErr || !strings.Contains(a.text, "inetOrgPerson") || strings.Contains(a.text, "Novak") {
			t.Fatalf("entry: %s", a.text)
		}
	}
	id := held(t, ai.call("run_task", map[string]any{"task": "recipe:someone_leaving", "inputs": map[string]any{"person": "felix.novak@example.org"}}))
	store, _, err := r.ops.approvals()
	if err != nil {
		t.Fatal(err)
	}
	changes, err := store.List()
	if err != nil || len(changes) != 1 {
		t.Fatalf("kept: %v %+v", err, changes)
	}
	b, _ := json.Marshal(changes[0].Steps)
	kept := string(b)
	if !strings.Contains(kept, "laptop 3") || strings.Contains(kept, "Felix Novak") || regexp.MustCompile(`\pL\[[a-z]+ \d+\]|\[[a-z]+ \d+\]\pL`).MatchString(kept) {
		t.Errorf("kept steps: %s", kept)
	}
	d, err := r.ops.Approval(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(struct{ Steps, Preview any }{d.Steps, d.Preview})
	if tokens := masking.Tokens(string(b)); len(tokens) != 0 {
		t.Errorf("the person sees %v in %s", tokens, b)
	}
	if strings.Join(d.Names, "|") != "Felix Novak|Sales laptop 3" {
		t.Errorf("under the title: %q", d.Names)
	}
}

func TestAPartThatIsNoLongerSoWhenTheTaskRunsIsMade(t *testing.T) {
	r := exampleOrg(t)
	dn := "dn=uid=felix.novak," + demo.PeopleDN
	r.run("action:staff-directory:disable", dn)
	p := r.checkStep("en", "recipe:someone_leaving", map[string]any{"person": "felix.novak@example.org"})
	r.run("action:staff-directory:enable", dn)
	run, err := r.ops.RunTask(context.Background(), p.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, r.ops, run.ID); run.State != tasks.RunDone {
		t.Fatalf("run: %+v", run)
	}
	r.mu.Lock()
	sent := strings.Count(r.log.String(), "set pwdAccountLockedTime")
	r.mu.Unlock()
	if sent != 2 {
		t.Errorf("the account was turned off %d times, want once before the task and once by it", sent)
	}
}
