// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

// seenRun runs the action raw beside the desk integration, which answers with answer, and gives
// what the run was made of.
func seenRun(t *testing.T, raw string, input map[string]any, answer http.HandlerFunc) (*Module, *contract.Action, RunForm, map[string]any) {
	t.Helper()
	srv := httptest.NewServer(answer)
	t.Cleanup(srv.Close)
	base := ownBase(t, srv)
	a := ownAction(t, raw)
	var runs []RunForm
	reg, errs := registryOf(base).WithActions(map[string]map[string]*contract.Action{"desk": {"own_x": a}},
		func(connector, action string, run RunForm) {
			if connector != "desk" || action != "own_x" {
				t.Errorf("told of %s/%s", connector, action)
			}
			runs = append(runs, run)
		})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	c, _ := reg.Get("desk")
	out, err := c.Invoke(context.Background(), Call{Action: "own_x", Input: input, Connection: deskConn(srv)})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("told of %d runs", len(runs))
	}
	return base.Module(), a, runs[0], out
}

func answers(byPath map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, byPath[r.URL.RequestURI()])
	}
}

const ticketAction = `{"title":"Read a ticket","description":"D.","read_only":true,
	"input_schema":{"type":"object","properties":{"ticket":{"type":"integer","title":"Ticket"},"asker":{"type":"string","title":"Asker"}}},
	"requests":[{"name":"t","path":"'/tickets/' + seg(input.ticket)"},
		{"name":"u","path":"'/users/' + seg(item)","for_each":"r.t.body.watchers"}],
	"output":"{'id': r.t.body.id, 'open': r.t.body.state == 'open', 'mine': r.t.body.requester.email == input.asker, 'at': get(r.t.body, 'times.made', ''), 'people': r.u.map(x, x.body.display_name)}"}`

func TestARunIsNotedWithoutWhatItHeld(t *testing.T) {
	m, a, run, _ := seenRun(t, ticketAction, map[string]any{"ticket": 4711.0, "asker": "ion.popescu@firma.example", "Ion Popescu": "x"},
		answers(map[string]string{
			"/api/tickets/4711": `{"id":4711,"state":"open","subject":"Ion Popescu cannot sign in","requester":{"email":"ion.popescu@firma.example","phone":"+40 722 123 456"},
				"times":{"made":"2025-03-04T05:06:07Z"},"watchers":[8101,8102,8103],"ion.popescu":{"id":99}}`,
			"/api/users/8101": `{"display_name":"Maria Ionescu","password":"hunter22"}`,
			"/api/users/8102": `{"display_name":"Dan Marin"}`,
			"/api/users/8103": `{"display_name":"Elena Radu"}`,
		}))
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	for _, held := range []string{"opescu", "firma", "4711", "722", "2025", "810", "Maria", "Marin", "Elena", "hunter", "subject", "phone", "password", "99"} {
		if strings.Contains(string(raw), held) {
			t.Errorf("the note holds %q: %s", held, raw)
		}
	}
	if len(run.Answers["u"]) != 2 || run.Answers["t"][0].Body.Fields["state"].Fixed != "open" || run.Answers["t"][0].Body.Fields["id"].Input != "ticket" {
		t.Fatalf("noted %s", raw)
	}

	s, err := NewSketch(m, a, run, func(s string) bool { return s == "Ada Example" })
	if err != nil {
		t.Fatal(err)
	}
	out := s.Expect.Output
	if out["open"] != true || out["mine"] != true || out["at"] != "2026-01-15T09:00:00Z" || fmt.Sprint(out["people"]) != "[Ben Example Cleo Example]" {
		t.Errorf("expects %v", out)
	}
	if len(s.Responses) != 3 || !strings.HasPrefix(s.Responses[0].Path, "/tickets/10") {
		t.Errorf("answers %+v", s.Responses)
	}
	s.Expect.Output["open"] = false
	if s.Holds(m, a) == nil {
		t.Error("a test that expects something else holds")
	}
}

func TestATestOfAnActionWithPages(t *testing.T) {
	_, a, run, out := seenRun(t, `{"title":"List","description":"D.","read_only":true,
		"requests":[{"name":"q","path":"'/people'","query":{"cursor":"page.cursor"},
			"paginate":{"type":"cursor","items":"resp.body.people","next":"resp.body.next"}}],
		"output":"{'logins': r.q.items.map(x, x.login), 'more': r.q.more}"}`, map[string]any{},
		answers(map[string]string{
			"/api/people":           `{"people":[{"login":"ipopescu"},{"login":"mionescu"},{"login":"dmarin"}],"next":"c2"}`,
			"/api/people?cursor=c2": `{"people":[{"login":"eradu"}],"next":null}`,
		}))
	if fmt.Sprint(out["logins"]) != "[ipopescu mionescu dmarin eradu]" {
		t.Fatalf("the run gave %v", out)
	}
	m, _ := NewDeclarative([]byte(ownModule))
	s, err := NewSketch(m.Module(), a, run, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(s.Expect.Output["logins"]) != "[Example 2 Example 3]" || len(s.Responses) != 2 {
		t.Errorf("%+v", s)
	}
}

// An answer keyed by the people's logins keeps none of them, and a test that needs them isn't made.
func TestNamesUsedAsKeysAreDropped(t *testing.T) {
	m, a, run, _ := seenRun(t, `{"title":"List","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/people'"}],
		"output":"{'first': r.q.body.users[r.q.body.order[0]].role}"}`, map[string]any{},
		answers(map[string]string{"/api/people": `{"order":["ipopescu"],"users":{"ipopescu":{"role":"admin"}}}`}))
	if raw, _ := json.Marshal(run); strings.Contains(string(raw), "popescu") {
		t.Errorf("noted %s", raw)
	}
	if _, err := NewSketch(m, a, run, nil); !errors.Is(err, ErrNoSketch) {
		t.Errorf("a test was made: %v", err)
	}
}

// What the recorder cannot take is left out, and the run goes on.
func TestNotingNeverFailsARun(t *testing.T) {
	var none *ownForms
	none.saw("x", false, map[string]any{})
	f := newOwnForms(ownAction(t, ticketAction), map[string]any{"ticket": struct{}{}})
	deep := any("x")
	for range 100 {
		deep = map[string]any{"id": deep}
	}
	f.saw("t", false, map[string]any{"status": "?", "body": deep})
	f.saw("t", false, map[string]any{"body": make(chan int)})
	if _, ok := f.done(); !ok {
		t.Error("nothing noted")
	}
}
