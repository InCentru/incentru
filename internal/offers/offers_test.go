// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
)

const deskModule = `{"key":"desk","name":"Desk","kind":"declarative","language":26,"version":"1.4.0","docs":"https://api.desk.dev/docs",
	"base_url":"conn.base_url + '/api'",
	"auth":[{"type":"header","header":"X-Key","value":"conn.api_key"}],
	"connection":{"fields":[{"key":"base_url","label":"Address"},{"key":"api_key","label":"Key","type":"password","secret":true}]},
	"actions":{"list":{"title":"List tickets","description":"List the tickets for support.","read_only":true,
		"requests":[{"name":"q","path":"'/tickets'"}],"output":"{'n': 1}"},
		"close":{"title":"Close a ticket","description":"Close it.","require":["ticket"],
		"requests":[{"name":"q","method":"POST","path":"'/tickets/' + seg(input.ticket) + '/close'"}],"undo":false}}}`

const (
	hold = `{"title":"Put a ticket on hold","description":"Puts a ticket on hold.",
 "input_schema":{"type":"object","properties":{"ticket_id":{"type":"integer","description":"The ticket's number.","default":7},
  "why":{"type":"string","title":"Reason","description":"Why it waits.","examples":["Waiting for the supplier"]}},"required":["ticket_id"]},"require":["ticket_id"],
 "requests":[{"name":"t","method":"PATCH","path":"'/tickets/' + seg(input.ticket_id)","json":"{'state': 'on hold', 'note': get(input, 'why', '')}"}],
 "output":"{'id': r.t.body.id, 'state': r.t.body.state, 'by': r.t.body.agent.name}",
 "output_schema":{"type":"object","properties":{"id":{"type":"integer"},"state":{"type":"string"},"by":{"type":"string"}}},
 "classes":{"id":"text","state":"text","by":"personal"},
 "preview":{"read":"own_state","input":"{'ticket_id': input.ticket_id}","rows":"[{'field': 'State', 'before': before.state, 'after': 'on hold'}]"},
 "undo":{"action":"own_resume","input":{"ticket_id":"input.ticket_id"}}}`
	resume = `{"title":"Resume a ticket","description":"Takes a ticket off hold.",
 "input_schema":{"type":"object","properties":{"ticket_id":{"type":"integer","title":"Ticket","description":"The ticket's number."}},"required":["ticket_id"]},"require":["ticket_id"],
 "requests":[{"name":"t","method":"PATCH","path":"'/tickets/' + seg(input.ticket_id)","json":"{'state': 'open'}"}],
 "output":"{'id': r.t.body.id}","output_schema":{"type":"object","properties":{"id":{"type":"integer"}}},"classes":{"id":"text"},"undo":false}`
	state = `{"title":"Read a ticket's state","description":"Says whether a ticket is open.","read_only":true,
 "input_schema":{"type":"object","properties":{"ticket_id":{"type":"integer","title":"Ticket","description":"The ticket's number."}},"required":["ticket_id"]},"require":["ticket_id"],
 "requests":[{"name":"t","path":"'/tickets/' + seg(input.ticket_id)"}],
 "output":"{'state': r.t.body.state}","output_schema":{"type":"object","properties":{"state":{"type":"string"}}},"classes":{"state":"text"}}`
)

func deskModules(key string) *contract.Module {
	if key != "desk" {
		return nil
	}
	m, err := contract.Parse([]byte(deskModule))
	if err != nil {
		panic(err)
	}
	return m
}

func kept(t *testing.T, raw string, run bool) Added {
	t.Helper()
	a, err := contract.ParseAction([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := Added{Raw: []byte(raw), Action: a}
	if run {
		num := connector.Form{Kind: connector.FormInt, Input: "ticket_id"}
		out.Run = &connector.RunForm{Input: map[string]connector.Form{"ticket_id": {Kind: connector.FormInt}},
			Answers: map[string][]connector.AnswerForm{"t": {{Status: 200, Body: connector.Form{Kind: connector.FormObject, Fields: map[string]connector.Form{
				"id": num, "state": {Kind: connector.FormText, Fixed: "on hold"},
				"agent": {Kind: connector.FormObject, Fields: map[string]connector.Form{"name": {Kind: connector.FormText}}}}}}}}}
	}
	return out
}

// offered offers hold, with the changes to its text made by change.
func offered(t *testing.T, said map[string]string, change ...string) *Offer {
	t.Helper()
	o, err := Action(deskFinder(), deskModules("desk"), "hold", map[string]Added{
		"hold": kept(t, strings.NewReplacer(change...).Replace(hold), true), "resume": kept(t, resume, false), "state": kept(t, state, true),
		"other": kept(t, state, true)}, said, deskModules)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func problems(o *Offer) string {
	var out []string
	for _, p := range o.Problems {
		out = append(out, p.English())
	}
	for _, x := range o.Texts {
		for _, p := range x.Problems {
			out = append(out, x.Path+": "+p.English())
		}
	}
	return strings.Join(out, "\n")
}

func TestAnActionIsOffered(t *testing.T) {
	o := offered(t, map[string]string{"actions.hold.description": "Puts a ticket\non hold, with a reason.", "actions.hold.undo.action": "x"})
	if !o.Ready() || o.Path != "integrations/desk/offers/hold.json" || o.Title != "Put a ticket on hold" {
		t.Fatalf("%s %q:\n%s", o.Path, o.Title, problems(o))
	}
	text := string(o.File)
	if strings.Contains(text, "own_") || strings.Contains(text, "other") || !strings.Contains(text, "on hold, with a reason.") {
		t.Errorf("the file: %s", text)
	}
	if !slices.Equal(o.Tests, []string{"hold", "state"}) && !slices.Equal(o.Tests, []string{"state", "hold"}) || !slices.Equal(o.Untested, []string{"resume"}) {
		t.Errorf("tests %v, untested %v", o.Tests, o.Untested)
	}
	file, err := Read(o.File)
	if err != nil {
		t.Fatal(err)
	}
	if file.Tests["hold"].Expect.Output["by"] != "Ada Example" || file.MadeWith != "1.4.0" || len(file.Actions) != 3 {
		t.Errorf("%+v", file)
	}
	// The fields stay in the order they were written, after the title that was missing.
	if a, b, c := strings.Index(text, `"title": "Ticket id"`), strings.Index(text, `"type": "integer"`), strings.Index(text, `"why"`); a < 0 || a > b || b > c {
		t.Errorf("the order changed: %s", text)
	}
	if !slices.ContainsFunc(o.Values, func(v Value) bool { return v.Value == "on hold" }) {
		t.Errorf("values to look at: %+v", o.Values)
	}
	if p := Check(o.Path, o.File, deskModules); len(p) > 0 {
		t.Errorf("the check: %v", p)
	}
}

func TestADetailInATextIsTakenOutAndHasToBeReworded(t *testing.T) {
	for path, change := range map[string][]string{
		"actions.hold.title":                                         {"Put a ticket on hold", "Put Ion Popescu on hold"},
		"actions.hold.description":                                   {"Puts a ticket on hold.", "See http://intranet/hold"},
		"actions.hold.input_schema.properties.why.title":             {`"Reason"`, `"For ipopescu"`},
		"actions.hold.input_schema.properties.why.description":       {"Why it waits.", "Ask maria@firma.ro"},
		"actions.hold.input_schema.properties.ticket_id.title":       {`"type":"integer","desc`, `"type":"integer","title":"Of desk.acme.ro","desc`},
		"actions.hold.input_schema.properties.ticket_id.description": {"number.\",\"default", "number, as on 10.1.2.3.\",\"default"},
	} {
		o := offered(t, nil, change...)
		i := slices.IndexFunc(o.Texts, func(x Text) bool { return x.Path == path })
		if i < 0 {
			t.Errorf("%s is not shown", path)
			continue
		}
		if x := o.Texts[i]; o.Ready() || len(x.Problems) == 0 || !strings.Contains(x.Value, "[") {
			t.Errorf("%s: ready %v, %+v", path, o.Ready(), x)
		}
		if a, _ := o.Address(Repository); a != "" {
			t.Errorf("%s: an address is given", path)
		}
		if o := offered(t, map[string]string{path: "Another text"}, change...); !o.Ready() {
			t.Errorf("%s reworded: %s", path, problems(o))
		}
		if o := offered(t, map[string]string{path: "For Ion Popescu"}, change...); o.Ready() {
			t.Errorf("%s: a name typed in is let through", path)
		}
	}
}

func TestADetailInAFixedValueIsRefused(t *testing.T) {
	for where, change := range map[string][]string{
		"a literal":       {"'on hold', 'note'", "'on hold', 'owner': 'Ion Popescu', 'note'"},
		"a key":           {"'note': get", "'ipopescu': get"},
		"a path":          {"'/tickets/' +", "'/tickets/ipopescu/' +"},
		"a web address":   {"'on hold', 'note'", "'on hold', 'link': 'https://files.firma.ro/x', 'note'"},
		"a server":        {"'on hold', 'note'", "'on hold', 'link': 'db.corp', 'note'"},
		"a token":         {"'on hold', 'note'", "'on hold', 'key': 'ghp_" + strings.Repeat("aB3", 12) + "', 'note'"},
		"a folder":        {"'on hold', 'note'", "'on hold', 'dir': '/home/ion/x', 'note'"},
		"an enum":         {`"type":"string","title":"Reason"`, `"type":"string","enum":["a","ion.popescu@firma.ro"],"title":"Reason"`},
		"an input's name": {"ticket_id\":{", "ipopescu\":{\"type\":\"string\",\"description\":\"X.\"},\"ticket_id\":{"},
		"a comment":       {"\"{'state'", "\"// from mail.firma.ro\\n{'state'"},
	} {
		if o := offered(t, nil, change...); o.Ready() || len(o.Problems) == 0 {
			t.Errorf("%s: ready %v, %s", where, o.Ready(), problems(o))
		}
	}
	// What only the person can tell about is listed, wherever it stands.
	for where, x := range map[string]struct {
		change []string
		value  string
		look   bool
	}{
		"a path":          {[]string{"'/tickets/' +", "'/projects/bluebird/tickets/' +"}, "/projects/bluebird/tickets/", false},
		"a system's name": {[]string{"'/tickets/' +", "'/Northwind/tickets/' +"}, "/Northwind/tickets/", true},
		"a field":         {[]string{"'note': get", "'bluebird_ref': get"}, "bluebird_ref", false},
		"a comment":       {[]string{"\"{'state'", "\"// as Bluebird wants it\\n{'state'"}, "// as Bluebird wants it", false},
		"an input's name": {[]string{"ticket_id\":{", "northwind\":{\"type\":\"string\",\"description\":\"X.\"},\"ticket_id\":{"}, "northwind", true},
	} {
		f := deskFinder()
		f.Watch("Northwind")
		o, err := Action(f, deskModules("desk"), "hold", map[string]Added{"hold": kept(t, strings.NewReplacer(x.change...).Replace(hold), true),
			"resume": kept(t, resume, false), "state": kept(t, state, true)}, nil, deskModules)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(o.Values, func(v Value) bool { return v.Value == x.value && v.Look == x.look }) {
			t.Errorf("%s: %q is not listed: %+v", where, x.value, o.Values)
		}
	}
	// A suggested value isn't needed, so it is left out.
	o := offered(t, nil, "Waiting for the supplier", "Waiting for Ion Popescu", `"default":7`, `"default":"10.1.2.3"`)
	if !o.Ready() || len(o.LeftOut) != 2 || strings.Contains(string(o.File), "opescu") || strings.Contains(string(o.File), "10.1") {
		t.Errorf("suggested values: %v\n%s", o.LeftOut, problems(o))
	}
}

func TestAnActionThatCannotBeOffered(t *testing.T) {
	added := map[string]Added{"hold": kept(t, hold, false), "resume": kept(t, resume, false), "state": kept(t, state, true)}
	o, err := Action(deskFinder(), deskModules("desk"), "hold", added, nil, deskModules)
	if err != nil || o.Ready() || !strings.Contains(problems(o), "Run it once") {
		t.Errorf("not run: %v\n%s", err, problems(o))
	}
	same := `{"title":"Close it now","description":"Closes a ticket.","input_schema":{"type":"object","properties":{"id":{"type":"integer","title":"Ticket","description":"N."}}},
		"requests":[{"name":"t","method":"POST","path":"'/tickets/' + seg(input.id) + '/close'"}],"output":"{'ok': true}","undo":false}`
	o, err = Action(deskFinder(), deskModules("desk"), "close_now", map[string]Added{"close_now": kept(t, same, true)}, nil, deskModules)
	if err != nil || o.Ready() || !strings.Contains(problems(o), "Desk can do this itself now: “Close a ticket”.") {
		t.Errorf("the same: %v\n%s", err, problems(o))
	}
	if _, err := Action(deskFinder(), deskModules("desk"), "hold", map[string]Added{"hold": kept(t, hold, true)}, nil, deskModules); err == nil {
		t.Error("an action whose undo is gone is offered")
	}
}

func TestAFileIsCheckedByItself(t *testing.T) {
	good := string(offered(t, nil).File)
	path := ActionPath("desk", "hold")
	for name, x := range map[string]struct{ path, from, to, want string }{
		"another folder":     {"integrations/x/offers/hold.json", "", "", "belongs at"},
		"another name":       {ActionPath("desk", "wait"), "", "", "has no such action"},
		"an unneeded one":    {ActionPath("desk", "state"), "", "", "does not need"},
		"an integration":     {path, `"integration": "desk"`, `"integration": "nodesk"`, "no integration"},
		"an unknown field":   {path, `"offer": 1,`, `"offer": 1, "by": "me",`, "unknown field"},
		"a field twice":      {path, `"offer": 1,`, `"offer": 1, "offer": 1,`, "twice"},
		"a mail address":     {path, "Puts a ticket on hold.", "Ask maria@firma.ro.", "email address"},
		"a test":             {path, `"by": "Ada Example"`, `"by": "Ben Example"`, "does not hold"},
		"a detail in a test": {path, `"name": "Ada Example"`, `"name": "maria@firma.ro"`, "email address"},
		"a secret read":      {path, `"output": "{'id'`, `"output": "{'k': conn.api_key, 'id'`, "holds a secret"},
		"a long title":       {path, `"Ticket id"`, `"The number of the ticket"`, "1 to 4 words"},
	} {
		text := good
		if x.from != "" {
			if text = strings.Replace(good, x.from, x.to, 1); text == good {
				t.Fatalf("%s: nothing replaced in %s", name, good)
			}
		}
		var got []string
		for _, p := range Check(x.path, []byte(text), deskModules) {
			got = append(got, p.String())
		}
		if !strings.Contains(strings.Join(got, "\n"), x.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func deskTask(t *testing.T, change ...string) contract.OwnTask {
	t.Helper()
	task, err := contract.ParseOwnTask([]byte(strings.NewReplacer(change...).Replace(`{"version":2,"name":"Close stale tickets","description":"Closes what nobody asked about.",
	 "systems":{"desk":{"integration":"desk"}},"inputs":[{"key":"q1","label":"Which ticket","type":"text","required":true}],
	 "steps":[{"key":"s1","system":"desk","action":"list"},{"key":"s2","system":"desk","action":"close","input":{"ticket":{"text":"{ask.q1}"}}}]}`)))
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestATaskIsOffered(t *testing.T) {
	offer := func(said map[string]string, change ...string) *Offer {
		o, err := Task(deskFinder(), deskTask(t, change...), said, deskModules)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	o := offer(map[string]string{"name": "Închide tichetele vechi"})
	if !o.Ready() || o.Path != "tasks/inchide-tichetele-vechi/task.json" {
		t.Fatalf("%s:\n%s", o.Path, problems(o))
	}
	if _, err := contract.ParseOwnTask(o.File); err != nil {
		t.Error(err)
	}
	if o := offer(nil, "Which ticket", "Which one of Ion Popescu"); o.Ready() || !strings.Contains(problems(o), "inputs.0.label") {
		t.Errorf("a name in a question: %s", problems(o))
	}
	if o := offer(nil, "{ask.q1}", "{ask.q1} of ipopescu"); o.Ready() || len(o.Problems) == 0 {
		t.Errorf("a name in a value: %s", problems(o))
	}
	if o := offer(nil, `"type":"text"`, `"type":"text","help":"Ask Ion Popescu"`); o.Ready() || !strings.Contains(problems(o), "inputs.0.help") {
		t.Errorf("a name in the help of a question: %s", problems(o))
	}
	const start = `"when":[{"key":"start1","name":"NAME","description":"SAYS","on":{"schedule":{"every":"week","days":["fri"],"at":"15:00"}}}],"steps"`
	if o := offer(nil, `"steps"`, start); !o.Ready() {
		t.Errorf("a start: %s", problems(o))
	}
	for word, path := range map[string]string{"NAME": "when.0.name", "SAYS": "when.0.description"} {
		if o := offer(nil, `"steps"`, strings.Replace(start, word, "For Ion Popescu", 1)); o.Ready() || !strings.Contains(problems(o), path) {
			t.Errorf("a name in %s: %s", path, problems(o))
		}
	}
	if o := offer(map[string]string{"when.0.name": "Every Friday"}, `"steps"`, start); !strings.Contains(string(o.File), "Every Friday") {
		t.Errorf("the start's own wording: %s", o.File)
	}
	if o := offer(nil, `"integration":"desk"`, `"integration":"mine"`); o.Ready() || !strings.Contains(problems(o), "isn't in the marketplace") {
		t.Errorf("an unknown integration: %s", problems(o))
	}
	for path, text := range map[string]string{
		"tasks/x/other.json": `{}`, "tasks/X/task.json": string(o.File),
		"tasks/a/task.json": strings.Replace(string(o.File), `"action": "list"`, `"action": "own_list"`, 1),
		"tasks/b/task.json": strings.Replace(string(o.File), `"integration": "desk"`, `"integration": "desk", "name": "Our desk"`, 1),
	} {
		if len(Check(path, []byte(text), deskModules)) == 0 {
			t.Errorf("%s passes: %s", path, text)
		}
	}
	if key, uses := UsesOwn(deskTask(t, `"action":"list"`, `"action":"own_list"`)); !uses || key != "list" {
		t.Error("an added action in a task is not seen")
	}
}

func TestTheAddressCarriesTheFileWhileItFits(t *testing.T) {
	repo := "https://github.com/example/integrations"
	o := &Offer{Path: "tasks/a/task.json", Title: "Închide & redeschide #1 + 2", File: []byte("x")}
	base, _ := o.Address(repo)
	fits := maxAddress - 1 - (len(base) - 1)
	for size, paste := range map[int]bool{fits: false, fits + 1: true} {
		o.File = []byte(strings.Repeat("x", size))
		got, asks := o.Address(repo)
		if asks != paste || len(got) >= maxAddress || strings.Contains(got, "value=") == paste {
			t.Errorf("%d characters: paste %v, address of %d", size, asks, len(got))
		}
	}
	o.File = []byte("{\n  \"a\": \"é & # + % ?\"\n}\n")
	got, _ := o.Address(repo)
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if q := u.Query(); q.Get("value") != string(o.File) || q.Get("filename") != o.Path || q.Get("message") != "Add "+o.Title || u.Fragment != "" {
		t.Errorf("reads back as %v", q)
	}
	if got, _ := (&Offer{Path: "x"}).Address(repo); got != "" {
		t.Errorf("an offer that is not ready has the address %s", got)
	}
	for set, want := range map[string]string{"": Repository, "https://github.com/a/b/": "https://github.com/a/b", "http://github.com/a/b": "", "https://u:p@x/y": "", "x": ""} {
		if got, err := RepositoryFrom(func(string) string { return set }); got != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q, %v", set, got, err)
		}
	}
}

func TestATreeIsWrittenAsItWasRead(t *testing.T) {
	const text = `{"b": "a<b>&\u00e9 \"x\"", "a": [1, 2.50, true, null, {}, []], "c": {"z": 1e3}}`
	n, err := parseTree([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if json.Unmarshal([]byte(text), &want) != nil || json.Unmarshal(n.raw(), &got) != nil {
		t.Fatal(string(n.raw()))
	}
	if s := string(n.raw()); !strings.Contains(s, `"a<b>&é \"x\""`) || !strings.Contains(s, "2.50") || strings.Index(s, `"b"`) > strings.Index(s, `"a"`) {
		t.Error(s)
	}
	for _, bad := range []string{`{"a":1,"a":2}`, `{} {}`, `{`, strings.Repeat("[", 100) + strings.Repeat("]", 100)} {
		if _, err := parseTree([]byte(bad)); err == nil {
			t.Errorf("%.20s is read", bad)
		}
	}
}
