// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Way is a way of doing a job.
type Way string

const (
	Direct   Way = "direct"    // the AI tool calls the systems' APIs and reads the JSON
	Script   Way = "script"    // the AI tool writes a script and reads its short output
	AllTools Way = "all"       // through incentru, every tool definition loaded
	OnDemand Way = "on-demand" // through incentru, an AI tool that loads definitions when needed
	// The AI tool writes the job as steps once, and incentru runs it from then on.
	WriteAll   Way = "write"
	WriteAsked Way = "write-on-demand"
	Alone      Way = "alone" // incentru without AI
)

var ways = []Way{Direct, Script, AllTools, OnDemand, WriteAll, WriteAsked, Alone}

// daysOfChecks is how many times the daily check is repeated.
const daysOfChecks = 30

// Result is one job done one way.
type Result struct {
	Job     string  `json:"job"`
	Way     Way     `json:"way"`
	Session Session `json:"session"`
	// Times is how often the session is repeated: the count is multiplied, not measured again.
	Times int   `json:"times"`
	Count Count `json:"count"`
	// NotRun says that this way was not run, so there is nothing to report.
	NotRun bool `json:"not_run,omitempty"`
}

// job is a job and how to do it: each function does it on the demo, checks that it was done, and
// returns the session a model would have had. A nil alone means the benchmark can't run it.
type job struct {
	key, title string
	changes    bool // it changes the systems, so every way needs a fresh demo
	times      int
	direct     func(*Demo) (Session, error)
	script     func(*Demo) (Session, error)
	incentru   func(*Demo) (Session, []Tool, error)
	write      func(*Demo) (Session, []Tool, error) // nil for a job that is not written
	alone      func(*Demo) error
}

var jobs = []job{
	{key: "find", title: "Find a person and their tickets", times: 1,
		direct: findDirect, script: findScript, incentru: findIncentru},
	{key: "spam", title: "Remove spam sign-ups", times: 1, changes: true,
		direct: spamDirect, script: spamScript, incentru: spamIncentru, write: spamWritten, alone: spamAlone},
	{key: "report", title: "Weekly report", times: 1,
		direct: reportDirect, script: reportScript, incentru: reportIncentru, write: reportWritten, alone: reportAlone},
	{key: "leaving", title: "Someone is leaving", times: 1, changes: true,
		direct: leavingDirect, script: leavingScript, incentru: leavingIncentru, alone: leavingAlone},
	{key: "daily", title: "A daily check, 30 days", times: daysOfChecks,
		direct: dailyDirect, script: dailyScript, incentru: dailyIncentru, alone: dailyAlone},
}

// notes are what a model needs to know to reach the systems without incentru, as someone would keep
// them in the AI tool's rules file. WordPress, WooCommerce, Zendesk and LDAP are widely known, so none of
// their APIs is described.
const notes = `Example Org's systems. Addresses and sign-ins are in the environment; never print them.
- Staff directory (OpenLDAP): ldapsearch -x -LLL -H "$LDAP_URI" -D "$LDAP_BIND_DN" -w "$LDAP_PASSWORD" -b dc=example,dc=org. People are inetOrgPerson under ou=people, groups are groupOfNames under ou=groups.
- Website (WordPress REST API): curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/..."
- Shop (WooCommerce REST API): curl -s -u "$SHOP_LOGIN" "$SITE/wp-json/wc/v3/..."
- Helpdesk (Zendesk API): curl -s -u "$HELPDESK_LOGIN" "$HELPDESK/api/v2/..."
`

//go:embed scripts
var scripts embed.FS

// script is the text of a script as the model writes it, without this repository's licence lines.
func script(name string) string {
	b, err := scripts.ReadFile("scripts/" + name)
	if err != nil {
		panic(err)
	}
	_, body, _ := strings.Cut(string(b), "\n\n")
	return strings.TrimSpace(body)
}

// measure does every job every way on systems of the size given.
func measure(ctx context.Context, bin, work, size, tools string) ([]Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := map[string]Result{}
	var mu sync.Mutex
	keep := func(j job, w Way, s Session, times int) {
		mu.Lock()
		defer mu.Unlock()
		results[j.key+"/"+string(w)] = Result{Job: j.key, Way: w, Session: s, Times: times, Count: s.Count().times(times)}
	}
	steps := func(j job) []func(*Demo) error {
		out := []func(*Demo) error{
			func(d *Demo) error {
				s, err := j.direct(d)
				keep(j, Direct, s, j.times)
				return err
			},
			func(d *Demo) error {
				s, err := j.script(d)
				keep(j, Script, s, 1) // written once; it then runs without the model
				return err
			},
			func(d *Demo) error {
				s, tools, err := j.incentru(d)
				keep(j, AllTools, s, j.times)
				keep(j, OnDemand, onDemand(s, tools), j.times)
				return err
			},
		}
		if j.write != nil {
			out = append(out, func(d *Demo) error {
				s, tools, err := j.write(d)
				keep(j, WriteAll, s, 1) // written once; incentru then runs it without the model
				keep(j, WriteAsked, onDemand(s, tools), 1)
				return err
			})
		}
		if j.alone != nil {
			out = append(out, func(d *Demo) error {
				keep(j, Alone, Session{}, 0)
				return j.alone(d)
			})
		}
		return out
	}
	// Jobs that only read share one demo; every way of a job that changes something gets its own.
	groups := [][]func(*Demo) error{nil}
	for _, j := range jobs {
		for _, f := range steps(j) {
			f := func(d *Demo) error {
				if err := f(d); err != nil {
					return fmt.Errorf("%s: %w", j.key, err)
				}
				return nil
			}
			if j.changes {
				groups = append(groups, []func(*Demo) error{f})
			} else {
				groups[0] = append(groups[0], f)
			}
		}
	}
	errs := make(chan error, len(groups))
	slots := make(chan bool, 4)
	for _, g := range groups {
		go func() {
			slots <- true
			defer func() { <-slots }()
			d, err := startDemo(ctx, bin, work, size)
			if err != nil {
				errs <- err
				return
			}
			defer d.stop()
			d.tools = tools
			for _, f := range g {
				if err := f(d); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	var failed error
	for range groups {
		if err := <-errs; err != nil && failed == nil {
			failed = err
			cancel()
		}
	}
	if failed != nil {
		return nil, failed
	}
	var out []Result
	for _, j := range jobs {
		for _, w := range ways {
			r, ok := results[j.key+"/"+string(w)]
			if !ok {
				r = Result{Job: j.key, Way: w, NotRun: true}
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// recorder writes a session down while it is carried out.
type recorder struct {
	Session
	demo   *Demo
	client *Client
	err    error
}

type toolCall struct {
	tool string // a label, for a shell command
	args map[string]any
}

func command(label, text string) toolCall { return toolCall{label, map[string]any{"command": text}} }

// turn makes the calls given, which the model asks for in one go, and returns their results.
func (r *recorder) turn(calls ...toolCall) []Piece {
	var t Turn
	for _, c := range calls {
		if r.err != nil {
			return make([]Piece, len(calls))
		}
		var written, read Piece
		if r.client != nil {
			written, read, r.err = r.client.call(c.tool, c.args)
		} else {
			written, read, r.err = r.demo.shellCall(c.tool, c.args["command"].(string))
		}
		t.Written, t.Read = append(t.Written, written), append(t.Read, read)
	}
	r.Turns = append(r.Turns, t)
	return t.Read
}

// change makes calls that change something: incentru holds them, the model gives the user the
// links, the user approves, and the model makes the same calls again.
func (r *recorder) change(calls ...toolCall) []Piece {
	held := r.turn(calls...)
	if r.err != nil {
		return held
	}
	message, answer, err := r.client.approve(held)
	if err != nil {
		r.err = err
		return held
	}
	r.Turns = append(r.Turns, Turn{Written: []Piece{message}, Read: []Piece{answer}})
	return r.turn(calls...)
}

func (r *recorder) check(ok bool, format string, a ...any) {
	if r.err == nil && !ok {
		r.err = fmt.Errorf(format, a...)
	}
}

func withShell(d *Demo) *recorder {
	return &recorder{demo: d, Session: Session{Start: []Piece{{Notes, "notes about the systems", notes}}}}
}

// withIncentru starts a session through incentru.
func withIncentru(d *Demo) (*recorder, func(), error) {
	c, err := d.connect()
	if err != nil {
		return nil, nil, err
	}
	r := &recorder{demo: d, client: c, Session: Session{Start: []Piece{
		{Notes, "server instructions", c.Instructions},
		{Definitions, "tool definitions", definitions(c.Tools, func(string) bool { return true })}}}}
	return r, c.close, nil
}

// first is a session's first turn through incentru. Its instructions ask the model to call
// connections first; a model does that in the same turn as the first reads that don't depend on it.
func (r *recorder) first(calls ...toolCall) []Piece {
	return r.turn(append([]toolCall{{"connections", map[string]any{}}}, calls...)...)[1:]
}

// action is an action of a connection, with what the call gives it besides the connection's name.
type action struct {
	conn, key string
	changes   bool
	args      map[string]any
}

// short says whether incentru lists its general tools in place of a tool for each action.
func (r *recorder) short() bool {
	return slices.ContainsFunc(r.client.Tools, func(t Tool) bool { return t.Name == "read_action" })
}

// learn asks what input the actions take, as a model does before it first uses them; with a tool
// for each action, their definitions have said it already.
func (r *recorder) learn(actions ...action) {
	if !r.short() {
		return
	}
	var conns []string
	keys := map[string][]string{}
	for _, a := range actions {
		if keys[a.conn] == nil {
			conns = append(conns, a.conn)
		}
		keys[a.conn] = append(keys[a.conn], a.key)
	}
	var calls []toolCall
	for _, c := range conns {
		calls = append(calls, toolCall{"read_action_help", map[string]any{"connection": c, "actions": keys[c]}})
	}
	r.turn(calls...)
}

// calls are the calls that run the actions.
func (r *recorder) calls(actions ...action) []toolCall {
	var out []toolCall
	for _, a := range actions {
		args := maps.Clone(a.args)
		if args == nil {
			args = map[string]any{}
		}
		name := a.conn + "__" + a.key
		switch {
		case r.short():
			args["connection"], args["action"] = a.conn, a.key
			name = "read_action"
			if a.changes {
				name = "run_action"
			}
		case !a.changes:
			name = "read_" + name
		}
		out = append(out, toolCall{name, args})
	}
	return out
}

// onDemand is the session s in an AI tool that gives the model only the tools' names, and their
// definitions when it asks for them. One request loads all the job needs.
func onDemand(s Session, tools []Tool) Session {
	used := map[string]bool{}
	for _, t := range s.Turns {
		for _, w := range t.Written {
			if w.Kind == Calls {
				used[w.Label] = true
			}
		}
	}
	var names, load []string
	for _, t := range tools {
		names = append(names, "mcp__incentru__"+t.Name)
		if used[t.Name] {
			load = append(load, "mcp__incentru__"+t.Name)
		}
	}
	out := Session{Start: []Piece{s.Start[0], {Definitions, "tool names", strings.Join(names, "\n")}}}
	out.Turns = append([]Turn{{
		Written: []Piece{{Calls, "load definitions", callText("load_tools", map[string]any{"names": load})}},
		Read: []Piece{{Definitions, "definitions of the tools used",
			definitions(tools, func(n string) bool { return used[n] })}},
	}}, s.Turns...)
	return out
}

const (
	leaver      = "Mei Chen"
	leaverUID   = "mei.chen"
	leaverEmail = "mei.chen@example.org"
	ldapLogin   = `ldapsearch -x -LLL -H "$LDAP_URI" -D "$LDAP_BIND_DN" -w "$LDAP_PASSWORD" -b dc=example,dc=org `
)

// Find Mei Chen's account and list her tickets.

// ticketLine is a ticket as the shell commands print it.
var ticketLine = regexp.MustCompile(`(?m)^\d+ [a-z]+ \d{4}-`)

func findDirect(d *Demo) (Session, error) {
	r := withShell(d)
	found := r.turn(command("directory", ldapLogin+`'(cn=`+leaver+`)' uid mail`))
	r.check(strings.Contains(found[0].Text, "mail: "+leaverEmail), "the person was not found")
	tickets := r.turn(command("helpdesk", `curl -s -G -u "$HELPDESK_LOGIN" "$HELPDESK/api/v2/search" --data-urlencode "query=type:ticket requester:`+leaverEmail+`" | jq -r '.results[] | "\(.id) \(.status) \(.created_at) \(.subject)"'`))
	r.checkTickets(len(ticketLine.FindAllString(tickets[0].Text, -1)))
	return r.Session, r.err
}

func findScript(d *Demo) (Session, error) {
	r := withShell(d)
	out := r.turn(command("script", script("find_person.sh")))
	r.check(strings.Contains(out[0].Text, "mail: "+leaverEmail), "the person was not found")
	r.checkTickets(len(ticketLine.FindAllString(out[0].Text, -1)))
	return r.Session, r.err
}

func findIncentru(d *Demo) (Session, []Tool, error) {
	r, done, err := withIncentru(d)
	if err != nil {
		return Session{}, nil, err
	}
	defer done()
	person := r.findPerson()
	list := action{conn: "helpdesk", key: "search_tickets", args: input(map[string]any{"text": "requester:" + person})}
	r.learn(list)
	tickets := r.turn(r.calls(list)...)
	r.checkTickets(countOf(tickets[0].Text))
	return r.Session, r.client.Tools, r.err
}

// countOf is the count an action's result gives, or -1.
func countOf(text string) int {
	m := regexp.MustCompile(`"count":(\d+)`).FindStringSubmatch(text)
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// checkTickets checks the number of the person's tickets against the helpdesk's whole list, read
// through its other API, which takes the same key.
func (r *recorder) checkTickets(got int) {
	if r.err != nil {
		return
	}
	want, err := r.demo.shell(`curl -s -H "X-API-Key: ${HELPDESK_LOGIN#*:}" "$HELPDESK/tickets" | jq '[.tickets[] | select(.requester_email == "` + leaverEmail + `")] | length'`)
	if err != nil {
		r.err = err
		return
	}
	r.check(strconv.Itoa(got) == strings.TrimSpace(want), "%d tickets found, the helpdesk has %s", got, want)
}

// findPerson looks the person up and returns the placeholder for their email address.
func (r *recorder) findPerson() string {
	return emailIn(r.first(toolCall{"find", map[string]any{"query": leaver}})[0].Text)
}

var emailPlaceholder = regexp.MustCompile(`\[email \d+\]`)

func emailIn(text string) string { return emailPlaceholder.FindString(text) }

func input(in map[string]any) map[string]any { return map[string]any{"input": in} }

// Remove the spam accounts among the last 30 days' sign-ups, and leave the genuine ones.

type signUp struct {
	ID         int    `json:"id"`
	Username   string `json:"username"`
	Registered string `json:"registered_date"`
}

func (d *Demo) subscribers() ([]signUp, error) {
	out, err := d.shell(`curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users?context=edit&roles=subscriber&per_page=100&_fields=id,username,registered_date"`)
	if err != nil {
		return nil, err
	}
	var list []signUp
	return list, json.Unmarshal([]byte(out), &list)
}

// spam says whether an account is one of the demo's spam sign-ups, as anyone reading the username
// sees at once.
func (u signUp) spam() bool {
	return strings.ContainsAny(u.Username, "0123456789") || strings.HasPrefix(u.Username, "seo-")
}

func spamIDs(list []signUp) string {
	var ids []string
	for _, u := range list {
		if u.spam() {
			ids = append(ids, strconv.Itoa(u.ID))
		}
	}
	return strings.Join(ids, " ")
}

// checkSpam checks that every genuine account is still there and that at most missed spam accounts are.
func checkSpam(d *Demo, before []signUp, missed int) error {
	after, err := d.subscribers()
	if err != nil {
		return err
	}
	genuine, spam := 0, 0
	for _, u := range before {
		if !u.spam() {
			genuine++
		}
	}
	for _, u := range after {
		if u.spam() {
			spam++
		} else {
			genuine--
		}
	}
	if genuine != 0 || spam != missed {
		return fmt.Errorf("%d genuine accounts are gone and %d spam accounts are left, want 0 and %d", genuine, spam, missed)
	}
	return nil
}

const deleteUsers = `for id in %s; do curl -s -X DELETE -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users/$id?force=true&reassign=1&_fields=deleted"; done`

func spamDirect(d *Demo) (Session, error) {
	return spamShell(d, command("sign-ups", `curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users?context=edit&roles=subscriber&orderby=registered_date&order=desc&per_page=100&_fields=id,username,email,registered_date"`))
}

func spamScript(d *Demo) (Session, error) {
	return spamShell(d, command("script", script("list_sign_ups.sh")))
}

func spamShell(d *Demo, list toolCall) (Session, error) {
	before, err := d.subscribers()
	if err != nil {
		return Session{}, err
	}
	r := withShell(d)
	r.turn(list)
	remove := deleteUsers
	if list.tool == "script" {
		remove += " | grep -o true | wc -l"
	}
	r.turn(command("remove", fmt.Sprintf(remove, spamIDs(before))))
	if r.err == nil {
		r.err = checkSpam(d, before, 0)
	}
	return r.Session, r.err
}

// spamMissed is how many of the demo's spam accounts look like a person's in the facts "Hidden, with
// hints" gives, so the model has no reason to remove them.
const spamMissed = 1

func spamIncentru(d *Demo) (Session, []Tool, error) {
	before, err := d.subscribers()
	if err != nil {
		return Session{}, nil, err
	}
	// With plain placeholders a model can't tell spam from people, so the user has chosen
	// "Hidden, with hints" for sign-ups.
	if _, err := d.incentru("settings", "masking", "--exception", "username=hints@website-admin",
		"--exception", "email=hints@website-admin"); err != nil {
		return Session{}, nil, err
	}
	r, done, err := withIncentru(d)
	if err != nil {
		return Session{}, nil, err
	}
	defer done()
	r.first()
	list := action{conn: "website-admin", key: "find_users", args: input(map[string]any{"role": "subscriber", "max": 100})}
	list.args["fields"] = []string{"user_id", "registered", "username"}
	remove := action{conn: "website-admin", key: "remove_user", changes: true}
	r.learn(list, remove)
	listed, err := parseUsers(r.turn(r.calls(list)...)[0].Text)
	if err != nil && r.err == nil {
		r.err = err
	}
	if len(listed.rows) < listed.count { // a long list comes cut, and the model asks for the rest
		rest, err := parseRows(r.turn(toolCall{"read_more", map[string]any{"list": listed.list, "rows": 100}})[0].Text)
		if err != nil && r.err == nil {
			r.err = err
		}
		listed.rows = append(listed.rows, rest...)
	}
	r.check(len(listed.rows) == len(before), "the model got %d of %d sign-ups", len(listed.rows), len(before))
	since := time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339)
	var removals []map[string]any
	for _, u := range listed.rows {
		if u.Registered > since && u.Username.Looks != "word" {
			removals = append(removals, map[string]any{"user_id": u.UserID, "delete_their_content": true})
		}
	}
	remove.args = map[string]any{"inputs": removals, "why": "Spam sign-ups"}
	r.change(r.calls(remove)...)
	if r.err == nil {
		r.err = checkSpam(d, before, spamMissed)
	}
	return r.Session, r.client.Tools, r.err
}

// spamWritten has the model look at a few sign-ups, write the job that removes the spam among them,
// and run it once. A week later the same job runs again without a model.
func spamWritten(d *Demo) (Session, []Tool, error) {
	before, err := d.subscribers()
	if err != nil {
		return Session{}, nil, err
	}
	if _, err := d.incentru("settings", "masking", "--exception", "username=hints@website-admin",
		"--exception", "email=hints@website-admin"); err != nil {
		return Session{}, nil, err
	}
	r, done, err := withIncentru(d)
	if err != nil {
		return Session{}, nil, err
	}
	defer done()
	r.first()
	r.turn(toolCall{"tasks", map[string]any{"write": []string{"website-admin/find_users", "website-admin/remove_user"}}})
	look := action{conn: "website-admin", key: "find_users", args: input(map[string]any{"role": "subscriber", "max": 20})}
	look.args["fields"] = []string{"registered", "username"}
	r.turn(r.calls(look)...)
	id := r.write(`{"name":"Remove spam sign-ups","steps":[
{"key":"list","system":"website-admin","action":"find_users","input":{"role":{"always":"subscriber"},"max":{"always":1000}}},
{"key":"remove","system":"website-admin","action":"remove_user",
"each":{"step":"list","list":"users","where":[{"field":"registered","is":"newer_than_days","value":30},{"field":"username","is":"looks","value":["random","number","word and number"]}]},
"input":{"user_id":{"item":"user_id"},"delete_their_content":{"always":true}}}]}`, true)
	if r.err == nil {
		r.err = checkSpam(d, before, spamMissed)
	}
	if r.err != nil {
		return r.Session, r.client.Tools, r.err
	}

	// New sign-ups, spam and genuine.
	for _, name := range []string{"seo-boost-9001", "xk7qzp92", "cheap-watches-4417", "ioana.marin", "tom.baker"} {
		if _, err := d.shell(fmt.Sprintf(`curl -sf -X POST -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users" -H "Content-Type: application/json" -d '{"username":"%s","email":"%s@example.org","password":"not-a-real-one","roles":["subscriber"]}'`, name, name)); err != nil {
			return r.Session, r.client.Tools, err
		}
	}
	if before, err = d.subscribers(); err != nil {
		return r.Session, r.client.Tools, err
	}
	if _, err := d.runSaved(id); err != nil {
		return r.Session, r.client.Tools, err
	}
	return r.Session, r.client.Tools, checkSpam(d, before, spamMissed)
}

// write has the model send a job, and returns its id. A job that changes something waits: the user
// approves it, and the model runs it by its id.
func (r *recorder) write(job string, changes bool) string {
	var steps map[string]any
	if err := json.Unmarshal([]byte(job), &steps); err != nil {
		r.check(false, "the job: %v", err)
	}
	out := r.turn(toolCall{"run_task", map[string]any{"job": steps}})
	if r.err != nil {
		return ""
	}
	id := writtenID.FindString(out[0].Text)
	if changes {
		message, answer, err := r.client.approve(out)
		if r.err = err; err != nil {
			return ""
		}
		r.Turns = append(r.Turns, Turn{Written: []Piece{message}, Read: []Piece{answer}})
		r.turn(toolCall{"run_task", map[string]any{"task": id}})
	}
	r.check(id != "", "the answer does not name the job: %s", out[0].Text)
	return id
}

var writtenID = regexp.MustCompile(`written:[0-9a-f]{16}`)

// runSaved keeps the job with the id as the user's own task and runs it, without a model.
func (d *Demo) runSaved(id string) (string, error) {
	out, err := d.incentru("tasks", "save", id)
	if err != nil {
		return "", err
	}
	own := regexp.MustCompile(`own:[\w-]+`).FindString(out)
	return d.incentru("tasks", "run", own, "--yes")
}

type maskedUser struct {
	UserID     string `json:"user_id"`
	Registered string `json:"registered"`
	Username   struct {
		Looks string `json:"looks"`
	} `json:"username"`
}

type userList struct {
	count int
	list  string // the id to read the rest with, when the list was cut
	rows  []maskedUser
}

// parseUsers reads the answer of find_users, whose list is cut when it is long.
func parseUsers(text string) (userList, error) {
	var answer struct {
		Count int             `json:"count"`
		Users json.RawMessage `json:"users"`
	}
	if err := json.NewDecoder(strings.NewReader(text)).Decode(&answer); err != nil {
		return userList{}, err
	}
	out := userList{count: answer.Count}
	if json.Unmarshal(answer.Users, &out.rows) == nil {
		return out, nil
	}
	var cut struct {
		List string `json:"list"`
	}
	if err := json.Unmarshal(answer.Users, &cut); err != nil {
		return out, err
	}
	var err error
	out.list = cut.List
	out.rows, err = parseRows(string(answer.Users))
	return out, err
}

// parseRows reads the rows of a list that came cut, or of an answer of read_more.
func parseRows(text string) ([]maskedUser, error) {
	var cut struct {
		Rows []maskedUser `json:"rows"`
	}
	err := json.NewDecoder(strings.NewReader(text)).Decode(&cut)
	return cut.Rows, err
}

// spamAlone runs the task "Find spam accounts" once for each word a person sees in the list.
func spamAlone(d *Demo) error {
	before, err := d.subscribers()
	if err != nil {
		return err
	}
	var words []string
	for _, u := range before {
		if word := strings.TrimRight(u.Username, "-0123456789"); u.spam() && !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	for _, word := range words {
		if _, err := d.incentru("tasks", "run", "task:website-admin:spam_accounts", "--input", "contains="+word,
			"--step", "website-admin/remove=on", "--yes"); err != nil {
			return err
		}
	}
	return checkSpam(d, before, 0)
}

// Last week's figures compared with the week before.

type period struct{ from, to, beforeFrom, beforeTo string }

// lastWeek is the period last_7_days of incentru's report, and the one before it.
func lastWeek() period {
	day := func(ago int) string { return time.Now().UTC().AddDate(0, 0, -ago).Format(time.DateOnly) }
	return period{day(7), day(0), day(15), day(8)}
}

func (p period) fill(text string) string {
	return strings.NewReplacer("{from}", p.from, "{to}", p.to, "{before_from}", p.beforeFrom, "{before_to}", p.beforeTo).Replace(text)
}

// checkReport checks that the output has both weeks' sales as the shop gives them.
func checkReport(d *Demo, out string) error {
	want, err := d.shell(lastWeek().fill(`for r in "date_min={from}&date_max={to}" "date_min={before_from}&date_max={before_to}"; do curl -s -u "$SHOP_LOGIN" "$SITE/wp-json/wc/v3/reports/sales?$r" | jq -r '.[0].total_sales'; done`))
	if err != nil {
		return err
	}
	for _, sales := range strings.Fields(want) {
		if !strings.Contains(out, sales) {
			return fmt.Errorf("the report does not have the sales %s", sales)
		}
	}
	return nil
}

func reportDirect(d *Demo) (Session, error) {
	r, p := withShell(d), lastWeek()
	var calls []toolCall
	for _, dates := range [][2]string{{p.from, p.to}, {p.beforeFrom, p.beforeTo}} {
		calls = append(calls, command("sales", fmt.Sprintf(`curl -s -u "$SHOP_LOGIN" "$SITE/wp-json/wc/v3/reports/sales?date_min=%s&date_max=%s&_fields=total_sales,net_sales,total_orders,total_refunds"`, dates[0], dates[1])))
		for _, kind := range []string{"posts", "comments"} {
			calls = append(calls, command(kind, fmt.Sprintf(`curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/%s?after=%sT00:00:00&before=%sT23:59:59&per_page=100&_fields=id"`, kind, dates[0], dates[1])))
		}
	}
	calls = append(calls,
		command("best sellers", p.fill(`curl -s -u "$SHOP_LOGIN" "$SITE/wp-json/wc/v3/reports/top_sellers?date_min={from}&date_max={to}&_fields=name,quantity"`)),
		command("website", `curl -s -o /dev/null -w '%{http_code}' "$SITE"`))
	var all string
	for _, read := range r.turn(calls...) {
		all += read.Text
	}
	if r.err == nil {
		r.err = checkReport(d, all)
	}
	return r.Session, r.err
}

func reportScript(d *Demo) (Session, error) {
	r := withShell(d)
	out := r.turn(command("script", lastWeek().fill(script("weekly_report.sh"))))
	if r.err == nil {
		r.err = checkReport(d, out[0].Text)
	}
	return r.Session, r.err
}

func reportIncentru(d *Demo) (Session, []Tool, error) {
	r, done, err := withIncentru(d)
	if err != nil {
		return Session{}, nil, err
	}
	defer done()
	r.first(toolCall{"tasks", map[string]any{"search": "weekly report"}})
	out := r.turn(toolCall{"run_task", map[string]any{"task": "recipe:report", "inputs": map[string]any{"period": "last_7_days"}}})
	if r.err == nil {
		r.err = checkReport(d, out[0].Text)
	}
	return r.Session, r.client.Tools, r.err
}

// reportWritten has the model write the weekly report as a job and run it. The next week the same
// job runs without a model.
func reportWritten(d *Demo) (Session, []Tool, error) {
	r, done, err := withIncentru(d)
	if err != nil {
		return Session{}, nil, err
	}
	defer done()
	r.first()
	r.turn(toolCall{"tasks", map[string]any{"write": []string{"shop/sales_report", "website-admin/list_posts", "website-admin/list_comments", "website/status"}}})
	id := r.write(`{"name":"Weekly report","steps":[
{"key":"sales","system":"shop","action":"sales_report","input":{"from":{"days_ago":7},"to":{"days_ago":0}}},
{"key":"before","system":"shop","action":"sales_report","input":{"from":{"days_ago":15},"to":{"days_ago":8}}},
{"key":"posts","system":"website-admin","action":"list_posts","input":{"modified_after":{"days_ago":7}}},
{"key":"comments","system":"website-admin","action":"list_comments","input":{"status":{"always":"all"},"after":{"days_ago":7}}},
{"key":"site","system":"website","action":"status"}],
"results":{"sales":["total_sales","net_sales","orders","refunds","top_products"],"before":["total_sales","net_sales","orders","refunds"],"posts":["count"],"comments":["count"],"site":["sites.up"]}}`, false)
	if r.err != nil {
		return r.Session, r.client.Tools, r.err
	}
	last := r.Turns[len(r.Turns)-1].Read
	if err := checkReport(d, last[0].Text); err != nil {
		return r.Session, r.client.Tools, err
	}
	out, err := d.runSaved(id)
	if err != nil {
		return r.Session, r.client.Tools, err
	}
	return r.Session, r.client.Tools, checkReport(d, out)
}

func reportAlone(d *Demo) error {
	out, err := d.incentru("tasks", "run", "recipe:report", "--input", "period=last_7_days")
	if err != nil {
		return err
	}
	return checkReport(d, out)
}

// Mei Chen is leaving: lock her directory account, take her out of her groups and take away her
// editing rights on the website. Every way does it in the same two systems.
var leftSystems = []string{"staff-directory", "website-admin"}

func checkLeft(d *Demo) error {
	out, err := d.shell(ldapLogin + `'(uid=` + leaverUID + `)' pwdAccountLockedTime; ` +
		ldapLogin + `'(member=uid=` + leaverUID + `,ou=people,dc=example,dc=org)' cn; ` +
		`curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users?search=` + leaverEmail + `&_fields=roles"`)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "pwdAccountLockedTime: 000001010000Z") || strings.Contains(out, "ou=groups") ||
		!strings.Contains(out, `["subscriber"]`) {
		return fmt.Errorf("the person has not left everywhere: %s", out)
	}
	return nil
}

func leavingDirect(d *Demo) (Session, error) {
	r := withShell(d)
	r.turn(command("directory", ldapLogin+`'(cn=`+leaver+`)' uid mail`))
	found := r.turn(
		command("groups", ldapLogin+`'(member=uid=`+leaverUID+`,ou=people,dc=example,dc=org)' cn`),
		command("website account", `curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users?context=edit&search=`+leaverEmail+`&_fields=id,username,roles"`))
	id := regexp.MustCompile(`"id":(\d+)`).FindStringSubmatch(found[1].Text)
	r.check(id != nil && strings.Contains(found[0].Text, "cn: engineering"), "the person's group or account was not found")
	if r.err != nil {
		return r.Session, r.err
	}
	r.turn(
		command("lock and leave groups", `ldapmodify -x -H "$LDAP_URI" -D "$LDAP_BIND_DN" -w "$LDAP_PASSWORD" <<'END'
dn: uid=`+leaverUID+`,ou=people,dc=example,dc=org
changetype: modify
replace: pwdAccountLockedTime
pwdAccountLockedTime: 000001010000Z

dn: cn=engineering,ou=groups,dc=example,dc=org
changetype: modify
delete: member
member: uid=`+leaverUID+`,ou=people,dc=example,dc=org
END`),
		command("website role", `curl -s -u "$WP_LOGIN" -X POST -H 'Content-Type: application/json' -d '{"roles":["subscriber"]}' "$SITE/wp-json/wp/v2/users/`+id[1]+`?context=edit&_fields=id,username,roles"`))
	if r.err == nil {
		r.err = checkLeft(d)
	}
	return r.Session, r.err
}

func leavingScript(d *Demo) (Session, error) {
	r := withShell(d)
	r.turn(command("script", script("leaving.sh")))
	if r.err == nil {
		r.err = checkLeft(d)
	}
	return r.Session, r.err
}

func leavingIncentru(d *Demo) (Session, []Tool, error) {
	r, done, err := withIncentru(d)
	if err != nil {
		return Session{}, nil, err
	}
	defer done()
	found := r.first(toolCall{"tasks", map[string]any{"search": "leaving"}}, toolCall{"find", map[string]any{"query": leaver}})
	inputs := map[string]any{"person": emailIn(found[1].Text)}
	r.turn(toolCall{"run_task", map[string]any{"task": "recipe:someone_leaving", "inputs": inputs, "systems": leftSystems, "dry_run": true}})
	r.change(toolCall{"run_task", map[string]any{"task": "recipe:someone_leaving", "inputs": inputs, "systems": leftSystems}})
	if r.err == nil {
		r.err = checkLeft(d)
	}
	return r.Session, r.client.Tools, r.err
}

func leavingAlone(d *Demo) error {
	if _, err := d.incentru("tasks", "run", "recipe:someone_leaving", "--input", "person="+leaverUID,
		"--system", leftSystems[0], "--system", leftSystems[1], "--yes"); err != nil {
		return err
	}
	return checkLeft(d)
}

// Is the website up, is its certificate valid, how many paid orders wait to be shipped, and who are
// the administrators?

func dailyDirect(d *Demo) (Session, error) {
	r := withShell(d)
	out := r.turn(
		command("website", `curl -sv -o /dev/null "$SITE" 2>&1 | grep -E 'expire date|< HTTP'`),
		command("orders", `curl -s -u "$SHOP_LOGIN" "$SITE/wp-json/wc/v3/orders?status=processing&per_page=100&_fields=id"`),
		command("administrators", `curl -s -u "$WP_LOGIN" "$SITE/wp-json/wp/v2/users?context=edit&roles=administrator&per_page=100&_fields=username,registered_date"`))
	r.check(strings.Contains(out[0].Text, " 200") && strings.Contains(out[0].Text, "expire date"), "the website check failed: %s", out[0].Text)
	r.checkWaiting(strings.Count(out[1].Text, `"id"`))
	r.check(strings.Count(out[2].Text, `"username"`) == 1, "want one administrator: %s", out[2].Text)
	return r.Session, r.err
}

func dailyScript(d *Demo) (Session, error) {
	r := withShell(d)
	out := r.turn(command("script", script("daily_check.sh")))[0].Text
	r.check(strings.Contains(out, " 200") && strings.Contains(out, "expire date"), "the website check failed: %s", out)
	n := regexp.MustCompile(`not shipped: (\d+)`).FindStringSubmatch(out)
	r.check(n != nil, "no count of orders: %s", out)
	r.check(strings.Count(out, "administrator: ") == 1, "want one administrator: %s", out)
	if r.err == nil {
		count, _ := strconv.Atoi(n[1])
		r.checkWaiting(count)
	}
	return r.Session, r.err
}

func dailyIncentru(d *Demo) (Session, []Tool, error) {
	r, done, err := withIncentru(d)
	if err != nil {
		return Session{}, nil, err
	}
	defer done()
	r.first()
	checks := []action{{conn: "website", key: "status"}, {conn: "website", key: "certificate"}, {conn: "shop", key: "count_orders"},
		{conn: "website-admin", key: "find_users", args: input(map[string]any{"role": "administrator"})}}
	r.learn(checks...)
	out := r.turn(r.calls(checks...)...)
	r.check(strings.Contains(out[0].Text, `"up":true`) && strings.Contains(out[1].Text, `"days_left":`), "the website check failed")
	n := regexp.MustCompile(`"count":(\d+),"label":"Processing"`).FindStringSubmatch(out[2].Text)
	r.check(n != nil, "no count of orders: %s", out[2].Text)
	if r.err == nil {
		count, _ := strconv.Atoi(n[1])
		r.checkWaiting(count)
	}
	r.check(strings.Contains(out[3].Text, `"count":1,`), "want one administrator: %s", out[3].Text)
	return r.Session, r.client.Tools, r.err
}

// checkWaiting checks the number of paid orders not shipped yet against the shop's.
func (r *recorder) checkWaiting(got int) {
	if r.err != nil {
		return
	}
	want, err := r.demo.shell(`curl -s -u "$SHOP_LOGIN" "$SITE/wp-json/wc/v3/reports/orders/totals" | jq '.[] | select(.slug == "processing").total'`)
	if err != nil {
		r.err = err
		return
	}
	r.check(strconv.Itoa(got) == strings.TrimSpace(want), "%d orders wait, the shop says %s", got, want)
}

func dailyAlone(d *Demo) error {
	if _, err := d.incentru("routines", "on", "morning_check"); err != nil {
		return err
	}
	out, err := d.incentru("routines", "run", "morning-check")
	if err != nil {
		return err
	}
	if !strings.Contains(out, "run out soon") {
		return fmt.Errorf("the morning check did not notice the certificate: %s", out)
	}
	return nil
}
