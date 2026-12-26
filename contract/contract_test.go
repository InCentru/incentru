// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestParseReadsEveryLanguageVersion(t *testing.T) {
	for _, raw := range []string{
		`{"key":"x","kind":"declarative","language":1,"base_url":"conn.base"}`,
		`{"$schema":"https://example.org/connector.schema.json","key":"x","kind":"declarative","language":2,"base_url":"conn.base",
			"retry":{},"actions":{"a":{"requests":[{"path":"'/x'","paginate":{"type":"page","items":"resp.body"}}]}}}`,
		`{"key":"x","kind":"declarative","language":3,"base_url":"conn.base","actions":{
			"r":{"read_only":true},"a":{"undo":"b","undo_note":"Run b.","preview":{"read":"r","input":"{}"}},"b":{},"c":{"undo":false}}}`,
		`{"key":"x","kind":"declarative","language":4,"base_url":"conn.base","translations":{"ro":{"a":"b"}}}`,
		`{"key":"x","kind":"declarative","language":5,"base_url":"conn.base","actions":{"list":{"read_only":true}},
			"index":{"kinds":[{"kind":"order","label":"Orders","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.number"},
			"facts":[{"label":"Total","value":"row.total"}],"links":[{"label":"Customer","kind":"person","value":"row.email"}]}]}}`,
		`{"key":"x","kind":"declarative","language":9,"base_url":"conn.base","actions":{
			"create":{"undo":{"action":"delete","input":{"id":"out.id"}}},"delete":{}}}`,
	} {
		if _, err := Parse([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestParseRefusesANewerLanguageWithAVersionError(t *testing.T) {
	_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":20,"base_url":"conn.base","stream":{"a":1}}`))
	var ve *VersionError
	if !errors.As(err, &ve) || ve.Version != 20 || ve.Min != MinLanguage || ve.Max != LanguageVersion {
		t.Fatalf("err: %v", err)
	}
	if want := "the module is written in declarative language 20, and this incentru reads declarative languages 1 to 19: update incentru to run it"; err.Error() != want {
		t.Fatalf("message: %q", err.Error())
	}
	if _, err := Parse([]byte(`{"contract":2,"key":"x","new":true}`)); !errors.As(err, &ve) {
		t.Fatalf("contract: %v", err)
	}
}

func TestSignInWithIsForTheRequestsOfTest(t *testing.T) {
	module := func(language, rest string) string {
		return `{"key":"x","kind":"declarative","language":` + language + `,"base_url":"conn.base",` + rest + `}`
	}
	const request = `{"requests":[{"path":"'/x'","sign_in_with":{"scope":"'a'"}}]}`
	if _, err := Parse([]byte(module("16", `"test":`+request))); err != nil {
		t.Error(err)
	}
	for want, raw := range map[string]string{
		`sign_in_with needs "language": 16`:                               module("15", `"test":`+request),
		`action "a": request 1: sign_in_with is for the requests of test`: module("16", `"actions":{"a":`+request+`}`),
		`auth 1: login: sign_in_with is for the requests of test`:         module("16", `"auth":[{"type":"session","login":{"path":"'/l'","sign_in_with":{"a":"'b'"}}}]`),
		`test: request 1: sign_in_with names at least one value`:          module("16", `"test":{"requests":[{"path":"'/x'","sign_in_with":{}}]}`),
	} {
		if _, err := Parse([]byte(raw)); err == nil || err.Error() != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
}

func TestParseRefusesLanguage2KeysInALanguage1Module(t *testing.T) {
	for feature, raw := range map[string]string{
		"paginate":         `"actions":{"a":{"requests":[{"path":"'/x'","paginate":{"type":"page","items":"resp.body"}}]}}`,
		"for_each":         `"actions":{"a":{"requests":[{"path":"'/x'","for_each":"[1]"}]}}`,
		"retry":            `"retry":{}`,
		"client_cert":      `"client_cert":"conn.cert"`,
		`auth type "hmac"`: `"auth":[{"type":"hmac"}]`,
		"form":             `"test":{"requests":[{"path":"'/x'","form":{}}]}`,
	} {
		_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":1,"base_url":"conn.base",` + raw + `}`))
		if err == nil || err.Error() != feature+` needs "language": 2` {
			t.Errorf("%s: %v", feature, err)
		}
	}
}

func TestParseRefusesValuesOverTheLanguagesLimits(t *testing.T) {
	for want, req := range map[string]string{
		"give one":         `{"json":"{}","body":"'x'","content_type":"text/plain"}`,
		"content_type":     `{"body":"'x'"}`,
		"max_items":        `{"for_each":"[1]","max_items":5000}`,
		"concurrency":      `{"for_each":"[1]","concurrency":64}`,
		"go with for_each": `{"concurrency":2}`,
		"paginate type":    `{"paginate":{"type":"scroll","items":"resp.body"}}`,
		"needs next":       `{"paginate":{"type":"cursor","items":"resp.body"}}`,
		"max_pages":        `{"paginate":{"type":"page","items":"resp.body","max_pages":2000}}`,
		"unknown response": `{"response":"yaml"}`,
	} {
		_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":2,"base_url":"conn.base","actions":{"a":{"requests":[` + req + `]}}}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := Parse([]byte(`{"key":"x","language":2,"retry":{"max_retries":9}}`)); err == nil {
		t.Error("max_retries 9 parsed")
	}
}

func TestLoadReadsAWasmModulesCode(t *testing.T) {
	manifest := `{"contract":1,"kind":"wasm","host":1,"key":"example","name":"Example","version":"1.0.0","connection":{"fields":[]},"privacy":{},"actions":{}}`
	fsys := fstest.MapFS{"m/connector.json": {Data: []byte(manifest)}}
	if _, err := Load(fsys, "m"); err == nil || !strings.Contains(err.Error(), WasmFile) {
		t.Fatalf("without %s: %v", WasmFile, err)
	}
	fsys["m/connector.wasm"] = &fstest.MapFile{Data: []byte("\x00asm\x01\x00\x00\x00")}
	m, err := Load(fsys, "m")
	if err != nil || len(m.Wasm()) != 8 {
		t.Fatalf("with it: %v %d", err, len(m.Wasm()))
	}
	fsys["m/connector.wasm"] = &fstest.MapFile{Data: make([]byte, MaxWasm+1)}
	if _, err := Load(fsys, "m"); err == nil {
		t.Fatal("an oversized module loaded")
	}
}

func TestParseChecksRecommendations(t *testing.T) {
	const conn = `"connection":{"fields":[{"key":"region"},{"key":"token","secret":true}]}`
	ok := `{"key":"x",` + conn + `,"recommendations":[{"key":"region","message":"Choose the region.","field":"region","when":"empty"},
		{"key":"legacy","message":"Move off the legacy region.","field":"region","when":"equals","value":"old"},
		{"key":"token","message":"Add a token.","field":"token","when":"empty"}]}`
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatal(err)
	}
	for want, rec := range map[string]string{
		"has no key":       `{"message":"m","field":"region","when":"empty"}`,
		"lower case":       `{"key":"Region","message":"m","field":"region","when":"empty"}`,
		"has no message":   `{"key":"r","field":"region","when":"empty"}`,
		"names no setting": `{"key":"r","message":"m","when":"empty"}`,
		"when is":          `{"key":"r","message":"m","field":"region","when":"later"}`,
		"needs a value":    `{"key":"r","message":"m","field":"region","when":"equals"}`,
		"has no setting":   `{"key":"r","message":"m","field":"zone","when":"empty"}`,
		"is a secret":      `{"key":"r","message":"m","field":"token","when":"equals","value":"x"}`,
		"is there twice":   `{"key":"r","message":"m","field":"region","when":"set"},{"key":"r","message":"m","field":"region","when":"empty"}`,
	} {
		_, err := Parse([]byte(`{"key":"x",` + conn + `,"recommendations":[` + rec + `]}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestParseChecksTasks(t *testing.T) {
	const acts = `"actions":{"search":{},"unlock":{}}`
	ok := `{"key":"x",` + acts + `,"tasks":[{"key":"unlock","title":"Unlock an account","request":"In {system}, unlock the account of Jane Doe.","actions":["search","unlock"]}]}`
	m, err := Parse([]byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tasks) != 1 || m.Tasks[0].Title != "Unlock an account" {
		t.Fatalf("tasks: %+v", m.Tasks)
	}
	for want, task := range map[string]string{
		"is there twice":     `{"key":"a","title":"t","request":"r"},{"key":"a","title":"t","request":"r"}`,
		"has no action":      `{"key":"a","title":"t","request":"r","actions":["delete"]}`,
		"only placeholder":   `{"key":"a","title":"t","request":"In {system}, find {user}."}`,
		"longer than 60":     `{"key":"a","title":"` + strings.Repeat("x", 61) + `","request":"r"}`,
		"lower-case letters": `{"key":"Unlock","title":"t","request":"r"}`,
		"has no request":     `{"key":"a","title":"t"}`,
	} {
		_, err := Parse([]byte(`{"key":"x",` + acts + `,"tasks":[` + task + `]}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestParseRefusesAnUnknownCheckCode(t *testing.T) {
	ok := `{"key":"x","kind":"declarative","language":1,"base_url":"conn.base","checks":[{"if":"false","code":"transient"}],` +
		`"actions":{"a":{"requests":[{"path":"'/x'","after":[{"if":"false","code":"conflict"}]}]}}}`
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatalf("known codes: %v", err)
	}
	_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":1,"base_url":"conn.base","actions":{"a":{"checks":[{"if":"false","code":"gone"}]}}}`))
	if err == nil || !strings.Contains(err.Error(), `unknown check code "gone"`) {
		t.Fatalf("err: %v", err)
	}
}

func TestParseChecksRecommendedPrivacy(t *testing.T) {
	ok := `{"key":"x","kind":"declarative","language":2,"base_url":"conn.base","privacy":{"preset":"hide-personal",
		"defaults":{"text":{"rule":"real","why":"Posts are public."}},
		"controls":[{"key":"pages","title":"Pages","fields":["body"],"rules":["standin","real"],"default":"real"}]}}`
	m, err := Parse([]byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if m.Privacy.Preset != "hide-personal" || m.Privacy.Defaults["text"].Rule != "real" || m.Privacy.Controls[0].Default != "real" {
		t.Fatalf("privacy: %+v", m.Privacy)
	}
	for name, privacy := range map[string]string{
		"show everything":     `{"preset":"show-everything"}`,
		"personal default":    `{"defaults":{"personal":{"rule":"real","why":"x"}}}`,
		"summary on ids":      `{"defaults":{"identifier":{"rule":"summary","why":"x"}}}`,
		"no why":              `{"defaults":{"text":{"rule":"real"}}}`,
		"default not offered": `{"controls":[{"key":"p","title":"P","fields":["body"],"rules":["standin"],"default":"real"}]}`,
		"hints recommended":   `{"controls":[{"key":"p","title":"P","fields":["email"],"rules":["standin","hints"],"default":"hints"}]}`,
		"hints on text": `{"classes":{"body":"text"},
			"controls":[{"key":"p","title":"P","fields":["body"],"rules":["standin","hints"]}]}`,
		"hints as a class default": `{"defaults":{"identifier":{"rule":"hints","why":"x"}}}`,
		"hints on text defaults":   `{"defaults":{"text":{"rule":"hints","why":"x"}}}`,
	} {
		raw := `{"key":"x","kind":"declarative","language":2,"base_url":"conn.base","privacy":` + privacy + `}`
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestParseAcceptsAControlOfferingHints(t *testing.T) {
	raw := `{"key":"x","kind":"declarative","language":2,"base_url":"conn.base","privacy":{
		"classes":{"username":"identifier"},
		"controls":[{"key":"signups","title":"Sign-ups","fields":["username","email"],"rules":["standin","hints","real"]}]}}`
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Privacy.Controls[0].Rules; !slices.Equal(got, []string{"standin", "hints", "real"}) {
		t.Fatalf("rules: %v", got)
	}
}

func TestParseReadsConnectionGuidance(t *testing.T) {
	raw := `{"key":"x","kind":"declarative","language":2,"base_url":"conn.site_url","connection":{
		"fields":[{"key":"site_url","label":"Site address","help":"h","type":"url"},
			{"key":"token","label":"Token","help":"h","secret":true,"where":"Profile → Tokens",
			 "link":{"label":"Create one","url":"{site_url}/profile/tokens"}}],
		"problems":{"denied":{"title":"Example refused the token.","fix":"Create a new one."}},
		"sign_in":{"authorize_url":"{site_url}/oauth/authorize","token_url":"{site_url}/oauth/token",
			"client_id":"incentru","scopes":["read"],"store":{"refresh_token":"token"}}}}`
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := m.Field("token")
	if f.Where != "Profile → Tokens" || f.Link == nil || f.Link.URL != "{site_url}/profile/tokens" {
		t.Fatalf("field: %+v", f)
	}
	if m.Connection.Problems["denied"].Fix != "Create a new one." {
		t.Fatalf("problems: %+v", m.Connection.Problems)
	}
	if s := m.Connection.SignIn; s == nil || s.Store["refresh_token"] != "token" || s.Scopes[0] != "read" {
		t.Fatalf("sign_in: %+v", s)
	}
}

func TestUndoKeepsItsJSONForm(t *testing.T) {
	m, err := Parse([]byte(`{"key":"x","kind":"declarative","language":3,"base_url":"conn.base",
		"actions":{"a":{"undo":"b"},"b":{"undo":false},"c":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m.Actions["a"].Undo, Undo{Action: "b"}) || !reflect.DeepEqual(m.Actions["b"].Undo, Undo{Never: true}) ||
		!m.Actions["c"].Undo.IsZero() {
		t.Fatalf("undo: %+v", m.Actions)
	}
	out, err := json.Marshal(m.Actions)
	if err != nil || !strings.Contains(string(out), `"a":{"undo":"b"}`) || !strings.Contains(string(out), `"b":{"undo":false}`) ||
		strings.Contains(string(out), `"c":{"undo"`) {
		t.Fatalf("%s %v", out, err)
	}
	m, err = Parse([]byte(`{"key":"x","kind":"declarative","language":9,"base_url":"conn.base",
		"actions":{"create":{"undo":{"action":"delete","input":{"id":"out.id"}}},"delete":{}}}`))
	if err != nil || !reflect.DeepEqual(m.Actions["create"].Undo, Undo{Action: "delete", Input: map[string]string{"id": "out.id"}}) {
		t.Fatalf("%+v %v", m, err)
	}
	out, err = json.Marshal(m.Actions["create"])
	if err != nil || !strings.Contains(string(out), `"undo":{"action":"delete","input":{"id":"out.id"}}`) {
		t.Fatalf("%s %v", out, err)
	}
}

func TestParseReadsAlwaysApprove(t *testing.T) {
	for _, raw := range []string{
		`{"key":"x","kind":"declarative","language":3,"base_url":"conn.base","actions":{"a":{"always_approve":true}}}`,
		`{"key":"x","kind":"wasm","actions":{"a":{"always_approve":true}}}`,
	} {
		m, err := Parse([]byte(raw))
		if err != nil || !m.Actions["a"].AlwaysApprove {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestParseRefusesBadUndoAndPreviewKeys(t *testing.T) {
	for want, actions := range map[string]string{
		`preview needs "language": 3`:                         `"language":2,"actions":{"a":{"preview":{}}}`,
		`undo needs "language": 3`:                            `"language":1,"actions":{"a":{"undo":false}}`,
		`undo_note needs "language": 3`:                       `"actions":{"a":{"undo_note":"x"}}`,
		`undo names the action itself`:                        `"language":3,"actions":{"a":{"undo":"a"}}`,
		`not an action of the module`:                         `"language":3,"actions":{"a":{"undo":"zz"}}`,
		`which is not read_only`:                              `"language":3,"actions":{"a":{"preview":{"read":"b"}},"b":{}}`,
		`preview input needs a read`:                          `"language":3,"actions":{"a":{"preview":{"input":"{}"}}}`,
		`not read_only ones`:                                  `"language":3,"actions":{"a":{"read_only":true,"undo":false}}`,
		`undo is the key`:                                     `"language":3,"actions":{"a":{"undo":true}}`,
		`always_approve needs "language": 3`:                  `"language":2,"actions":{"a":{"always_approve":true}}`,
		`always_approve is for actions that change something`: `"language":3,"actions":{"a":{"read_only":true,"always_approve":true}}`,
		`undo input needs "language": 9`:                      `"language":8,"actions":{"a":{"undo":{"action":"b","input":{"id":"out.id"}}},"b":{}}`,
		`undo needs "action"`:                                 `"language":9,"actions":{"a":{"undo":{"input":{"id":"out.id"}}}}`,
		`unknown field`:                                       `"language":9,"actions":{"a":{"undo":{"action":"b","what":1}},"b":{}}`,
	} {
		_, err := Parse([]byte(`{"key":"x","kind":"declarative","base_url":"conn.base",` + actions + `}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", actions, err)
		}
	}
}

func TestOutsideAndLeftWithAccessNeedLanguage12(t *testing.T) {
	const module = `{"key":"x","kind":"declarative","language":%s,"base_url":"conn.base","actions":{"people":{"title":"People","read_only":true,"requests":[{"path":"'/p'"}]}},%s}`
	for name, part := range map[string]string{
		"outside": `"index":{"kinds":[{"kind":"person","label":"People","action":"people","rows":"out.rows","fields":{"id":"row.id","title":"row.name","outside":"row.role == 'customer'"}}]}`,
		"a watch": `"watches":[{"key":"left","title":"Left","topic":"left_with_access","read":{"action":"people"},"says":"{count} on {system}"}]`,
	} {
		m, err := Parse([]byte(strings.NewReplacer("%s,\"base", "12,\"base", "%s}", part+"}").Replace(module)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if need, _ := m.LanguageNeeded(); need != AccessLanguage {
			t.Errorf("%s needs language %d", name, need)
		}
	}
}

func TestAPartialIndexEntryNeedsLanguage15(t *testing.T) {
	m, err := Parse([]byte(`{"key":"x","kind":"declarative","language":15,"base_url":"conn.base","actions":{"events":{"title":"Events","read_only":true,"requests":[{"path":"'/e'"}]}},
		"index":{"kinds":[{"kind":"event","label":"Events","action":"events","rows":"out.rows","partial":"true","fields":{"id":"row.id","title":"row.name"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if need, _ := m.LanguageNeeded(); need != PartialLanguage {
		t.Errorf("needs language %d", need)
	}
}

func TestAnIndexEntrysEveryNeedsLanguage17(t *testing.T) {
	module := func(language, every string) string {
		return `{"key":"x","kind":"declarative","language":` + language + `,"base_url":"conn.base","actions":{"tables":{"title":"Tables","read_only":true,"requests":[{"path":"'/t'"}]}},
		"index":{"kinds":[{"kind":"other","label":"Tables","action":"tables","rows":"out.rows","every":"` + every + `","fields":{"id":"row.id","title":"row.name"}}]}}`
	}
	m, err := Parse([]byte(module("17", "24h")))
	if err != nil {
		t.Fatal(err)
	}
	if need, _ := m.LanguageNeeded(); need != EveryLanguage || m.Index.Kinds[0].Interval() != 24*time.Hour {
		t.Errorf("needs language %d, every %v", need, m.Index.Kinds[0].Interval())
	}
	if _, err := Parse([]byte(module("16", "24h"))); err == nil || !strings.Contains(err.Error(), `an index entry's every needs "language": 17`) {
		t.Errorf("language 16: %v", err)
	}
	for _, every := range []string{"daily", "10m", "169h", "-24h"} {
		if _, err := Parse([]byte(module("17", every))); err == nil || !strings.Contains(err.Error(), "from 15m to 168h") {
			t.Errorf("every %s: %v", every, err)
		}
	}
}

func TestRefAndTheFieldsThatSendANameNeedLanguage18(t *testing.T) {
	module := func(language, kind, fields, input string) string {
		return `{"key":"x","kind":"declarative","language":` + language + `,"base_url":"conn.base","actions":{"list":{"title":"List","read_only":true,"requests":[{"path":"'/t'"}],
		"input_schema":{"type":"object","properties":{"f":` + input + `}}}},
		"index":{"kinds":[{"kind":"` + kind + `","label":"Things","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.name"` + fields + `}}]}}`
	}
	for _, c := range []struct{ fields, input, feature string }{
		{`,"ref":"row.number"`, `{}`, "an index entry's ref"},
		{``, `{"x-kind":"issue","x-field":"title"}`, "x-field title"},
		{``, `{"x-kind":"issue","x-field":"ref"}`, "x-field ref"},
		{``, `{"type":"array","items":{"properties":{"g":{"x-kind":"issue","x-field":"ref"}}}}`, "x-field ref"},
	} {
		if _, err := Parse([]byte(module("17", "issue", c.fields, c.input))); err == nil || !strings.Contains(err.Error(), c.feature+` needs "language": 18`) {
			t.Errorf("language 17, %s: %v", c.feature, err)
		}
		if _, err := Parse([]byte(module("18", "issue", c.fields, c.input))); err != nil {
			t.Errorf("language 18, %s: %v", c.feature, err)
		}
	}
	if _, err := Parse([]byte(module("17", "issue", "", `{"x-kind":"issue","x-field":"id"}`))); err != nil {
		t.Errorf("x-field id: %v", err)
	}
	if _, err := Parse([]byte(module("18", "person", `,"ref":"row.number"`, `{}`))); err == nil || !strings.Contains(err.Error(), `unknown field "ref"`) {
		t.Errorf("a person's ref: %v", err)
	}
}

func TestWithinNeedsLanguage19(t *testing.T) {
	module := func(language, kind, fields, input string) string {
		return `{"key":"x","kind":"declarative","language":` + language + `,"base_url":"conn.base","actions":{"list":{"title":"List","read_only":true,"requests":[{"path":"'/t'"}],
		"input_schema":{"type":"object","properties":{"f":` + input + `}}}},
		"index":{"kinds":[{"kind":"` + kind + `","label":"Things","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.name"` + fields + `}}]}}`
	}
	for _, c := range []struct{ fields, input, feature string }{
		{`,"ref":"row.number","within":"row.repository"`, `{}`, "an index entry's within"},
		{``, `{"x-kind":"issue","x-within":"g"}`, "x-within"},
		{``, `{"type":"array","items":{"properties":{"g":{"x-within":"h"}}}}`, "x-within"},
	} {
		if _, err := Parse([]byte(module("18", "issue", c.fields, c.input))); err == nil || !strings.Contains(err.Error(), c.feature+` needs "language": 19`) {
			t.Errorf("language 18, %s: %v", c.feature, err)
		}
		if _, err := Parse([]byte(module("19", "issue", c.fields, c.input))); err != nil {
			t.Errorf("language 19, %s: %v", c.feature, err)
		}
	}
	if _, err := Parse([]byte(module("19", "person", `,"within":"row.team"`, `{}`))); err == nil || !strings.Contains(err.Error(), `unknown field "within"`) {
		t.Errorf("a person's within: %v", err)
	}
}
