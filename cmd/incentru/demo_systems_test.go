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

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/local"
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
	r.refresh()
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
	r.run("task:devices:hand_out_laptop", "device=113", "person=jonas.berg@example.org")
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

func TestDemoSomeoneIsLeavingEverywhere(t *testing.T) {
	r := exampleOrg(t)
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

// An undo says beforehand and afterwards what it can't take back, such as a laptop handed in.
func TestDemoUndoSaysWhatStays(t *testing.T) {
	r := exampleOrg(t)
	r.run("recipe:someone_leaving", "person=priya.nair@example.org")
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
		if len(undo.Stays) != 1 || undo.Stays[0].System != "devices" || undo.Stays[0].Title != "Take each one back" {
			t.Errorf("preview %v, what stays: %+v", preview, undo.Stays)
		}
		for _, s := range undo.Steps {
			if !s.OK || s.Title == "Take each one back" {
				t.Errorf("preview %v, a step: %+v", preview, s)
			}
		}
	}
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
	if !slices.Equal(on, []string{"chat", "devices", "helpdesk", demoDirectoryName, "website-admin"}) {
		t.Fatalf("systems: %v", on)
	}
	run, err := r.ops.RunTask(ctx, plan.ID, time.Time{})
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
	run, err := r.ops.RunTask(ctx, plan.ID, time.Time{})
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
