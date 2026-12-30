// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/rules"
)

const (
	countTickets = `{"title":"Count tickets","description":"Says how many tickets there are.","read_only":true,"input_schema":{"type":"object","properties":{}},` +
		`"requests":[{"name":"t","method":"GET","path":"'/tickets/count'"}],"output":"{'count': r.t.body.count}",` +
		`"output_schema":{"type":"object","properties":{"count":{"type":"integer"}}},"classes":{"count":"text"}}`
	reopenTicket = `{"title":"Reopen a ticket","description":"Opens a closed ticket again.","input_schema":{"type":"object","properties":{"id":{"type":"integer","description":"The ticket's number."}},"required":["id"]},"require":["id"],` +
		`"requests":[{"name":"t","method":"PATCH","path":"'/tickets/' + seg(input.id)","json":"{'state': 'open'}"}],"output":"{'ok': true}",` +
		`"output_schema":{"type":"object","properties":{"ok":{"type":"boolean"}}},"classes":{"ok":"text"},"undo":false}`
)

type addRig struct {
	cfg     Config
	st      *approval.Store
	store   extras.Store
	notes   []extras.Said
	refused []string
	hits    []string
}

// addConfig is an http connection, api, whose AI tool may ask for actions.
func addConfig(t *testing.T, l locks.Locks) *addRig {
	t.Helper()
	r := &addRig{st: approvals(t), store: extras.Store{Dir: t.TempDir()}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.hits = append(r.hits, q.Method+" "+q.URL.Path)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	r.cfg = httpConfig(srv, l, "")
	r.cfg.Approvals = r.st
	r.cfg.AddActions = &AddActions{Store: r.store,
		Note:    func(_, _ string, said extras.Said) { r.notes = append(r.notes, said) },
		Refused: func(lock, _ string) { r.refused = append(r.refused, lock) }}
	return r
}

func (r *addRig) waiting(t *testing.T) (out []*approval.Change) {
	t.Helper()
	list, err := r.st.List()
	if err != nil {
		t.Fatal(err)
	}
	for i := range list {
		if list[i].State == approval.Pending {
			out = append(out, &list[i])
		}
	}
	return out
}

func ask(id int, key, action string) string {
	return call(id, ToolAddAction, fmt.Sprintf(`{"connection":"api","need":"what is missing","key":%q,"action":%s}`, key, action))
}

func TestAddActionWaitsForTheUserWhateverTheLocksSay(t *testing.T) {
	for _, l := range []locks.Locks{{}, {ApproveChanges: true}} {
		r := addConfig(t, l)
		got := stepSession(t, r.cfg, initialize, listTools,
			call(3, ToolAddAction, `{"connection":"api","need":"count the tickets"}`),
			ask(4, "count_tickets", countTickets),
			ask(5, "own_count_tickets", countTickets))
		if _, ok := hints(t, got[2])[ToolAddAction]; !ok {
			t.Error("the tool isn't offered")
		}
		if text, isErr := resultText(t, got[3]); isErr || !strings.Contains(text, "Write the action as a JSON object") || len(r.notes) != 1 {
			t.Errorf("guide: %q, notes %v", text, r.notes)
		}
		if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "Not added yet") {
			t.Errorf("draft: %q", text)
		}
		list := r.waiting(t)
		if len(list) != 1 || list[0].Preview == nil || !list[0].Preview.Own || list[0].Tool != ToolAddAction {
			t.Fatalf("the same draft twice waits as %+v", list)
		}
		if kept, _ := r.store.List(); len(kept) != 0 || len(r.hits) != 0 {
			t.Errorf("before the yes: kept %v, calls %v", kept, r.hits)
		}
	}
}

func TestTheRecordTellsOfAnActionThatWasAskedFor(t *testing.T) {
	r := addConfig(t, locks.Locks{ReadOnly: true})
	_, open := recorded(t, &r.cfg)
	if err := r.store.Save("http", "kept_already", json.RawMessage(countTickets)); err != nil {
		t.Fatal(err)
	}
	stepSession(t, r.cfg, initialize,
		call(2, ToolAddAction, `{"connection":"api","need":"count the tickets"}`),
		ask(3, "count_tickets", countTickets),
		ask(4, "reopen_ticket", reopenTicket),
		ask(5, "kept_already", countTickets))
	s := open()
	if got, want := told(s), "prep api\nasked api\nrefused api lock\nchanged api"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if a := s.Steps[1]; a.Approval == "" || a.Title != "Add an action" || s.Steps[3].Found == nil || *s.Steps[3].Found != 0 {
		t.Fatalf("%+v", s.Steps)
	}
}

func TestAddActionReadsAnActionThatIsKept(t *testing.T) {
	r := addConfig(t, locks.Locks{})
	if err := r.store.Save("http", "count_tickets", json.RawMessage(countTickets)); err != nil {
		t.Fatal(err)
	}
	got := stepSession(t, r.cfg, initialize, ask(2, "count_tickets", countTickets))
	if text, isErr := resultText(t, got[2]); isErr || !strings.HasPrefix(text, "Kept.") || len(r.waiting(t)) != 0 {
		t.Errorf("%q, waiting %v", text, r.waiting(t))
	}
}

func TestAddActionRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		locks       locks.Locks
		change      func(*Config)
		key, action string
		want        string
		refused     []string
	}{
		"a placeholder":            {key: "x", action: strings.Replace(countTickets, "Says how many", "About [email 1]:", 1), want: "holds a placeholder"},
		"a change under read_only": {locks: locks.Locks{ReadOnly: true}, key: "reopen", action: reopenTicket, want: "allows only reads", refused: []string{locks.ReadOnly}},
		"no approval store":        {change: func(c *Config) { c.Approvals = nil }, key: "x", action: countTickets, want: "cannot keep it for approval"},
		"a reading action that changes": {key: "x", action: strings.Replace(countTickets, `"GET"`, `"POST"`, 1),
			want: "Correct it and send it again"},
		"another server": {key: "x", action: strings.Replace(countTickets, "'/tickets/count'", "'https://example.org/'", 1),
			want: "Correct it and send it again"},
	} {
		r := addConfig(t, tc.locks)
		if tc.change != nil {
			tc.change(&r.cfg)
		}
		got := stepSession(t, r.cfg, initialize, ask(2, tc.key, tc.action))
		if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, tc.want) {
			t.Errorf("%s: %q", name, text)
		}
		if len(r.waiting(t)) != 0 || !slices.Equal(r.refused, tc.refused) {
			t.Errorf("%s: waiting %v, refused %v", name, r.waiting(t), r.refused)
		}
	}
	r := addConfig(t, locks.Locks{ReadOnly: true})
	got := stepSession(t, r.cfg, initialize, ask(2, "count_tickets", countTickets))
	if text, _ := resultText(t, got[2]); !strings.Contains(text, "Not added yet") {
		t.Errorf("a reading action under read_only: %q", text)
	}
}

func TestAddActionIsNotOfferedToManagedMachinesOrUnderRules(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"enrolled": func(c *Config) { c.NodeID = "n1" },
		"rules": func(c *Config) {
			c.Rules = rules.Fixed(&contract.RulesDocument{
				People:  []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Nodes: []string{"laptop"}}},
				Systems: []contract.RuleSystem{{ID: "c1", Name: "api", Integration: "http"}},
				Rules:   []contract.Rule{priya("c1", contract.LevelChange)}}, "laptop")
		},
		"nothing to keep them in": func(c *Config) { c.AddActions = nil },
	} {
		r := addConfig(t, locks.Locks{})
		change(&r.cfg)
		got := stepSession(t, r.cfg, initialize, listTools, ask(3, "count_tickets", countTickets))
		if _, ok := hints(t, got[2])[ToolAddAction]; ok {
			t.Errorf("%s: offered", name)
		}
		if len(r.waiting(t)) != 0 {
			t.Errorf("%s: %v waits", name, got[3])
		}
	}
}

func TestAddActionLimitsOfASession(t *testing.T) {
	r := addConfig(t, locks.Locks{})
	items := []any{initialize}
	for i := range maxNotes + 2 {
		items = append(items, call(10+i, ToolAddAction, `{"connection":"api","need":"count the tickets"}`))
	}
	for i := range maxDrafts + 1 {
		items = append(items, ask(100+i, fmt.Sprintf("count_%d", i), countTickets))
	}
	items = append(items, ask(200, "count_0", countTickets))
	got := stepSession(t, r.cfg, items...)
	if text, _ := resultText(t, got[float64(100+maxDrafts)]); !strings.Contains(text, "5 actions already") || len(r.waiting(t)) != maxDrafts {
		t.Errorf("%q, %d wait", text, len(r.waiting(t)))
	}
	if text, _ := resultText(t, got[200]); strings.Contains(text, "actions already") {
		t.Errorf("a draft the user has already: %q", text)
	}
	if len(r.notes) != maxNotes {
		t.Errorf("%d notes", len(r.notes))
	}
}

// What the AI tool says is missing never changes the answer, whether it holds a hidden value or a
// guess at one, and the value is not kept.
func TestAddActionNeedConfirmsNoGuess(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	cfg.Approvals = approvals(t)
	var notes []extras.Said
	cfg.AddActions = &AddActions{Store: extras.Store{Dir: t.TempDir()}, Note: func(_, _ string, s extras.Said) { notes = append(notes, s) }}
	need := func(id int, who string) string {
		return call(id, ToolAddAction, `{"connection":"crm","need":"write to `+who+`"}`)
	}
	got := stepSession(t, cfg, initialize, call(2, "read_crm__find", find), need(3, "bob@example.com"), need(4, "nobody@example.org"))
	a, _ := resultText(t, got[3])
	b, _ := resultText(t, got[4])
	if a != b || a == "" {
		t.Errorf("the answers differ:\n%s\n%s", a, b)
	}
	for _, n := range notes {
		if strings.Contains(n.Need, "bob@example.com") {
			t.Errorf("kept %q", n.Need)
		}
	}
}

// An added action that changes something is one tool that waits as a change, on a connection whose
// own request action is offered as a reading and a changing half.
func TestAnAddedChangeHasNoReadingHalf(t *testing.T) {
	r := addConfig(t, locks.Locks{ApproveChanges: true})
	if err := r.store.Save("http", "reopen_ticket", json.RawMessage(reopenTicket)); err != nil {
		t.Fatal(err)
	}
	reg, left := extras.Apply(r.cfg.Registry, r.store.Dir)
	if len(left) != 0 {
		t.Fatal(left)
	}
	r.cfg.Registry = reg
	got := stepSession(t, r.cfg, initialize, listTools,
		call(3, "read_api__own_reopen_ticket", `{"input":{"id":1}}`),
		call(4, "api__own_reopen_ticket", `{"input":{"id":1}}`))
	tools := hints(t, got[2])
	if _, ok := tools["read_api__own_reopen_ticket"]; ok {
		t.Error("offered as a reading tool")
	}
	if _, ok := tools["api__own_reopen_ticket"]; !ok {
		t.Errorf("not offered: %v", tools)
	}
	if raw, _ := json.Marshal(got[2]); !strings.Contains(string(raw), ownAction) {
		t.Error("its description doesn't say who made it")
	}
	list := r.waiting(t)
	if len(list) != 1 || !list[0].Own || len(r.hits) != 0 {
		t.Errorf("waiting %+v, calls %v, answers %v %v", list, r.hits, got[3], got[4])
	}
}

// The examples people and AI tools copy are actions that can be added.
func TestTheExamplesOfAddedActionsCanBeAdded(t *testing.T) {
	doc, err := os.ReadFile("../../docs/connector-language.md")
	if err != nil {
		t.Fatal(err)
	}
	_, part, _ := strings.Cut(string(doc), "## Actions of your own")
	_, part, _ = strings.Cut(part, "```json\n")
	written, _, _ := strings.Cut(part, "```")
	reg := connector.NewRegistry(connector.NewHTTP())
	for name, example := range map[string]string{"the guide": guideExample, "the docs": written} {
		d := extras.Draft{Connection: "api", Integration: "http", Key: "reopen_ticket", Action: json.RawMessage(example)}
		if a, err := d.Check(reg); err != nil || a.ReadOnly {
			t.Errorf("%s: %v", name, err)
		}
	}
}
