// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func deskModule(t *testing.T) *Module {
	t.Helper()
	d, err := NewDeclarative([]byte(ownModule))
	if err != nil {
		t.Fatal(err)
	}
	return d.Module()
}

const goodOwn = `{"title":"Reopen a ticket","description":"Open a closed ticket again.","require":["ticket"],
	"input_schema":{"type":"object","properties":{"ticket":{"type":"string","description":"The ticket's number."}},"required":["ticket"]},
	"output_schema":{"type":"object","properties":{"state":{"type":"string"}}},"classes":{"state":"organisational"},
	"requests":[{"name":"q","method":"POST","path":"'/tickets/' + seg(input.ticket) + '/reopen'","json":"{'region': conn.region, 'where': get(conn, 'region', '')}"}],
	"output":"{'state': r.q.body.state}","undo":{"action":"close","input":{"ticket":"input.ticket"}}}`

// withPart is goodOwn with some of its keys changed; null takes one out.
func withPart(t *testing.T, change string) *contract.Action {
	t.Helper()
	a, c := map[string]any{}, map[string]any{}
	if err := json.Unmarshal([]byte(goodOwn), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(change), &c); err != nil {
		t.Fatalf("%v: %s", err, change)
	}
	maps.Copy(a, c)
	maps.DeleteFunc(a, func(_ string, v any) bool { return v == nil })
	raw, _ := json.Marshal(a)
	return ownAction(t, string(raw))
}

func TestCheckAction(t *testing.T) {
	m := deskModule(t)
	problems := CheckAction(m, "reopen", withPart(t, `{}`), nil)
	if Failed(problems) || len(problems) != 1 || !strings.Contains(problems[0].String(), "state") {
		t.Fatalf("a good action has one note, about its class: %v", problems)
	}
	for _, m := range []*Module{builtinModule("http"), hostileConnector(t).Module()} {
		if p := CheckAction(m, "reopen", withPart(t, `{"undo":false,"requests":[{"name":"q","method":"POST","path":"'/x'"}]}`), nil); Failed(p) {
			t.Errorf("%s: %v", m.Key, p)
		}
	}
	other := map[string]*contract.Action{"own_look": withPart(t, `{"read_only":true,"undo":null,"requests":[{"name":"q","path":"'/tickets'"}]}`),
		"own_again": withPart(t, `{"undo":{"action":"own_gone"}}`)}
	for _, change := range []string{`{"undo":{"action":"own_again","input":{"ticket":"input.ticket"}}}`, `{"undo":false,"undo_note":"Close it by hand."}`,
		`{"undo":false,"preview":{"read":"own_look","input":"{}","rows":"[]"}}`} {
		if p := CheckAction(m, "reopen", withPart(t, change), other); Failed(p) {
			t.Errorf("%s: %v", change, p)
		}
	}
	for change, want := range map[string]string{
		`{"undo":null}`:                                      "takes the change back",
		`{"undo":{"action":"own_reopen"}}`:                   "the action itself",
		`{"undo":{"action":"gone"}}`:                         "not an action",
		`{"read_only":true}`:                                 "undo",
		`{"title":""}`:                                       "no title",
		`{"title":"` + strings.Repeat("a", 61) + `"}`:        "at most 60",
		`{"description":"` + strings.Repeat("a", 301) + `"}`: "at most 300",
		`{"description":"a\nb"}`:                             "one line",
		`{"description":"a\u200bb"}`:                         "invisible",
		`{"output":null}`:                                    "what the action returns",
		`{"output":"{'state': conn.nothing}"}`:               "not a field",
		`{"output":"{'state': "}`:                            "does not compile",
		`{"output_schema":{"type":"object","properties":{"colour":{"type":"string"}}}}`: `"colour" holds`,
		`{"output_schema":null}`: "output_schema",
		`{"input_schema":{"type":"object","properties":{"ticket":{"type":"string"}},"required":["ticket"]}}`: "description",
		`{"requests":[{"name":"q","method":"TRACE","path":"'/x'"}]}`:                                         "not a method",
		`{"undo":false,"preview":{"read":"close","input":"{}","rows":"[]"}}`:                                 "only reads",
	} {
		p := CheckAction(m, "reopen", withPart(t, change), other)
		if text := problemText(p); !Failed(p) || !strings.Contains(text, want) {
			t.Errorf("%s: want %q, got %s", change, want, text)
		}
	}
	for _, key := range []string{"", "Reopen", "own_x", "../x", "a/b", "a.b", strings.Repeat("a", 37)} {
		if !Failed(CheckAction(m, key, withPart(t, `{}`), nil)) {
			t.Errorf("the key %q is taken", key)
		}
	}
}

func problemText(ps []Problem) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.String() + "\n")
	}
	return b.String()
}

func TestDescribe(t *testing.T) {
	m := deskModule(t)
	got := Describe(m, withPart(t, `{"requests":[{"name":"q","path":"'/tickets/' + seg(input.ticket)"},
		{"name":"z","method":"post","path":"present(input.ticket) ? '/a' : '/b/' + seg(r.q.body.id)"}]}`), nil)
	want := Plain{Title: "Reopen a ticket", Description: "Open a closed ticket again.", Changes: true,
		Calls: []string{"GET /tickets/{ticket}", "POST /a or /b/{…}"}, Asks: []string{"ticket"}, Gives: []string{"state"}, Undo: "Close a ticket"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestSame(t *testing.T) {
	m := deskModule(t)
	if k := Same(m, "reopen", withPart(t, `{}`)); k != "" {
		t.Errorf("reopen is %q", k)
	}
	if k := Same(m, "list", withPart(t, `{}`)); k != "list" {
		t.Errorf("the same key gives %q", k)
	}
	if k := Same(m, "finish", withPart(t, `{"requests":[{"name":"x","method":"post","path":"'/tickets/' + seg(input.id) + '/close'"}]}`)); k != "close" {
		t.Errorf("the same request gives %q", k)
	}
}
