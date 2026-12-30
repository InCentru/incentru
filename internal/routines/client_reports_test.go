// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

const accountModule = `{"contract":1,"key":"accounts","name":"Accounts","kind":"builtin","version":"1","language":7,
"actions":{"visits":{"read_only":true}},
"tasks":[{"key":"visits","title":"Visits","recipe":"report","steps":[
  {"key":"visits","title":"Count","action":"visits","show":{"label":"Visits","value":"out.count"}},
  {"key":"hosts","title":"Hosts","action":"visits","show":{"label":"Hosts","rows":"out.hosts","columns":[{"label":"Host","value":"row"}]}}]}]}`

// mail is one email that went out.
type mail struct {
	To, Subject, Body string
	Attachments       []struct{ Name, Data string }
}

// twoClients is a world where two clients have the same kinds of system, each with something of
// its own in every place a report takes from, and a third client has none.
func twoClients(t *testing.T) (*world, *[]mail, []local.Customer) {
	t.Helper()
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	w := newWorld(t, now)
	shop, err := contract.Parse([]byte(shopModule))
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := contract.Parse([]byte(accountModule))
	if err != nil {
		t.Fatal(err)
	}
	conn := func(id, name, client string, m *contract.Module) tasks.Conn {
		return tasks.Conn{Connection: local.Connection{ID: id, Name: name, Connector: m.Key, Client: client}, C: fakeConn{m}}
	}
	conns := []tasks.Conn{conn("m", "Our mail", "", shop), conn("a", "north-site", "k1", accounts), conn("b", "south-site", "k2", accounts)}
	var sent []mail
	w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Now: w.clock, Store: tasks.NewStore(w.dir, w.e.cfg.Env),
		Index: func(context.Context) (*index.Searcher, error) {
			var snaps []*index.Snapshot
			for _, id := range []string{"a", "b"} {
				if s, err := w.idx.Load(id); err == nil {
					snaps = append(snaps, s)
				}
			}
			return index.NewSearcher(snaps, nil), nil
		},
		Events: func(from, to time.Time) []index.Event {
			at := time.Date(2026, 11, 5, 9, 0, 0, 0, time.Local)
			if at.Before(from) || !at.Before(to) {
				return nil
			}
			one := func(conn, name, who string) index.Event {
				return index.Event{Time: at, Conn: conn, ConnName: name, Kind: index.Added, Item: index.EventItem{Kind: index.KindPerson, Title: who}}
			}
			return []index.Event{one("a", "north-site", "Nora North"), one("b", "south-site", "Sven South"), one("b", "south-site", "Sara South")}
		},
		Run: func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
			inv, out := task.GetInvoke(), map[string]any{}
			switch inv.GetAction() {
			case "visits":
				out = map[string]any{"count": 111, "hosts": []any{"north.example.org"}}
				if inv.GetConnection().GetId() == "b" {
					out = map[string]any{"count": 222, "hosts": []any{"south.example.com"}}
				}
			case "send":
				var m mail
				if err := json.Unmarshal(inv.GetInputJson(), &m); err != nil {
					t.Error(err)
				}
				if !task.GetDryRun() {
					if strings.Contains(m.To, "broken") {
						return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "no such mailbox"}}}}, ""
					}
					sent = append(sent, m)
				}
			}
			raw, _ := json.Marshal(out)
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
		}})
	w.e.cfg.Tasks = w.tasks
	w.reach.Ways[0].Connection = "m"
	for id, name := range map[string]string{"a": "Nora North", "b": "Sven South"} {
		if err := w.idx.Save(&index.Snapshot{Conn: id, Accounts: []index.Account{{ID: "1", Name: name}}}); err != nil {
			t.Fatal(err)
		}
	}
	clients := []local.Customer{{ID: "k1", Name: "North Bakery", Emails: []string{"north@example.org"}},
		{ID: "k2", Name: "South Garage", Emails: []string{"south@example.com"}}, {ID: "k3", Name: "Empty Office"}}
	w.e.cfg.Clients = func() []local.Customer { return slices.Clone(clients) }
	return w, &sent, clients
}

func runReports(t *testing.T, w *world) *Run {
	t.Helper()
	r, err := w.e.FromReady(t.Context(), "client_reports", nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := w.e.RunNow(context.Background(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// ofEach is what only one of the clients may ever read, by the client's id.
var ofEach = map[string][]string{
	"k1": {"North Bakery", "north@example.org", "north-site", "north.example.org", "111", "Nora"},
	"k2": {"South Garage", "south@example.com", "south-site", "south.example.com", "222", "Sven", "Sara"},
}

// holdsWord says text holds word. A number only counts by itself: a plan's random id can have the
// same digits in it.
func holdsWord(text, word string) bool {
	if strings.Trim(word, "0123456789") == "" {
		return regexp.MustCompile(`\b` + word + `\b`).MatchString(text)
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(word))
}

func TestAClientsReportHoldsNothingOfAnother(t *testing.T) {
	w, sent, _ := twoClients(t)
	run := runReports(t, w)
	if len(run.Reports) != 2 || len(*sent) != 2 || run.State != StateDone {
		t.Fatalf("%d reports, %d emails: %+v", len(run.Reports), len(*sent), run)
	}
	for i, rep := range run.Reports {
		page, _ := json.Marshal(rep.Page)
		m := (*sent)[i]
		if len(m.Attachments) != 1 {
			t.Fatalf("%s: %d attachments", rep.Name, len(m.Attachments))
		}
		pdf, err := base64.StdEncoding.DecodeString(m.Attachments[0].Data)
		if err != nil || !strings.HasPrefix(string(pdf), "%PDF") {
			t.Fatalf("%s: the attachment is no PDF: %v", rep.Name, err)
		}
		c, err := copies.NewStore(w.dir, w.e.cfg.Env).Load(rep.Copy)
		if err != nil {
			t.Fatal(err)
		}
		sheet, _ := json.Marshal(c.Sheet)
		places := map[string]string{"page": string(page), "email": fmt.Sprint(m.To, m.Subject, m.Body), "file name": m.Attachments[0].Name, "PDF": string(sheet)}
		for id, words := range ofEach {
			for _, word := range words {
				for where, text := range places {
					if id != rep.Client && holdsWord(text, word) {
						t.Errorf("the %s of %s holds %q of another client: %s", where, rep.Name, word, text)
					}
				}
			}
		}
		own := ofEach[rep.Client]
		if m.To != own[1] || !strings.HasPrefix(m.Subject, own[0]+": Monthly report") {
			t.Errorf("%s: to %q, %q", rep.Name, m.To, m.Subject)
		}
		for _, word := range own[2:5] {
			if !strings.Contains(m.Body, word) || !strings.Contains(string(sheet), word) {
				t.Errorf("the report of %s lacks %q:\n%s", rep.Name, word, m.Body)
			}
		}
		if strings.Contains(m.Body, own[5]) || !strings.Contains(m.Body, "[name 1]") {
			t.Errorf("the report of %s names a person:\n%s", rep.Name, m.Body)
		}
	}
	if joined := (*sent)[0].Body; !strings.Contains(joined, "People who joined: 1") {
		t.Errorf("people of others are counted:\n%s", joined)
	}
}

func TestOneClientsFailureLeavesTheOthersReports(t *testing.T) {
	w, sent, clients := twoClients(t)
	clients[0].Emails = []string{"broken@example.org"}
	run := runReports(t, w)
	if len(*sent) != 1 || (*sent)[0].To != "south@example.com" {
		t.Fatalf("sent: %+v", *sent)
	}
	if run.State != StateFailed || run.Reports[0].Problem == nil || !run.Reports[0].Sent.IsZero() || run.Reports[1].Problem != nil {
		t.Errorf("run: %+v", run)
	}
	if len(run.Did) == 0 || !strings.Contains(run.Did[0].English(), "The report of North Bakery did not go out: ") {
		t.Errorf("it says %v", run.Did)
	}
	clients[0].Emails = []string{"north@example.org"}
	going := *run
	going.State = StateRunning
	if err := w.e.st.saveRun(&going); err != nil {
		t.Fatal(err)
	}
	if _, err := w.e.SendReport(context.Background(), run.ID, "k1"); !errors.Is(err, ErrRunning) || len(*sent) != 1 {
		t.Errorf("sent again while the run goes on: %v", err)
	}
	if err := w.e.st.saveRun(run); err != nil {
		t.Fatal(err)
	}
	again, err := w.e.SendReport(context.Background(), run.ID, "k1")
	if err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 2 || (*sent)[1].To != "north@example.org" || len((*sent)[1].Attachments) != 1 || again.State != StateDone || again.Reports[0].Problem != nil {
		t.Errorf("sent again: %+v", again)
	}
	if _, err := w.e.SendReport(context.Background(), run.ID, "k3"); err == nil {
		t.Error("a report that was never made is sent")
	}
}

func TestAClientWithoutAnAddressReportsToThePerson(t *testing.T) {
	w, sent, clients := twoClients(t)
	clients[0].Emails = nil
	runReports(t, w)
	if (*sent)[0].To != "owner@example.org" {
		t.Errorf("it went to %q", (*sent)[0].To)
	}
	page, pdf, err := w.e.ReportNow(context.Background(), "k1")
	if err != nil || page.Client != "North Bakery" || len(pdf) == 0 || len(*sent) != 2 {
		t.Errorf("the report now: %v %+v", err, page)
	}
}

func TestARoutineTaskOnAClientsSystems(t *testing.T) {
	w, _, _ := twoClients(t)
	for _, which := range []string{"client:k2", "client:South Garage"} {
		req, err := w.e.request(t.Context(), contract.Routine{}, contract.DoTask{ID: "recipe:report", Systems: []string{which}}, map[string]any{})
		if err != nil || !slices.Equal(req.Only, []string{"b"}) {
			t.Errorf("%s: %v %v", which, req.Only, err)
		}
	}
	if _, err := w.e.request(t.Context(), contract.Routine{}, contract.DoTask{ID: "recipe:report", Systems: []string{"client:gone"}}, map[string]any{}); err == nil {
		t.Error("a client that is gone stands for every system")
	}
}
