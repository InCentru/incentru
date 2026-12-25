// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// postbox is a mail server that keeps what it is sent.
type postbox struct {
	port     int
	mu       sync.Mutex
	messages []string
}

func newPostbox(t *testing.T) *postbox {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	p := &postbox{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go p.serve(c)
		}
	}()
	return p
}

func (p *postbox) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	say("220 mail.example.org ready")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch cmd := strings.ToUpper(line); {
		case strings.HasPrefix(cmd, "QUIT"):
			say("221 bye")
			return
		case strings.HasPrefix(cmd, "DATA"):
			say("354 go on")
			var b strings.Builder
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				b.WriteString(line)
			}
			p.mu.Lock()
			p.messages = append(p.messages, b.String())
			p.mu.Unlock()
			say("250 kept")
		default:
			say("250 ok")
		}
	}
}

// read is a message's address, its text and the names of its files.
func readMessage(t *testing.T, raw string) (to, text string, files []string) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	text = subject + "\n"
	parts := multipart.NewReader(m.Body, params["boundary"])
	for {
		part, err := parts.NextPart()
		if err != nil {
			break
		}
		body, _ := io.ReadAll(part)
		if part.FileName() != "" {
			files = append(files, part.FileName())
			continue
		}
		text += string(body)
	}
	return m.Header.Get("To"), text, files
}

func TestThirtyWebsitesOfFourClients(t *testing.T) {
	ctx := context.Background()
	ops := testOps(t, nil)
	clients := []string{"Amber Bakery", "Birch Dental", "Cedar Books", "Dune Travel"}
	var list strings.Builder
	list.WriteString("Address,Name,Client,Email\n")
	names := map[string][]string{}
	for i := range 30 {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<title>Hello</title>") }))
		t.Cleanup(s.Close)
		who := clients[i%4]
		name := fmt.Sprintf("%s-%02d", strings.ToLower(strings.Fields(who)[0]), i+1)
		names[who] = append(names[who], name)
		fmt.Fprintf(&list, "%s,%s,%s,office@%s.example.org\n", s.URL, name, who, strings.ToLower(strings.Fields(who)[0]))
	}
	rows := readText(t, ops, list.String())
	added, err := ops.AddSites(ctx, client.SitesRequest{Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	if len(added.Added) != 30 || len(added.Clients) != 4 {
		t.Fatalf("added %d websites and %d clients: %+v", len(added.Added), len(added.Clients), added.Left)
	}

	five := slices.Clone(names["Amber Bakery"][:5])
	list2, err := ops.Tasks(ctx, "")
	if err != nil || !slices.ContainsFunc(list2, func(k client.TaskSummary) bool {
		return k.ID == "every:website:up" && k.Several && len(k.Systems) == 30
	}) {
		t.Fatalf("no task for all the websites: %v", err)
	}
	plan, err := ops.PreviewTask(ctx, "every:website:up", client.TaskRequest{Only: five})
	if err != nil {
		t.Fatal(err)
	}
	var on []string
	for _, r := range plan.Results {
		for _, row := range r.Rows {
			on = append(on, row[0])
		}
	}
	slices.Sort(on)
	if on = slices.Compact(on); !slices.Equal(on, five) || len(plan.Systems) != 5 {
		t.Errorf("it ran on %v, want %v", on, five)
	}
	id := ""
	all, _ := ops.Clients(ctx)
	for _, c := range all {
		if c.Name == "Birch Dental" {
			id = c.ID
		}
	}
	if plan, err = ops.PreviewTask(ctx, "every:website:up", client.TaskRequest{Client: id}); err != nil || len(plan.Systems) != len(names["Birch Dental"]) {
		t.Errorf("a client's websites: %v, %d systems", err, len(plan.Systems))
	}

	box := newPostbox(t)
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "our-mail", Connector: "smtp", New: true,
		Set: map[string]any{"host": "127.0.0.1", "port": box.port, "security": "none", "from_address": "it@example.org"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.SetReach(ctx, client.ReachSettings{SummaryAt: "08:00", Ways: []client.ReachWay{{Kind: "email", Connection: connID(t, ops, "our-mail"), To: []string{"it@example.org"}}}}); err != nil {
		t.Fatal(err)
	}
	ready, err := ops.ReadyRoutines(ctx)
	if err != nil || !slices.ContainsFunc(ready, func(r client.ReadyRoutine) bool { return r.Key == "client_reports" && r.Available }) {
		t.Fatalf("the reports for clients are not offered: %v", err)
	}
	r, err := ops.SaveRoutine(ctx, client.RoutineSave{Ready: "client_reports"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := ops.RunRoutine(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != routines.StateDone || len(run.Reports) != 4 || len(box.messages) != 4 {
		t.Fatalf("%d reports, %d emails: %s %v", len(run.Reports), len(box.messages), run.State, run.Did)
	}
	store, _, err := ops.open()
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	for i, rep := range run.Reports {
		to, text, files := readMessage(t, box.messages[i])
		if want := "office@" + strings.ToLower(strings.Fields(rep.Name)[0]) + ".example.org"; !strings.Contains(to, want) || len(files) != 1 {
			t.Errorf("%s: sent to %q with %v", rep.Name, to, files)
		}
		c, err := copies.NewStore(ops.directory, env).Load(rep.Copy)
		if err != nil {
			t.Fatal(err)
		}
		pdf, _ := json.Marshal(c.Sheet)
		for who, sites := range names {
			for _, word := range append([]string{who}, sites...) {
				for where, in := range map[string]string{"email": text, "PDF": string(pdf)} {
					if has := strings.Contains(in, word); has != (who == rep.Name) {
						t.Errorf("the %s of %s has %q: %v", where, rep.Name, word, has)
					}
				}
			}
		}
	}
	if _, err := ops.PreviewTask(ctx, tasks.PrefixRecipe+"report", client.TaskRequest{Client: "gone"}); err == nil {
		t.Error("a client that is gone stands for every system")
	}
}

func connID(t *testing.T, ops *nodeOps, name string) string {
	t.Helper()
	_, d, err := ops.open()
	if err != nil {
		t.Fatal(err)
	}
	i := d.Find(name)
	if i < 0 {
		t.Fatalf("no system called %q", name)
	}
	return d.Connections[i].ID
}
