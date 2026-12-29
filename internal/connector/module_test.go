// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/wasmtest"
)

func TestBundledModulesMeetTheContract(t *testing.T) {
	entries, err := fs.ReadDir(modulesFS, "modules")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 39 {
		t.Errorf("%d bundled modules", len(entries))
	}
	for _, e := range entries {
		sub, _ := fs.Sub(modulesFS, "modules/"+e.Name())
		for _, p := range CheckModule(sub) {
			// The titles and names in a copied integration are written, and checked, where it is maintained.
			if !slices.Contains(coreModules, e.Name()) &&
				(strings.Contains(p.Message, "have no title") || strings.Contains(p.Message, "reads like a person's detail")) {
				continue
			}
			t.Errorf("%s: %s", e.Name(), p)
		}
	}
}

func TestEveryCompiledConnectorHasABuiltinModule(t *testing.T) {
	ms, err := bundled()
	if err != nil {
		t.Fatal(err)
	}
	for key := range compiled {
		if m := ms[key]; m == nil || m.Kind != contract.KindBuiltin {
			t.Errorf("%s has no builtin module", key)
		}
	}
	for key, m := range ms {
		if m.Kind == contract.KindBuiltin && compiled[key] == nil {
			t.Errorf("the builtin module %s has no compiled connector", key)
		}
	}
	reg := Builtin()
	if len(reg.Keys()) != len(ms) {
		t.Fatalf("the registry has %d connectors and there are %d modules", len(reg.Keys()), len(ms))
	}
	for _, k := range reg.Keys() {
		if reg.Module(k) == nil {
			t.Errorf("%s has no module", k)
		}
	}
}

func TestRequiredFieldsOfTheCompiledConnectors(t *testing.T) {
	for key, want := range map[string][]string{
		"http": {"base_url"},
		"sql":  {"host", "database", "user"},
		"ldap": {"uri", "bind_dn", "bind_password"},
		"smtp": {"host", "from_address"},
	} {
		if got := CompiledConnector(key).Manifest().Required; !slices.Equal(got, want) {
			t.Errorf("%s: required %v, want %v", key, got, want)
		}
	}
}

// The HTTP connector describes its actions in Go, split into reads and changes; its module holds
// the changes' schema for readers.
func TestHTTPModuleSchemaIsTheConnectorsOwn(t *testing.T) {
	raw, _ := json.Marshal(HTTP{}.InputSchema("request", false))
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if got := contract.SchemaForAI(builtinModule("http").InputSchema("request")); !reflect.DeepEqual(got, want) {
		t.Fatalf("module %v\nconnector %v", got, want)
	}
}

func TestParseRefusesWhatItDoesNotRead(t *testing.T) {
	for name, raw := range map[string]string{
		"unknown key":           `{"key":"x","colour":"red"}`,
		"unknown contract":      `{"contract":2,"key":"x"}`,
		"unknown language":      `{"key":"x","kind":"declarative","language":-1}`,
		"unknown host":          `{"key":"x","kind":"wasm","host":2}`,
		"unknown kind":          `{"key":"x","kind":"plugin"}`,
		"unknown class":         `{"key":"x","privacy":{"classes":{"pin":"secretish"}}}`,
		"no key":                `{"name":"x"}`,
		"control without a key": `{"key":"x","privacy":{"controls":[{"title":"T","fields":["a"],"rules":["never"]}]}}`,
		"control twice": `{"key":"x","privacy":{"controls":[{"key":"c","title":"T","fields":["a"],"rules":["never"]},` +
			`{"key":"c","title":"T","fields":["a"],"rules":["never"]}]}}`,
		"control without a title":   `{"key":"x","privacy":{"controls":[{"key":"c","fields":["a"],"rules":["never"]}]}}`,
		"control without fields":    `{"key":"x","privacy":{"controls":[{"key":"c","title":"T","rules":["never"]}]}}`,
		"control without rules":     `{"key":"x","privacy":{"controls":[{"key":"c","title":"T","fields":["a"]}]}}`,
		"control with unknown rule": `{"key":"x","privacy":{"controls":[{"key":"c","title":"T","fields":["a"],"rules":["shown"]}]}}`,
		"control over a credential": `{"key":"x","privacy":{"classes":{"a":"credential"},` +
			`"controls":[{"key":"c","title":"T","fields":["a"],"rules":["never"]}]}}`,
	} {
		if _, err := contract.Parse([]byte(raw)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
	if _, err := contract.Parse([]byte(`{"contract":2,"key":"x"}`)); err == nil ||
		!strings.Contains(err.Error(), "reads connector contract 1") {
		t.Errorf("the error does not say which contract incentru reads: %v", err)
	}
}

// exampleModule is the guide's example module, as a map to change, and its logo.
func exampleModule(t *testing.T) (map[string]any, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/modules/example_helpdesk/connector.json")
	if err != nil {
		t.Fatal(err)
	}
	logo, err := os.ReadFile("testdata/modules/example_helpdesk/logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m, logo
}

func checkMap(t *testing.T, m map[string]any, logo []byte) []Problem {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return CheckModule(fstest.MapFS{"connector.json": {Data: raw}, "logo.svg": {Data: logo}})
}

func TestTheExampleModuleMeetsTheContract(t *testing.T) {
	m, logo := exampleModule(t)
	if got := checkMap(t, m, logo); len(got) != 0 {
		t.Fatalf("problems: %v", got)
	}
}

func TestEveryLanguageKeepsTheAuthTypesBeforeIt(t *testing.T) {
	for _, language := range []float64{1, 2, 3} {
		for _, auth := range []map[string]any{
			{"type": "basic", "username": "'admin'", "password": "conn.api_token"},
			{"type": "header", "header": "Authorization", "value": "'Bearer ' + conn.api_token"},
		} {
			m, logo := exampleModule(t)
			m["language"] = language
			m["auth"] = []any{auth}
			if got := checkMap(t, m, logo); Failed(got) {
				t.Errorf("language %v, auth %v: %v", language, auth["type"], got)
			}
		}
	}
}

func TestCheckFindsWhatBreaksTheContract(t *testing.T) {
	get := func(m map[string]any, path ...string) map[string]any {
		for _, p := range path {
			m = m[p].(map[string]any)
		}
		return m
	}
	field := func(m map[string]any, i int) map[string]any {
		return get(m, "connection")["fields"].([]any)[i].(map[string]any)
	}
	cases := []struct {
		name   string
		change func(m map[string]any)
		logo   string
		want   string
	}{
		{"no contract", func(m map[string]any) { delete(m, "contract") }, "", "which contract"},
		{"no kind", func(m map[string]any) { delete(m, "kind") }, "", "what kind of module"},
		{"bad key", func(m map[string]any) { m["key"] = "Example-Helpdesk" }, "", "is not a key"},
		{"no name", func(m map[string]any) { m["name"] = "" }, "", "has no name"},
		{"bad version", func(m map[string]any) { m["version"] = "1" }, "", "semantic version"},
		{"no publisher", func(m map[string]any) { delete(m, "publisher") }, "", "who publishes"},
		{"bad category", func(m map[string]any) { m["category"] = "tickets" }, "", "not a category"},
		{"long description", func(m map[string]any) { m["description"] = strings.Repeat("x", 141) }, "", "at most 140"},
		{"docs not https", func(m map[string]any) { m["docs"] = "http://example.org" }, "", "https link"},
		{"bad capability", func(m map[string]any) { m["capabilities"] = []any{"test", "fly"} }, "", "not a capability"},
		{"logo outside", func(m map[string]any) { m["logo"] = "../logo.svg" }, "", "inside the module's directory"},
		{"logo not svg", nil, `<html viewBox="0 0 1 1"/>`, "not <svg>"},
		{"logo without viewBox", nil, `<svg xmlns="http://www.w3.org/2000/svg"/>`, "no viewBox"},
		{"logo with script", nil, `<svg viewBox="0 0 1 1"><script>x()</script></svg>`, "no <script>"},
		{"logo with handler", nil, `<svg viewBox="0 0 1 1" onload="x()"/>`, "event attributes"},
		{"logo with link", nil, `<svg viewBox="0 0 1 1"><use href="https://example.org/a.svg#x"/></svg>`, "links only inside"},
		{"logo too big", nil, `<svg viewBox="0 0 1 1">` + strings.Repeat(" ", MaxLogo) + `</svg>`, "at most"},
		{"bad field key", func(m map[string]any) { field(m, 2)["key"] = "Timeout" }, "", "not a field key"},
		{"bad field type", func(m map[string]any) { field(m, 2)["type"] = "duration" }, "", "not a field type"},
		{"required advanced", func(m map[string]any) { field(m, 0)["group"] = "advanced" }, "", "simple group"},
		{"no help", func(m map[string]any) { delete(field(m, 2), "help") }, "", "help"},
		{"secret not marked", func(m map[string]any) { delete(field(m, 1), "secret") }, "", "mark it \"secret\""},
		{"secret default", func(m map[string]any) { field(m, 1)["default"] = "x" }, "", "no default"},
		{"select without options", func(m map[string]any) { field(m, 2)["type"] = "select"; delete(field(m, 2), "default") }, "", "lists its options"},
		{"bad pattern", func(m map[string]any) { field(m, 0)["pattern"] = "(" }, "", "does not compile"},
		{"default of another type", func(m map[string]any) { field(m, 2)["default"] = "thirty" }, "", "is not a integer"},
		{"link without label", func(m map[string]any) {
			field(m, 1)["link"] = map[string]any{"label": "", "url": "https://example.org"}
		}, "", "link has no label"},
		{"link not https", func(m map[string]any) {
			field(m, 1)["link"] = map[string]any{"label": "Create", "url": "http://example.org"}
		}, "", "https://"},
		{"link to an unknown field", func(m map[string]any) {
			field(m, 1)["link"] = map[string]any{"label": "Create", "url": "{site}/tokens"}
		}, "", "names no field"},
		{"link holding a secret", func(m map[string]any) {
			field(m, 0)["link"] = map[string]any{"label": "Open", "url": "{api_token}/x"}
		}, "", "is a secret"},
		{"unknown problem kind", func(m map[string]any) {
			get(m, "connection")["problems"] = map[string]any{"oops": map[string]any{"title": "x"}}
		}, "", "not a problem kind"},
		{"empty problem", func(m map[string]any) {
			get(m, "connection")["problems"] = map[string]any{"denied": map[string]any{}}
		}, "", "say what went wrong"},
		{"sign-in without client", func(m map[string]any) {
			get(m, "connection")["sign_in"] = map[string]any{"authorize_url": "https://example.org/a", "token_url": "https://example.org/t",
				"client_id": "", "store": map[string]any{"refresh_token": "api_token"}}
		}, "", "client_id"},
		{"sign-in token in a plain field", func(m map[string]any) {
			get(m, "connection")["sign_in"] = map[string]any{"authorize_url": "{base_url}/oauth/authorize", "token_url": "https://example.org/t",
				"client_id": "incentru", "store": map[string]any{"refresh_token": "base_url"}}
		}, "", "secret field"},
		{"sign-in of an unknown type", func(m map[string]any) {
			m["language"] = 13
			get(m, "connection")["sign_in"] = map[string]any{"type": "saml", "address": "{base_url}", "store": map[string]any{"username": "base_url", "password": "api_token"}}
		}, "", "not a way to sign in"},
		{"sign-in without its address", func(m map[string]any) {
			m["language"] = 13
			get(m, "connection")["sign_in"] = map[string]any{"type": "wordpress", "store": map[string]any{"username": "base_url", "password": "api_token"}}
		}, "", "the URL is empty"},
		{"one-button sign-in with OAuth keys", func(m map[string]any) {
			m["language"] = 13
			get(m, "connection")["sign_in"] = map[string]any{"type": "wordpress", "address": "{base_url}", "client_id": "x", "store": map[string]any{"username": "base_url", "password": "api_token"}}
		}, "", "none of authorize_url"},
		{"one-button sign-in that keeps no username", func(m map[string]any) {
			m["language"] = 13
			get(m, "connection")["sign_in"] = map[string]any{"type": "nextcloud", "address": "{base_url}", "store": map[string]any{"password": "api_token"}}
		}, "", "which field keeps the username"},
		{"one-button sign-in that keeps something else", func(m map[string]any) {
			m["language"] = 13
			get(m, "connection")["sign_in"] = map[string]any{"type": "nextcloud", "address": "{base_url}", "store": map[string]any{"username": "base_url", "password": "api_token", "server": "base_url"}}
		}, "", "and no \"server\""},
		{"password in a plain field", func(m map[string]any) {
			m["language"] = 13
			get(m, "connection")["sign_in"] = map[string]any{"type": "nextcloud", "address": "{base_url}", "store": map[string]any{"username": "api_token", "password": "base_url"}}
		}, "", "secret field"},
		{"OAuth sign-in with an address", func(m map[string]any) {
			m["language"] = 13
			get(m, "connection")["sign_in"] = map[string]any{"address": "{base_url}", "authorize_url": "https://example.org/a", "token_url": "https://example.org/t", "client_id": "x", "store": map[string]any{"refresh_token": "api_token"}}
		}, "", "only a wordpress or nextcloud"},
		{"one-button sign-in in an older language", func(m map[string]any) {
			m["language"] = 12
			get(m, "connection")["sign_in"] = map[string]any{"type": "wordpress", "address": "{base_url}", "store": map[string]any{"username": "base_url", "password": "api_token"}}
		}, "", "13"},
		{"recognise without words", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"home": "true"}
		}, "", "say what it is"},
		{"recognise without a rule", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a helpdesk"}
		}, "", "how the system shows itself"},
		{"recognise with a path and no if", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a helpdesk", "path": "/x"}
		}, "", "go together"},
		{"recognise on another host", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a helpdesk", "path": "//example.net/x", "if": "true"}
		}, "", "not a page of the site"},
		{"recognise above the site", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a helpdesk", "path": "/a/../../x", "if": "true"}
		}, "", "not a page of the site"},
		{"recognise that reads a connection", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a helpdesk", "home": "conn.base_url == address"}
		}, "", "does not compile"},
		{"recognise that fills a secret", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a helpdesk", "home": "true", "set": map[string]any{"api_token": "text"}}
		}, "", "which no page gives"},
		{"recognise that fills no field", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a helpdesk", "home": "true", "set": map[string]any{"nothing": "host"}}
		}, "", "names no field"},
		{"recognise a part of itself", func(m map[string]any) {
			m["language"] = 13
			m["recognise"] = map[string]any{"is": "a shop", "with": "a shop", "on": m["key"], "home": "true"}
		}, "", "this module itself"},
		{"no actions", func(m map[string]any) { m["actions"] = map[string]any{} }, "", "no actions"},
		{"no title", func(m map[string]any) { delete(get(m, "actions", "list_tickets"), "title") }, "", "no title"},
		{"no output schema", func(m map[string]any) { delete(get(m, "actions", "list_tickets"), "output_schema") }, "", "JSON Schema"},
		{"required not described", func(m map[string]any) {
			get(m, "actions", "add_comment", "input_schema")["required"] = []any{"ticket_id", "body", "visibility"}
		}, "", "not described"},
		{"output field without a class", func(m map[string]any) { delete(get(m, "privacy", "classes"), "requester_email") }, "", "give it a class"},
		{"secret field not credential", func(m map[string]any) { get(m, "privacy", "classes")["api_token"] = "identifier" }, "", "class is credential"},
		{"control over an unknown field", func(m map[string]any) {
			get(m, "privacy")["controls"] = []any{map[string]any{"key": "text", "title": "Ticket text",
				"fields": []any{"subject", "nickname"}, "rules": []any{"standin", "real"}}}
		}, "", "not an output field"},
		{"bad kind", func(m map[string]any) { get(m, "privacy")["kinds"] = map[string]any{"assignee": "person"} }, "", "placeholder kind"},
		{"capability without its section", func(m map[string]any) { m["capabilities"] = []any{"test", "search"} }, "", "does not have it"},
		{"section without its capability", func(m map[string]any) { m["capabilities"] = []any{} }, "", "declare it"},
		{"no language", func(m map[string]any) { delete(m, "language") }, "", "which declarative language"},
		{"unknown auth type", func(m map[string]any) { m["auth"] = []any{map[string]any{"type": "magic"}} }, "", "unknown auth type"},
		{"host on a declarative module", func(m map[string]any) { m["host"] = 1.0 }, "", "only a wasm module"},
		{"bad expression", func(m map[string]any) { m["base_url"] = "text(conn.base_url" }, "", "does not compile"},
		{"undeclared field", func(m map[string]any) { m["timeout_s"] = "conn.timeout" }, "", "not a field of its form"},
		{"checked field not required", func(m map[string]any) { delete(field(m, 1), "required") }, "", "mark it required"},
		{"required differs from require", func(m map[string]any) {
			get(m, "actions", "add_comment")["require"] = []any{"ticket_id"}
		}, "", "the action requires"},
		{"default not described", func(m map[string]any) {
			get(m, "actions", "list_tickets", "defaults")["sort"] = "newest"
		}, "", "describe it in properties"},
		{"builtin unknown key", func(m map[string]any) { m["kind"] = "builtin"; delete(m, "language") }, "", "no declarative keys"},
		{"wasm without host", func(m map[string]any) {
			m["kind"] = "wasm"
			delete(m, "language")
		}, "", "which host API"},
	}
	for _, c := range cases {
		m, logo := exampleModule(t)
		if c.change != nil {
			c.change(m)
		}
		if c.logo != "" {
			logo = []byte(c.logo)
		}
		problems := checkMap(t, m, logo)
		if !Failed(problems) || !slices.ContainsFunc(problems, func(p Problem) bool { return strings.Contains(p.Message, c.want) }) {
			t.Errorf("%s: want an error saying %q, got %v", c.name, c.want, problems)
		}
	}
}

func TestCheckTakesAOneButtonSignIn(t *testing.T) {
	for _, typ := range []string{"wordpress", "nextcloud"} {
		m, logo := exampleModule(t)
		m["language"] = 13
		m["connection"].(map[string]any)["sign_in"] = map[string]any{"type": typ, "address": "{base_url}",
			"note": "It only reads.", "store": map[string]any{"username": "base_url", "password": "api_token"}}
		if problems := checkMap(t, m, logo); Failed(problems) {
			t.Errorf("%s: %v", typ, problems)
		}
	}
}

func TestCheckTakesARecogniseRule(t *testing.T) {
	m, logo := exampleModule(t)
	m["language"] = 13
	m["recognise"] = map[string]any{"is": "a helpdesk", "home": "text.contains('helpdesk') && host != ''",
		"path": "/api/?all=1", "if": "status == 200 && 'v3' in get(body, 'versions', [])", "set": map[string]any{"base_url": "address + '/api'"}}
	if problems := checkMap(t, m, logo); Failed(problems) {
		t.Fatalf("problems: %v", problems)
	}
}

func TestCheckWarns(t *testing.T) {
	cases := []struct {
		name   string
		change func(m map[string]any)
		want   string
	}{
		{"no setup", func(m map[string]any) { delete(m["connection"].(map[string]any), "setup") }, "set up"},
		{"organisational person", func(m map[string]any) {
			m["privacy"].(map[string]any)["classes"].(map[string]any)["assignee_name"] = "organisational"
		}, "person's detail"},
		{"classes differ", func(m map[string]any) {
			actions := m["actions"].(map[string]any)
			actions["list_tickets"].(map[string]any)["classes"] = map[string]any{"status": "organisational"}
			actions["add_comment"].(map[string]any)["classes"] = map[string]any{"comment_id": "identifier", "status": "personal"}
		}, "different classes"},
		{"signature", func(m map[string]any) { m["signature"] = map[string]any{"key_id": "k1", "value": "c2ln"} }, "does not verify"},
	}
	for _, c := range cases {
		m, logo := exampleModule(t)
		c.change(m)
		problems := checkMap(t, m, logo)
		if Failed(problems) || !slices.ContainsFunc(problems, func(p Problem) bool {
			return p.Severity == "warning" && strings.Contains(p.Message, c.want)
		}) {
			t.Errorf("%s: want a warning saying %q, got %v", c.name, c.want, problems)
		}
	}
}

// A WebAssembly module meets the same contract; this incentru checks its description and logo.
func TestCheckRunsAWasmModule(t *testing.T) {
	m, logo := exampleModule(t)
	m["kind"], m["host"] = "wasm", 1.0
	for _, k := range []string{"checks", "test"} {
		delete(m, k)
	}
	m["capabilities"] = []any{"test"}
	for _, a := range m["actions"].(map[string]any) {
		for _, k := range []string{"defaults", "require", "requests", "output"} {
			delete(a.(map[string]any), k)
		}
	}
	raw, _ := json.Marshal(m)
	fsys := fstest.MapFS{"connector.json": {Data: raw}, "logo.svg": {Data: logo}}
	problems := CheckModule(fsys)
	if len(problems) != 1 || !strings.Contains(problems[0].String(), "connector.wasm") {
		t.Fatalf("without its code: %v", problems)
	}
	fsys["connector.wasm"] = &fstest.MapFile{Data: wasmtest.Fixture(t, "hostile")}
	text := fmt.Sprint(CheckModule(fsys))
	for _, want := range []string{`the module's code has the action "spin"`, `the module's code has no action "list_tickets"`,
		"the connector has search: declare it"} {
		if !strings.Contains(text, want) {
			t.Errorf("the check does not say %q: %s", want, text)
		}
	}
	m["test"] = map[string]any{"requests": []any{}}
	raw, _ = json.Marshal(m)
	fsys["connector.json"] = &fstest.MapFile{Data: raw}
	if text := fmt.Sprint(CheckModule(fsys)); !strings.Contains(text, "not test") {
		t.Errorf("a declarative operation in a wasm module: %s", text)
	}
}

func mustParse(t *testing.T, m map[string]any) *Module {
	t.Helper()
	raw, _ := json.Marshal(m)
	mod, err := contract.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return mod
}

func TestBrokenModuleFails(t *testing.T) {
	if !Failed(CheckModule(os.DirFS("testdata/modules/broken"))) {
		t.Fatal("the broken module passed")
	}
}

func TestFormWordsAreChecked(t *testing.T) {
	check := func(schema string, extra string) string {
		t.Helper()
		m, err := contract.Parse([]byte(`{"key":"x","kind":"declarative","language":18,"base_url":"conn.base","actions":{
			"list":{"read_only":true,"input_schema":{"type":"object","properties":{}}},
			"a":{` + extra + `"input_schema":{"type":"object","properties":{"f":` + schema + `}}}},
			"index":{"kinds":[{"kind":"other","label":"Coupons","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.id"}},
				{"kind":"issue","label":"Issues","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.id","ref":"row.number"}}]}}`))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range CheckTasks(m) {
			out = append(out, p.String())
		}
		return strings.Join(out, "\n")
	}
	for _, ok := range []string{
		`{"title":"Coupon","type":"string","x-kind":"other","x-list":"Coupons","x-help":"Pick one."}`,
		`{"title":"Page or post","type":"string","x-kind":["page","post"],"x-more":false}`,
		`{"title":"Kind","type":"string","enum":["a","b"],"x-options":{"a":"First"}}`,
		`{"title":"Kinds","type":"array","items":{"type":"string","enum":["a","b"]},"x-options":{"a":"First"}}`,
		`{"title":"Text","type":"string","x-long":true}`,
		`{"title":"Coupon","type":"string","x-kind":"other","x-list":"Coupons","x-field":"title"}`,
		`{"title":"Issue","type":"integer","x-kind":"issue","x-field":"ref"}`,
	} {
		if got := check(ok, `"about":"Coupons",`); got != "" {
			t.Errorf("%s: %s", ok, got)
		}
	}
	for schema, want := range map[string]string{
		`{"title":"F","x-kind":"colour"}`:                                           "is not a kind from the index",
		`{"title":"F","x-kind":["person","page"]}`:                                  "person stands on its own",
		`{"title":"F","x-kind":"other","x-list":"Vouchers"}`:                        "is not the label of one of the module's lists",
		`{"title":"F","x-kind":"page","x-list":"Coupons"}`:                          "x-kind does not name it",
		`{"title":"F","enum":["a"],"x-options":{"b":"B"}}`:                          "which is not in the enum",
		`{"title":"F","type":"array","items":{"enum":["a"]},"x-options":{"b":"B"}}`: "which is not in the enum",
		`{"title":"F","type":"array","items":{"properties":{"note":{"title":3}}}}`:  "items.properties.note: error: title is a text",
		`{"title":"F","x-kind":"other","x-field":"name"}`:                           "x-field is one of id, email, login, title and ref",
		`{"title":"F","x-kind":"person","x-field":"title"}`:                         "is for things and groups",
		`{"title":"F","x-kind":"other","x-field":"ref"}`:                            `the list "Coupons" does not map ref`,
		`{"title":"F","x-kind":["issue","other"],"x-field":"ref"}`:                  `the list "Coupons" does not map ref`,
		`{"title":"F","x-kind":"page","x-field":"ref"}`:                             "no list to pick from that maps it",
		`{"title":"F","x-more":"yes"}`:                                              "x-more is true or false",
		`{"title":"F","x-help":3}`:                                                  "x-help is a text",
		`{"type":"string","description":"the thing to change"}`:                     "warning: 1 inputs have no title",
		`{"title":"The number that the order has"}`:                                 "is long for a label",
	} {
		if got := check(schema, ""); !strings.Contains(got, want) {
			t.Errorf("%s: want %q, got %q", schema, want, got)
		}
	}
	if got := check(`{"title":"F"}`, `"about":"Vouchers",`); !strings.Contains(got, "about is") {
		t.Errorf("about: %q", got)
	}
}

func TestWhatAThingIsWithinIsChecked(t *testing.T) {
	check := func(props string) string {
		t.Helper()
		m, err := contract.Parse([]byte(`{"key":"x","kind":"declarative","language":19,"base_url":"conn.base","actions":{
			"list":{"read_only":true,"input_schema":{"type":"object","properties":{}}},
			"a":{"input_schema":{"type":"object","properties":{` + props + `}}}},
			"index":{"kinds":[{"kind":"other","label":"Repositories","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.name"}},
				{"kind":"issue","label":"Issues","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.id","ref":"row.number","within":"row.repository"}}]}}`))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range CheckTasks(m) {
			out = append(out, p.String())
		}
		return strings.Join(out, "\n")
	}
	const repository = `"repository":{"title":"Repository","type":"string","x-kind":"other","x-list":"Repositories","x-field":"title"},`
	const issue = `"title":"Issue","type":"integer","x-kind":"issue","x-field":"ref"`
	if got := check(repository + `"issue":{` + issue + `,"x-within":"repository"}`); got != "" {
		t.Errorf("a form that is right: %s", got)
	}
	for props, want := range map[string]string{
		repository + `"issue":{` + issue + `}`:                                                                                           "name the input that holds it in x-within",
		`"issue":{` + issue + `,"x-within":"repository"}`:                                                                                "not the key of another input",
		`"issue":{` + issue + `,"x-within":"issue"}`:                                                                                     "not the key of another input",
		repository + `"issue":{` + issue + `,"x-within":3}`:                                                                              "not the key of another input",
		repository + `"issue":{"title":"Issue","type":"integer","x-within":"repository"}`:                                                "picks a thing or a group",
		repository + `"who":{"title":"Who","type":"string","x-kind":"person","x-within":"repository"}`:                                   "picks a thing or a group",
		repository + `"other":{"title":"Other","type":"string","x-kind":"other","x-within":"repository"}`:                                `the list "Repositories" does not map within`,
		repository + `"page":{"title":"Page","type":"string","x-kind":"page","x-within":"repository"}`:                                   "no list to pick from that maps within",
		`"repository":{"title":"Repositories","type":"array","items":{"type":"string"}},"issue":{` + issue + `,"x-within":"repository"}`: "one text or number",
		repository + `"all":{"title":"All","type":"array","items":{"properties":{"issue":{` + issue + `,"x-within":"repository"}}}}`:     "not for a value inside one",
		`"one":{` + issue + `,"x-within":"two"},"two":{` + issue + `,"x-within":"one"}`:                                                  "in a circle: one, two, one",
	} {
		if got := check(props); !strings.Contains(got, want) {
			t.Errorf("%s: want %q, got %q", props, want, got)
		}
	}
}

func TestScriptSignsNameConnectionFields(t *testing.T) {
	m, logo := exampleModule(t)
	m["language"] = 23
	sign := map[string]any{"is": "a helpdesk", "words": []string{"deskclient"}, "options": map[string]string{"--url": "base_url"}}
	m["script_signs"] = []any{sign}
	if got := checkMap(t, m, logo); Failed(got) {
		t.Fatal(got)
	}
	for k, v := range map[string]any{"words": []string{"ab*"}, "options": map[string]string{"-a": "missing"}, "set": map[string]string{"api_token": "value"}, "is": ""} {
		before := sign[k]
		sign[k] = v
		if !Failed(checkMap(t, m, logo)) {
			t.Error(k)
		}
		sign[k] = before
	}
}
