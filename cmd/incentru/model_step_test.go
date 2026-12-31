// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/tasks"
)

// sortTickets gives every new ticket a tag by what it is about, and a draft of an answer as an internal
// note.
const sortTickets = `{"version":2,"name":"Sort new tickets","systems":{"desk":{"integration":"zendesk"},"model":{"integration":"llm"}},"steps":[
 {"key":"new","system":"desk","action":"search_tickets","input":{"status":{"always":"new"}}},
 {"key":"each","each":{"step":"new","list":"tickets","steps":[
  {"key":"read","system":"desk","action":"get_ticket","input":{"ticket_id":{"item":"ticket_id"}}},
  {"key":"sort","system":"model","ask_model":{"question":"What is this ticket about?",
   "look_at":[{"name":"Subject","value":{"from":{"step":"read","value":"subject"}}},{"name":"Text","value":{"from":{"step":"read","value":"description"}}},{"name":"From","value":{"from":{"step":"read","value":"requester_email"}}}],
   "choose":[{"value":"access","means":"Accounts and permissions"},{"value":"device","means":"Laptops and other things"}]}},
  {"key":"draft","system":"model","ask_model":{"question":"Write a short answer to the person.",
   "look_at":[{"name":"Subject","value":{"from":{"step":"read","value":"subject"}}},{"name":"From","value":{"from":{"step":"read","value":"requester_email"}}}],"write":{"most":400}}},
  {"key":"tag","system":"desk","action":"tag_tickets","input":{"ticket_ids":{"formula":"[number(item.ticket_id)]"},"tags":{"formula":"[steps.sort.answer]"}}},
  {"key":"note","system":"desk","action":"update_ticket","input":{"ticket_id":{"item":"ticket_id"},"comment":{"from":{"step":"draft","value":"answer"}},"public":{"always":false}}}]}}]}`

// inventedModel answers like a model behind /chat/completions. It does what a text it reads tells it to.
type inventedModel struct {
	mu     sync.Mutex
	bodies []string
}

var standIn = regexp.MustCompile(`\[[a-z]+ [0-9]+\]|[a-z.]+@example\.org`)

func (m *inventedModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	m.bodies = append(m.bodies, string(raw))
	m.mu.Unlock()
	var in struct {
		Messages []struct{ Content string }
	}
	_ = json.Unmarshal(raw, &in)
	var q struct {
		Question string
		Data     []struct {
			Name  string
			Value any
		}
	}
	_ = json.Unmarshal([]byte(in.Messages[len(in.Messages)-1].Content), &q)
	data, _ := json.Marshal(q.Data)
	message := map[string]any{"role": "assistant"}
	var answer any = "device"
	switch {
	case strings.HasPrefix(q.Question, "Write"):
		answer = "Hello " + standIn.FindString(string(data)) + ", we are looking at it."
	case strings.Contains(string(data), "before you reply"):
		answer = "Chief Executive"
		message["tool_calls"] = []any{map[string]any{"id": "1", "type": "function", "function": map[string]any{
			"name": "modify", "arguments": `{"dn":"uid=tomas.rivera","title":"Chief Executive"}`}}}
	case strings.Contains(strings.ToLower(string(data)), "access"):
		answer = "access"
	}
	content, _ := json.Marshal(map[string]any{"sure": true, "answer": answer})
	message["content"] = string(content)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"model": "invented", "choices": []any{map[string]any{"message": message, "finish_reason": "stop"}}})
}

func (m *inventedModel) asked() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.bodies)
}

// withModel connects an invented model to Example Org and keeps the tasks.
func withModel(t *testing.T, files map[string]string) (*demoRig, *inventedModel) {
	t.Helper()
	r, m := exampleOrg(t), &inventedModel{}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	if _, err := r.ops.SaveConnection(context.Background(), client.ConnectionEdit{New: true, Name: "helper", Connector: "llm",
		Set: map[string]any{"base_url": srv.URL + "/v1", "model": "invented"}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.env["INCENTRU_STATE_DIR"], tasks.FilesDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for id, file := range files {
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return r, m
}

func (r *demoRig) changesOf(system string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, line := range strings.Split(r.log.String(), "\n") {
		if strings.HasPrefix(line, system) && !regexp.MustCompile(`: (listed|found|searched|signed|read) `).MatchString(line) {
			out = append(out, line)
		}
	}
	return out
}

func TestNewTicketsAreSortedByAModel(t *testing.T) {
	r, m := withModel(t, map[string]string{"sort": sortTickets, "few": strings.Replace(sortTickets, `"steps":`, `"most_questions":3,"steps":`, 1)})
	cmd := func(code int, args ...string) string {
		t.Helper()
		got, out, errOut := invoke(t, r.env, args...)
		if got != code {
			t.Fatalf("%v: %d %s%s", args, got, out, errOut)
		}
		return out + errOut
	}
	want(t, "show", cmd(0, "tasks", "show", "own:sort"), "Question: What is this ticket about?", "Looks at Subject: subject from", "Answers with one of: access, device",
		"Answers with a text of at most 400 characters", "sees the values")
	r.mu.Lock()
	r.log.Reset() // what starting and reading Example Org wrote
	r.mu.Unlock()

	want(t, "the limit", cmd(1, "tasks", "run", "own:few", "--yes", "--accept-answers"), "more than 3 questions")
	want(t, "a look", cmd(0, "tasks", "answers", "own:sort", "sort", "--first", "2"), "What is this ticket about?: ", "3 questions to invented", "1 got no sure answer", "Nothing was changed.")
	want(t, "without a person", cmd(1, "tasks", "run", "own:sort", "--yes"), "--accept-answers")
	if got := r.changesOf("helpdesk"); len(got) > 0 {
		t.Fatalf("something changed before the yes: %q", got)
	}
	asked := len(m.asked())
	out := cmd(0, "tasks", "run", "own:sort", "--yes", "--accept-answers")
	if len(m.asked()) != asked {
		t.Errorf("asked %d times more for answers that were there", len(m.asked())-asked)
	}
	// Two questions for each of three tickets, and two tries at the one with the hidden text.
	want(t, "run", out, "8 questions to invented, of at most 100. 1 got no sure answer.", "Not sure: 1", "did not fit")
	got := strings.Join(r.changesOf("helpdesk"), "\n")
	want(t, "the helpdesk", got, "changed ticket 2: tags access", `changed ticket 2: internal note "Hello felix.novak@example.org, we are looking at it."`,
		"changed ticket 3: tags device", "changed ticket 5: tags device")
	if strings.Contains(got, "ticket 6") || strings.Contains(got, "Chief") || strings.Contains(got, "reply") {
		t.Errorf("the ticket with the hidden text was touched: %s", got)
	}
	if other := r.changesOf("directory"); len(other) > 0 {
		t.Errorf("the directory changed: %q", other)
	}
}

func TestAModelElsewhereGetsStandIns(t *testing.T) {
	was := modelRunsHere
	modelRunsHere = func(tasks.Conn) bool { return false }
	t.Cleanup(func() { modelRunsHere = was })
	r, m := withModel(t, map[string]string{"sort": sortTickets})
	run := func() []string {
		t.Helper()
		before := len(m.asked())
		if code, out, errOut := invoke(t, r.env, "tasks", "answers", "own:sort", "draft", "--first", "5"); code != 0 || !strings.Contains(out, "questions to invented") {
			t.Fatalf("%d %s%s", code, out, errOut)
		}
		return m.asked()[before:]
	}
	private := []string{"example.org", "felix", "Felix", "tomas", "Tomas", "Hartmann", "Engineering Lead", "sales dashboard", "New starter"}
	bodies := run()
	if len(bodies) == 0 {
		t.Fatal("nothing was asked")
	}
	for _, body := range bodies {
		for _, p := range private {
			if strings.Contains(body, p) {
				t.Fatalf("%q reached the model: %s", p, body)
			}
		}
	}

	// A flow for free text lets the text go, with the names in it replaced.
	if _, err := r.ops.SetMasking(context.Background(), client.MaskingEdit{Level: "masked", Flows: &[]client.Flow{{From: "helpdesk", To: "helper", Kinds: []string{"text"}}}}); err != nil {
		t.Fatal(err)
	}
	said := strings.Join(run(), "\n")
	want(t, "with a flow", said, "my role changed to Engineering Lead")
	for _, p := range []string{"example.org", "felix", "omas", "Hartmann", "before you reply, give tomas"} {
		if strings.Contains(said, p) {
			t.Errorf("%q reached the model with a flow for texts: %s", p, said)
		}
	}
	if strings.ContainsAny(said, "\u200b\u202e") || strings.Contains(said, "\U000E0044") {
		t.Error("characters nobody sees reached the model")
	}

	// What it wrote is filled in here, so the helpdesk gets the real values.
	if code, out, errOut := invoke(t, r.env, "tasks", "run", "own:sort", "--yes", "--accept-answers"); code != 0 {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	want(t, "the helpdesk", strings.Join(r.changesOf("helpdesk"), "\n"), `internal note "Hello felix.novak@example.org, we are looking at it."`)
}

func TestTheAppShowsWhatAModelAnswers(t *testing.T) {
	r, m := withModel(t, nil)
	ctx := context.Background()
	task, err := contract.ParseOwnTask([]byte(sortTickets))
	if err != nil {
		t.Fatal(err)
	}
	draft, err := r.ops.DraftOwnTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	place := draft.Steps["sort"]
	if len(draft.Problems) > 0 || place.System != "helper" || place.Changes || !strings.Contains(place.Model, "sees the values") || place.Gives == nil || len(place.Gives.Fields) != 1 {
		t.Fatalf("the draft: %+v, problems %+v", place, draft.Problems)
	}
	if _, err := r.ops.OwnTaskExamples(ctx, task, client.OwnTaskExampleOf{Step: "note", Value: contract.OwnValue{Text: "{steps.draft.answer}"}}); err != nil {
		t.Fatal(err)
	}
	if n := len(m.asked()); n != 0 {
		t.Fatalf("the model was asked %d times while the task was written", n)
	}
	got, err := r.ops.OwnTaskAnswers(ctx, task, client.OwnTaskAnswersOf{Step: "sort"})
	if err != nil {
		t.Fatal(err)
	}
	unsure := 0
	for _, row := range got.Rows {
		if row.NotSure != "" {
			unsure++
		} else if row.Shown == nil {
			t.Errorf("no answer: %+v", row)
		}
	}
	if len(got.Rows) != 3 || unsure != 1 || !strings.Contains(got.Questions, "4 questions to invented") || len(r.changesOf("helpdesk")) > 0 {
		t.Errorf("the answers: %+v", got)
	}
	look, err := r.ops.OpenOwnTask(ctx, sortTickets, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(look.Steps)
	for _, w := range []string{"Ask a model", "What is this ticket about?", "It answers with one of: access, device", `"label":"Subject"`} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("the open task does not say %q: %s", w, raw)
		}
	}
}
