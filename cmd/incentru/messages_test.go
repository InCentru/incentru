// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/tasks"
)

// letterBox is a mail server on this computer that keeps what it is sent.
type letterBox struct {
	addr string
	mu   sync.Mutex
	got  []letter
}

type letter struct {
	to                  []string
	subject, text, html string
}

func newLetterBox(t *testing.T) *letterBox {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	m := &letterBox{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go m.serve(c)
		}
	}()
	return m
}

func (m *letterBox) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { fmt.Fprintf(c, "%s\r\n", s) }
	say("220 mail.example.org")
	var to []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		word := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(word, "RCPT TO:"):
			to = append(to, strings.Trim(strings.TrimSpace(line[len("RCPT TO:"):]), "<>"))
			say("250 ok")
		case word == "DATA":
			say("354 go on")
			var data bytes.Buffer
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(line, "."))
			}
			m.keep(to, &data)
			to = nil
			say("250 kept")
		case word == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (m *letterBox) keep(to []string, data io.Reader) {
	x := letter{to: to}
	msg, err := mail.ReadMessage(data)
	if err != nil {
		return
	}
	x.subject, _ = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	x.read(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Body)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.got = append(m.got, x)
}

func (x *letter) read(kind, encoding string, body io.Reader) {
	media, params, _ := mime.ParseMediaType(kind)
	if strings.HasPrefix(media, "multipart/") {
		parts := multipart.NewReader(body, params["boundary"])
		for {
			p, err := parts.NextRawPart()
			if err != nil {
				return
			}
			x.read(p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p)
		}
	}
	if strings.EqualFold(encoding, "quoted-printable") {
		body = quotedprintable.NewReader(body)
	}
	b, _ := io.ReadAll(body)
	if media == "text/html" {
		x.html = string(b)
	} else {
		x.text = string(b)
	}
}

func (m *letterBox) take() []letter {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.got
	m.got = nil
	slices.SortFunc(out, func(a, b letter) int { return strings.Compare(a.to[0], b.to[0]) })
	return out
}

// mailOps has the mail server as the connection "mail".
func mailOps(t *testing.T) (*nodeOps, *letterBox) {
	t.Helper()
	box, ops := newLetterBox(t), testOps(t, nil)
	host, port, _ := net.SplitHostPort(box.addr)
	var n int
	fmt.Sscan(port, &n)
	if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{Name: "mail", Connector: "smtp", New: true,
		Set: map[string]any{"host": host, "port": n, "security": "none", "from_address": "it@example.org"}}); err != nil {
		t.Fatal(err)
	}
	return ops, box
}

const (
	welcomeTask = `{"version":2,"name":"Welcome the newcomers","systems":{"post":{"integration":"smtp"}},
 "messages":{"welcome":{"name":"Welcome","language":"en","texts":{
  "en":{"subject":"Welcome, {item.first}","text":"Hello {item.first},\nyour login is {item.login}.","html":"<p>Hello <b>{item.first}</b>, your login is {item.login}.</p>"},
  "ro":{"subject":"Bun venit, {item.first}","text":"Bună {item.first},\nte autentifici cu {item.login}."}}}},
 "tables":[{"key":"people","label":"Newcomers","id":"login","columns":[{"key":"login","label":"Login","required":true},{"key":"first","label":"First name"},{"key":"mail","label":"Email"},{"key":"lang","label":"Language"}]}],
 "steps":[{"key":"tell","each":{"table":"people","steps":[{"key":"send","system":"post","action":"send","message":{"use":"welcome","language":{"item":"lang"}},
   "input":{"to":{"item":"mail"},"cc":{"always":"office@example.org"}}}]}}]}`

	newcomers = "login,first,mail,lang\nada,<b>Ada</b>,ada@example.org,en\nana,Ana,ana@example.org,ro\nben,Ben,ben@example.org,\ncleo,Cleo,cleo@example.org,fr\ndan,Dan,dan@example.org,ro_RO\n"
)

func saveTask(t *testing.T, ops *nodeOps, file string) client.OwnTask {
	t.Helper()
	look, err := ops.OpenOwnTask(t.Context(), file, nil)
	if err != nil || look.Problem != "" {
		t.Fatalf("%v %s", err, look.Problem)
	}
	saved, err := ops.SaveOwnTask(t.Context(), "", "", look.Task, nil)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func runWith(t *testing.T, ops *nodeOps, id, rows string) *tasks.Run {
	t.Helper()
	e, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.Plan(t.Context(), tasks.PrefixOwn+id, tasks.Request{Tables: map[string]tasks.TableGiven{"people": {Text: rows}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stopped := p.Stopped(); len(stopped) > 0 {
		t.Fatal(stopped[0].English())
	}
	r, err := e.Start(t.Context(), p.ID, tasks.By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if r, err = e.Wait(ctx, r.ID); err != nil || r.State != tasks.RunDone {
		t.Fatalf("%v %s", err, r.State)
	}
	return r
}

func TestAMessageIsLookedAtTestedAndSentToEachNewcomer(t *testing.T) {
	ctx := t.Context()
	ops, box := mailOps(t)
	saved := saveTask(t, ops, welcomeTask)

	ask := client.MessageAsk{Task: saved.Task, Message: "welcome", Tables: map[string]string{"people": newcomers}}
	look, err := ops.LookMessage(ctx, ask)
	if err != nil || look.Of != 5 || look.N != 1 || look.Language != "en" || look.Subject != "Welcome, <b>Ada</b>" ||
		look.HTML != "<p>Hello <b>&lt;b&gt;Ada&lt;/b&gt;</b>, your login is ada.</p>" {
		t.Fatalf("the first: %v %+v", err, look)
	}
	if len(look.Asks) != 2 || !slices.ContainsFunc(look.Asks, func(d client.MessageDetail) bool { return d.Key == "to" && d.Required }) {
		t.Errorf("a test asks for %+v", look.Asks)
	}
	second := ask
	second.N = 5
	if look, err = ops.LookMessage(ctx, second); err != nil || look.Language != "ro" || look.Text != "Bună Dan,\nte autentifici cu dan." || look.HTML != "" {
		t.Errorf("the fifth: %v %+v", err, look)
	}
	second.N = 6
	if look, err = ops.LookMessage(ctx, second); err != nil || look.Note != "There are only 5." {
		t.Errorf("the sixth: %v %+v", err, look)
	}
	if got := box.take(); len(got) != 0 {
		t.Fatalf("a look sent %+v", got)
	}

	if look, err = ops.TestMessage(ctx, ask, map[string]any{"to": "me@example.org"}); err != nil || look.Run == "" {
		t.Fatalf("the test: %v %+v", err, look)
	}
	if got := box.take(); len(got) != 1 || !slices.Equal(got[0].to, []string{"me@example.org"}) || got[0].subject != "Test: Welcome, <b>Ada</b>" {
		t.Fatalf("the test sent %+v", got)
	}
	if _, err = ops.TestMessage(ctx, ask, nil); err == nil {
		t.Error("a test went without an address")
	}
	if _, err = ops.TestMessage(ctx, ask, map[string]any{"to": "me@example.org", "subject": "Mine"}); err == nil {
		t.Error("a test took a part of the message from outside")
	}
	if got := box.take(); len(got) != 0 {
		t.Fatalf("a refused test sent %+v", got)
	}

	runWith(t, ops, saved.ID, newcomers)
	got := box.take()
	if len(got) != 5 {
		t.Fatalf("sent: %+v", got)
	}
	if a := got[0]; !slices.Equal(a.to, []string{"ada@example.org", "office@example.org"}) || a.subject != "Welcome, <b>Ada</b>" ||
		!strings.Contains(a.text, "Hello <b>Ada</b>,") || !strings.Contains(a.html, "Hello <b>&lt;b&gt;Ada&lt;/b&gt;</b>") {
		t.Errorf("to Ada: %+v", a)
	}
	for i, want := range []string{"Welcome, <b>Ada</b>", "Bun venit, Ana", "Welcome, Ben", "Welcome, Cleo", "Bun venit, Dan"} {
		if got[i].subject != want {
			t.Errorf("%d: %q, not %q", i, got[i].subject, want)
		}
	}
}

func TestMessagesWaitForAnOK(t *testing.T) {
	ctx := t.Context()
	ops, box := mailOps(t)
	saved := saveTask(t, ops, strings.Replace(welcomeTask, `"name":"Welcome",`, `"name":"Welcome","hold":true,`, 1))
	r := runWith(t, ops, saved.ID, newcomers)
	if n := r.HeldOf(); n != 5 || len(box.take()) != 0 {
		t.Fatalf("%d wait", n)
	}
	if v := ops.runView(ctx, r); v.Held != "5 messages wait for your OK." {
		t.Errorf("the run says %q", v.Held)
	}
	list, err := ops.WaitingMessages(ctx)
	if err != nil || len(list) != 5 || list[0].Message != "Welcome" || list[0].System != "mail" || list[0].Thing == "" ||
		!slices.ContainsFunc(list[0].Details, func(d client.TaskDetail) bool { return d.Label == "Subject" && d.Says != "" }) {
		t.Fatalf("%v %+v", err, list)
	}
	if list, err = ops.SendMessages(ctx, []string{list[0].ID}, false, false); err != nil || len(list) != 4 {
		t.Fatalf("one sent: %v %+v", err, list)
	}
	if got := box.take(); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if list, err = ops.DropMessages(ctx, []string{list[0].ID}); err != nil || len(list) != 3 {
		t.Fatalf("one dropped: %v %+v", err, list)
	}
	if _, err = ops.SendMessages(ctx, nil, false, false); statusOf(err) != http.StatusBadRequest {
		t.Errorf("nothing named: %v", err)
	}
	if _, err = ops.SendMessages(ctx, nil, true, false); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); len(list) > 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if list, err = ops.WaitingMessages(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := box.take(); len(got) != 3 || len(list) != 0 {
		t.Fatalf("all sent: %d, %d still wait", len(got), len(list))
	}
}

func TestAMessageChangedMeanwhileIsNotLost(t *testing.T) {
	ctx := t.Context()
	ops, _ := mailOps(t)
	saved := saveTask(t, ops, welcomeTask)
	m := saved.Task.Messages["welcome"]
	m.Texts = map[string]contract.OwnWords{"en": {Subject: "Hi {item.first}", Text: "Hi"}}
	now, err := ops.SaveMessage(ctx, saved.ID, "welcome", m, &saved.Messages)
	if err != nil || now.Messages == saved.Messages {
		t.Fatalf("%v %+v", err, now)
	}
	if _, err := ops.SaveMessage(ctx, saved.ID, "welcome", m, &saved.Messages); statusOf(err) != http.StatusConflict {
		t.Errorf("an old message over a new one: %v", err)
	}
	if _, err := ops.SaveOwnTask(ctx, saved.ID, "", saved.Task, &saved.Messages); statusOf(err) != http.StatusConflict {
		t.Errorf("an old task over a new message: %v", err)
	}
	all, err := ops.MessageVersions(ctx, saved.ID, "welcome")
	if err != nil || len(all) != 1 || len(all[0].Message.Texts) != 2 {
		t.Fatalf("%v %+v", err, all)
	}
	if now, err = ops.RestoreMessage(ctx, saved.ID, "welcome", all[0].At); err != nil || now.Messages != saved.Messages {
		t.Errorf("restored: %v %+v", err, now)
	}
}

func TestAFileFromElsewhereLetsNoPasswordIntoAMessage(t *testing.T) {
	ops, _ := mailOps(t)
	file := `{"version":2,"name":"Tell","systems":{"post":{"integration":"smtp"}},"inputs":[{"key":"pin","label":"Starting password","type":"text"}],
 "messages":{"m":{"name":"Your account","passwords":true,"texts":{"en":{"subject":"Hello","text":"Use {ask.pin}"}}}},
 "steps":[{"key":"send","system":"post","action":"send","message":{"use":"m"},"input":{"to":{"always":"ada@example.org"}}}]}`
	look, err := ops.OpenOwnTask(t.Context(), file, nil)
	if err != nil || look.Task.Messages["m"].Passwords || len(look.Warnings) != 1 || !strings.Contains(look.Problem, "phone or in person") {
		t.Fatalf("%v %q %q", err, look.Problem, look.Warnings)
	}
	long := look.Task
	long.Messages = map[string]contract.OwnMessage{"m": {Name: "Long", Texts: map[string]contract.OwnWords{"en": {Subject: "Hello", Text: strings.Repeat("a", 2000) + " {ask.pin}"}}}}
	raw, _ := json.Marshal(long)
	if x, err := ops.OpenOwnTask(t.Context(), string(raw), nil); err != nil || len(x.Messages) != 1 || !strings.HasSuffix(x.Messages[0].Texts[0].Text, " «Starting password»") {
		t.Errorf("a long message does not name its values: %v %+v", err, x.Messages)
	}
	if _, err := ops.SaveOwnTask(t.Context(), "", "", look.Task, nil); statusOf(err) != http.StatusBadRequest {
		t.Errorf("kept without the choice: %v", err)
	}
	m := look.Task.Messages["m"]
	m.Passwords = true
	look.Task.Messages["m"] = m
	if _, err := ops.SaveOwnTask(t.Context(), "", "", look.Task, nil); err != nil {
		t.Errorf("chosen: %v", err)
	}
}

func TestMessagesInTheTerminal(t *testing.T) {
	ops, box := mailOps(t)
	saved := saveTask(t, ops, welcomeTask)
	rows := filepath.Join(t.TempDir(), "new.csv")
	if err := os.WriteFile(rows, []byte(newcomers), 0o600); err != nil {
		t.Fatal(err)
	}
	do := func(code int, args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if got := runTasksCmd(t.Context(), append([]string{"messages"}, args...), strings.NewReader(""), &out, &errs, ops.getenv); got != code {
			t.Fatalf("%v: %d %s%s", args, got, out.String(), errs.String())
		}
		return out.String() + errs.String()
	}
	id := tasks.PrefixOwn + saved.ID
	if out := do(0, id); !strings.Contains(out, "welcome: Welcome") || !strings.Contains(out, "[ro] Bun venit, {item.first}") {
		t.Error(out)
	}
	if out := do(0, id, "look", "--rows", rows, "--number", "2"); !strings.Contains(out, "2 of 5") || !strings.Contains(out, "Bun venit, Ana") {
		t.Error(out)
	}
	do(2, id, "test", "--rows", rows)
	if out := do(0, id, "test", "--rows", "people="+rows, "--to", "me@example.org"); !strings.Contains(out, "Sent as a test to me@example.org") || len(box.take()) != 1 {
		t.Error(out)
	}
	m := map[string]contract.OwnMessage{}
	if err := json.Unmarshal([]byte(do(0, id, "show", "--json")), &m); err != nil {
		t.Fatal(err)
	}
	x := m["welcome"]
	x.Hold = true
	b, _ := json.Marshal(x)
	file := filepath.Join(t.TempDir(), "welcome.json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	do(0, id, "edit", "welcome", "--file", file)
	if out := do(0, id, "versions"); !strings.Contains(out, "1  until ") {
		t.Error(out)
	}
	runWith(t, ops, saved.ID, newcomers)
	if out := do(0, "waiting"); strings.Count(out, "Welcome the newcomers") != 5 {
		t.Error(out)
	}
	if out := do(0, "send", "--all"); !strings.Contains(out, "5 sent") || len(box.take()) != 5 {
		t.Error(out)
	}
	do(0, id, "restore", "welcome")
	if out := do(0, id, "show"); strings.Contains(out, "waits for your OK") {
		t.Error(out)
	}
	do(1, "drop", "0123456789abcdef")
}
