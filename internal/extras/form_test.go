// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package extras

import (
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/types"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
)

func httpModule(t testing.TB) *contract.Module {
	t.Helper()
	c, ok := connector.Builtin().Get("http")
	if !ok {
		t.Fatal("no http integration")
	}
	return connector.ModuleOf(c)
}

func listForm() Form {
	return Form{Title: "Find help articles", Description: "Finds help articles by words.", Address: "/articles?search={words}&lang=en",
		Asks: []FormAsk{{Name: "words", Help: "What to look for.", Type: "text", Optional: true}},
		List: true, ListAt: "data.items",
		Gives: []FormGive{{Name: "article_id", At: "id", Type: "number", Holds: "identifier"}, {Name: "author", At: "author.name", Type: "text", Holds: "personal"}}}
}

func changeForm() Form {
	return Form{Title: "Închide un tichet", Description: "Closes a ticket.", Changes: true, Method: "PATCH", Address: "/tickets/{ticket}",
		Asks: []FormAsk{{Name: "ticket", Help: "The ticket's number.", Type: "number"}, {Name: "why", Help: "Why it's closed.", Type: "text", Optional: true}},
		Sends: []FormSend{{Field: "status", Type: "text", Value: "it's \\ closed"}, {Field: "reason", Type: "text", Value: "{why}"},
			{Field: "level", Type: "number", Value: "007"}, {Field: "quiet", Type: "yes_no", Value: "true"}},
		Undo: "own_reopen", UndoWith: []FormUndo{{Field: "id", From: "ticket"}}}
}

// reopen is an added action that asks for id.
func reopen(t testing.TB) map[string]*contract.Action {
	t.Helper()
	a, err := contract.ParseAction([]byte(`{"title":"Reopen","description":"Reopens a ticket.",
		"input_schema":{"type":"object","properties":{"id":{"type":"number","description":"The ticket."}},"required":["id"]},
		"output_schema":{"type":"object","properties":{}},"requests":[{"name":"q","method":"POST","path":"'/reopen/' + seg(input.id)"}],
		"output":"{'ok': true}","undo":false}`))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*contract.Action{"own_reopen": a}
}

func TestFromForm(t *testing.T) {
	m := httpModule(t)
	for name, c := range map[string]struct {
		form Form
		key  string
		want string
	}{
		"a list": {listForm(), "find_help_articles",
			`{"title":"Find help articles","description":"Finds help articles by words.","read_only":true,` +
				`"input_schema":{"type":"object","properties":{"words":{"type":"string","description":"What to look for."}}},` +
				`"requests":[{"name":"a","method":"GET","path":"'/articles'","query":{"lang":"'en'","search":"get(input, 'words')"}}],` +
				`"output":"{'rows': objects(get(r.a.body, 'data.items')).map(x, {'article_id': get(x, 'id'), 'author': get(x, 'author.name')})}",` +
				`"output_schema":{"type":"object","properties":{"rows":{"type":"array","items":{"type":"object","properties":{"article_id":{"type":"number"},"author":{"type":"string"}}}}}},` +
				`"classes":{"article_id":"identifier","author":"personal"}}`},
		"a change": {changeForm(), "inchide_un_tichet",
			`{"title":"Închide un tichet","description":"Closes a ticket.",` +
				`"input_schema":{"type":"object","properties":{"ticket":{"type":"number","description":"The ticket's number."},"why":{"type":"string","description":"Why it's closed."}},"required":["ticket"]},` +
				`"require":["ticket"],"requests":[{"name":"a","method":"PATCH","path":"'/tickets/' + seg(input.ticket)",` +
				`"json":"compact({'status': 'it\\'s \\\\ closed', 'reason': get(input, 'why'), 'level': 7, 'quiet': true})"}],` +
				`"output":"{'ok': true}","output_schema":{"type":"object","properties":{"ok":{"type":"boolean"}}},` +
				`"undo":{"action":"own_reopen","input":{"id":"input.ticket"}}}`},
	} {
		key, raw, problems := FromForm(m, reopen(t), nil, c.form)
		if len(problems) > 0 || key != c.key || string(raw) != c.want {
			t.Errorf("%s: %s %v\n got %s\nwant %s", name, key, problems, raw, c.want)
		}
	}
}

func TestFormKey(t *testing.T) {
	for title, want := range map[string]string{
		"Close a ticket": "close_a_ticket", "  Șterge — tot!  ": "sterge_tot", "2nd try": "action_2nd_try", "チケット": "action",
		"own_thing": "action_thing", "Taken": "taken_2", strings.Repeat("long ", 20): "long_long_long_long_long_long_long_l",
	} {
		got := formKey(title, func(k string) bool { return k == "taken" })
		if got != want || !connector.OwnKey(got) {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

// Each problem stands at the field it is about.
func TestFromFormProblems(t *testing.T) {
	m := httpModule(t)
	list := func(change func(f *Form)) Form { f := listForm(); change(&f); return f }
	edit := func(change func(f *Form)) Form { f := changeForm(); change(&f); return f }
	for name, c := range map[string]struct {
		form  Form
		field string
	}{
		"no title":             {list(func(f *Form) { f.Title = " " }), "title"},
		"long title":           {list(func(f *Form) { f.Title = strings.Repeat("a", 61) }), "title"},
		"invisible":            {list(func(f *Form) { f.Description = "a\u200bb" }), "description"},
		"reading by POST":      {list(func(f *Form) { f.Method = "POST" }), "method"},
		"reading that sends":   {list(func(f *Form) { f.Sends = []FormSend{{Field: "a", Type: "text", Value: "b"}} }), "sends"},
		"nothing given":        {list(func(f *Form) { f.Gives = nil }), "gives"},
		"another server":       {list(func(f *Form) { f.Address = "https://example.org/a?search={words}" }), "address"},
		"another host":         {list(func(f *Form) { f.Address = "//example.org/a?search={words}" }), "address"},
		"dots":                 {list(func(f *Form) { f.Address = "/a/%2e%2E/b?search={words}" }), "address"},
		"backslash":            {list(func(f *Form) { f.Address = `/a\b?search={words}` }), "address"},
		"fragment":             {list(func(f *Form) { f.Address = "/a?search={words}#b" }), "address"},
		"open brace":           {list(func(f *Form) { f.Address = "/a/{b?search={words}" }), "address"},
		"unknown name":         {list(func(f *Form) { f.Address = "/a/{b}?search={words}" }), "address"},
		"mixed value":          {list(func(f *Form) { f.Address = "/a?search=x{words}" }), "address"},
		"optional in the path": {list(func(f *Form) { f.Address = "/a/{words}" }), "address"},
		"unused":               {list(func(f *Form) { f.Address = "/a" }), "asks.0.name"},
		"reserved":             {list(func(f *Form) { f.Asks[0].Name = "in"; f.Address = "/a?b={in}" }), "asks.0.name"},
		"no help":              {list(func(f *Form) { f.Asks[0].Help = "" }), "asks.0.help"},
		"no choices":           {list(func(f *Form) { f.Asks[0].Type = "choice" }), "asks.0.options"},
		"list place":           {list(func(f *Form) { f.ListAt = "a..b" }), "list_at"},
		"given twice":          {list(func(f *Form) { f.Gives[1].Name = "article_id" }), "gives.1.name"},
		"shown from another":   {list(func(f *Form) { f.Gives[1] = FormGive{Name: "status", At: "author", Type: "text", Holds: "text"} }), "gives.1.name"},
		"organisational":       {list(func(f *Form) { f.Gives[1].Holds = "organisational" }), "gives.1.holds"},
		"no method":            {edit(func(f *Form) { f.Method = "GET" }), "method"},
		"mixed text":           {edit(func(f *Form) { f.Sends[0].Value = "a {ticket}" }), "sends.0.value"},
		"text as a number":     {edit(func(f *Form) { f.Sends[2].Value = "{why}" }), "sends.2.value"},
		"no number":            {edit(func(f *Form) { f.Sends[2].Value = "1 + 1" }), "sends.2.value"},
		"no yes or no":         {edit(func(f *Form) { f.Sends[3].Value = "input" }), "sends.3.value"},
		"unknown undo":         {edit(func(f *Form) { f.Undo = "own_gone" }), "undo"},
		"undo lacks a value":   {edit(func(f *Form) { f.UndoWith = nil }), "undo"},
		"undo from nothing":    {edit(func(f *Form) { f.UndoWith[0].From = "input.ticket" }), "undo_with.0.from"},
		"undo from optional":   {edit(func(f *Form) { f.UndoWith[0].From = "why" }), "undo_with.0.from"},
	} {
		_, raw, problems := FromForm(m, reopen(t), nil, c.form)
		if raw != nil || !slices.ContainsFunc(problems, func(p FormProblem) bool { return p.Field == c.field && p.Msg.English() != "" }) {
			t.Errorf("%s: want a problem at %s, got %+v %s", name, c.field, problems, raw)
		}
	}
}

// A field AI tools read as it is keeps its class, and one about a person gets hidden.
func TestFromFormShownFields(t *testing.T) {
	f := listForm()
	f.Gives = []FormGive{{Name: "status", Type: "text", Holds: "text"}, {Name: "state", At: "state.name", Type: "text", Holds: "text"}}
	_, raw, problems := FromForm(httpModule(t), nil, nil, f)
	if len(problems) > 0 || strings.Contains(string(raw), "classes") {
		t.Errorf("%v %s", problems, raw)
	}
	f.Gives = []FormGive{{Name: "status", At: "owner", Type: "text", Holds: "personal"}}
	if _, raw, problems = FromForm(httpModule(t), nil, nil, f); len(problems) > 0 || !strings.Contains(string(raw), `"classes":{"status":"personal"}`) {
		t.Errorf("%v %s", problems, raw)
	}
}

func parse(t *testing.T, env *cel.Env, expr string) ast.Expr {
	t.Helper()
	x, iss := env.Parse(expr)
	if iss.Err() != nil {
		t.Fatalf("%s: %v", expr, iss.Err())
	}
	return x.NativeRep().Expr()
}

func text(x ast.Expr) (string, bool) {
	if x.Kind() != ast.LiteralKind {
		return "", false
	}
	s, ok := x.AsLiteral().(types.String)
	return string(s), ok
}

// written is a path or a value as the form writes it: fixed text, and {name} for an input.
func written(t *testing.T, x ast.Expr) string {
	t.Helper()
	if s, ok := text(x); ok {
		return s
	}
	switch x.Kind() {
	case ast.SelectKind:
		if on := x.AsSelect().Operand(); on.Kind() == ast.IdentKind && on.AsIdent() == "input" {
			return "{" + x.AsSelect().FieldName() + "}"
		}
	case ast.CallKind:
		switch call := x.AsCall(); call.FunctionName() {
		case "_+_":
			return written(t, call.Args()[0]) + written(t, call.Args()[1])
		case "seg", "text":
			if s := written(t, call.Args()[0]); strings.HasPrefix(s, "{") {
				return s
			}
		case "get":
			if on := call.Args()[0]; on.Kind() == ast.IdentKind && on.AsIdent() == "input" {
				name, _ := text(call.Args()[1])
				return "{" + name + "}"
			}
		case "_?_:_":
			return written(t, call.Args()[2])
		}
	}
	t.Fatalf("an expression the form does not write: kind %v", x.Kind())
	return ""
}

func FuzzFromForm(f *testing.F) {
	f.Add("Close", "Closes it.", "/tickets/{ticket}?a={ticket}&b=c", "ticket", "The number.", "status", "closed", "state", "status", "rows", true, false)
	f.Add("a'b", `\'`, `/a' + seg(conn.token) + '/{x}`, "x", "'}", "a': conn.token, 'b", "' + conn.token + '", "y", "a', conn.token, 'b", "x') + get(conn, 'token", true, true)
	f.Add("a", "b", "/a?q=%27%2Binput&%24top={x}", "x", "h", `\`, `\\'`, "name", `\'`, "", false, false)
	f.Add("a", "b", "/{x}.json", "x", "h", "é", "{x}", "id", "a.b", "data", true, false)
	env, err := cel.NewEnv()
	if err != nil {
		f.Fatal(err)
	}
	m := httpModule(f)
	others := reopen(f)
	f.Fuzz(func(t *testing.T, title, description, address, ask, help, field, value, give, at, listAt string, changes, form bool) {
		in := Form{Title: title, Description: description, Address: address, Changes: changes, List: !changes, ListAt: listAt,
			Asks: []FormAsk{{Name: ask, Help: help, Type: "text"}}, Gives: []FormGive{{Name: give, At: at, Type: "text", Holds: "personal"}}}
		if changes {
			in.Method, in.Undo, in.UndoWith = "POST", "own_reopen", []FormUndo{{Field: "id", From: ask}}
			in.Sends = []FormSend{{Field: field, Type: "text", Value: value}}
			if form {
				in.SendsAs = "form"
			}
		}
		key, raw, problems := FromForm(m, others, nil, in)
		if len(problems) > 0 {
			if raw != nil {
				t.Fatal("problems and an action")
			}
			for _, p := range problems {
				if p.Field == "" {
					t.Fatalf("the form misses what the check finds: %s", p.Msg.English())
				}
			}
			return
		}
		a, err := contract.ParseAction(raw)
		if err != nil {
			t.Fatal(err)
		}
		if found := connector.CheckAction(m, key, a, others); connector.Failed(found) {
			t.Fatal(found)
		}
		if p := connector.Describe(m, a, others); len(p.Calls) != 1 || p.Title != strings.TrimSpace(title) || p.Changes != changes {
			t.Fatalf("%+v", p)
		}
		r := a.Requests[0]
		path, query, _ := strings.Cut(strings.TrimSpace(address), "?")
		if got := written(t, parse(t, env, r.Path)); strings.TrimPrefix(got, "/") != strings.TrimPrefix(path, "/") {
			t.Fatalf("path %q from %q", got, path)
		}
		want := map[string]string{}
		for _, part := range strings.Split(query, "&") {
			k, v, _ := strings.Cut(part, "=")
			k, _ = url.QueryUnescape(k)
			if !strings.HasPrefix(v, "{") {
				v, _ = url.QueryUnescape(v)
			}
			if query != "" {
				want[k] = v
			}
		}
		got := map[string]string{}
		for k, v := range r.Query {
			got[k] = written(t, parse(t, env, v))
		}
		if !maps.Equal(got, want) {
			t.Fatalf("query %q, want %q", got, want)
		}
		if changes {
			sent := map[string]string{}
			for k, v := range r.Form {
				sent[k] = written(t, parse(t, env, v))
			}
			if !form {
				for _, e := range parse(t, env, r.JSON).AsMap().Entries() {
					k, _ := text(e.AsMapEntry().Key())
					sent[k] = written(t, e.AsMapEntry().Value())
				}
			}
			if !maps.Equal(sent, map[string]string{field: value}) {
				t.Fatalf("sends %q, want %q: %q", sent, field, value)
			}
		}
		// The output reads the answer, at the places typed, and nothing else.
		if at == "" {
			at = give
		}
		allowed := []string{"rows", give, at, listAt}
		ast.PreOrderVisit(parse(t, env, a.Output), ast.NewExprVisitor(func(x ast.Expr) {
			if s, ok := text(x); ok && !slices.Contains(allowed, s) {
				t.Fatalf("the output holds %q", s)
			}
			if x.Kind() == ast.IdentKind && !slices.Contains([]string{"r", "x", "@result"}, x.AsIdent()) {
				t.Fatalf("the output reads %s", x.AsIdent())
			}
		}))
	})
}

func TestDraftApplyKeepsTheOthers(t *testing.T) {
	reg, _ := connector.Builtin().WithActions(map[string]map[string]*contract.Action{"http": reopen(t)}, nil)
	c, _ := reg.Get("http")
	key, raw, problems := FromForm(connector.ModuleOf(c), Others(connector.ModuleOf(c)), nil, changeForm())
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	with, err := Draft{Integration: "http", Key: key, Action: json.RawMessage(raw)}.Apply(reg)
	if err != nil || ownKeys(with, "http") != "own_inchide_un_tichet own_reopen" || ownKeys(reg, "http") != "own_reopen" {
		t.Fatalf("%v: %s, before %s", err, ownKeys(with, "http"), ownKeys(reg, "http"))
	}
}
