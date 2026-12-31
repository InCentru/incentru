// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/secrets"
)

// messageTask sends the message from desk for each row of the table people.
func messageTask(message, columns string) string {
	return `{"version":2,"name":"Welcome","systems":{"desk":{"integration":"desk"}},"messages":{"m":` + message + `},
 "tables":[{"key":"people","label":"People","id":"login","columns":[{"key":"login","label":"Login","required":true}` + columns + `]}],
 "steps":[{"key":"all","each":{"table":"people","steps":[{"key":"send","system":"desk","action":"send","message":{"use":"m","text":"text"},"input":{"to":{"item":"login"}}}]}}]}`
}

func message(text, more string) string {
	return `{"name":"Hello"` + more + `,"texts":{"en":{"text":"` + text + `"}}}`
}

func testStore(t *testing.T) *Store {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(t.TempDir(), env)
}

func runMessages(t *testing.T, e *Engine, id, rows string) *Run {
	t.Helper()
	return startPlan(t, e, planOwnTask(t, e, id, Request{Tables: map[string]TableGiven{"people": {Text: rows}}}))
}

func sentTexts(f *fake) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if text, _ := c.input["text"].(string); c.action == "send" && !c.dry {
			out = append(out, text)
		}
	}
	return out
}

func TestAPasswordInAMessageIsAChoice(t *testing.T) {
	st := testStore(t)
	e, f := ownEngine(t, st, nil)
	for name, c := range map[string]struct {
		columns, text string
		secret        bool
	}{
		"a column's label":  {`,{"key":"start","label":"Starting password"}`, "Use {item.start}", true},
		"a column's key":    {`,{"key":"password","label":"First"}`, "Use {item.password}", true},
		"about a password":  {`,{"key":"until","label":"Password expires on"}`, "Until {item.until}", false},
		"another one there": {`,{"key":"password","label":"Password"}`, "Hello {item.login}", false},
	} {
		for _, chosen := range []bool{false, true} {
			more := ""
			if chosen {
				more = `,"passwords":true`
			}
			task, err := contract.ParseOwnTask([]byte(messageTask(message(c.text, more), c.columns)))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			d, err := e.OwnDef(t.Context(), task)
			if err != nil {
				t.Fatal(err)
			}
			if refused := d.Problem != nil; refused != (c.secret && !chosen) || refused && !strings.Contains(d.Problem.English(), "phone or in person") {
				t.Errorf("%s, chosen %v: %v", name, chosen, d.Problem)
			}
		}
	}

	saveOwn(t, e, "secret", messageTask(message("Use {item.start}", `,"passwords":true`), `,{"key":"start","label":"Starting password"}`))
	r := runMessages(t, e, "secret", "login,start\nada,Blue-Kettle-41\n")
	if r.State != RunDone || len(sentTexts(f)) != 1 || sentTexts(f)[0] != "Use Blue-Kettle-41" {
		t.Fatalf("%s %q", r.State, sentTexts(f))
	}
	kept, err := e.Get(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(kept); strings.Contains(string(b), "Kettle") {
		t.Errorf("the run keeps the password: %s", b)
	}
	things, _, err := e.Things(r.Plan.Blocks()[0].Things.ID, ThingQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(things); strings.Contains(string(b), "Kettle") {
		t.Errorf("a thing keeps the password: %s", b)
	}
	f.mu.Lock()
	entries, _ := json.Marshal(f.entries)
	f.mu.Unlock()
	if strings.Contains(string(entries), "Kettle") {
		t.Error("the activity record keeps the password")
	}
	look, err := e.LookMessage(t.Context(), ownTask(t, e, "secret"), MessageAsk{Message: "m", Tables: map[string]string{"people": "login,start\nada,Blue-Kettle-41\n"}})
	if err != nil || look.Text != "Use "+Dots || !look.Hides {
		t.Errorf("%v %+v", err, look)
	}
}

func TestAPasswordInAFormattedMailIsNotKept(t *testing.T) {
	st := testStore(t)
	e, f := ownEngine(t, st, nil)
	long := strings.Repeat("a", 70)
	saveOwn(t, e, "secret", messageTask(`{"name":"Hello","passwords":true,"texts":{"en":{"text":"`+long+` {item.start}",
	 "html":"<p title=\"{item.start}\">{item.start} <a href=\"https://example.org/?p={item.start}\">x</a></p>"}}}`, `,{"key":"start","label":"Starting password"}`))
	r := runMessages(t, e, "secret", "login,start\nada,Blue+Kettle&41<Lamp\n")
	f.mu.Lock()
	html, _ := f.calls[len(f.calls)-1].input["body_html"].(string)
	f.mu.Unlock()
	if r.State != RunDone || !strings.Contains(html, ">Blue&#43;Kettle&amp;41&lt;Lamp <") {
		t.Fatalf("%s %q", r.State, html)
	}
	kept, err := st.loadThing(r.Plan.Blocks()[0].Things.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Marshalled without escaping, so that the text is as it is.
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(kept); err != nil {
		t.Fatal(err)
	}
	if s := b.String(); strings.Contains(s, "Kettle") || strings.Contains(s, "Blue") || !strings.Contains(s, Redacted) {
		t.Errorf("the run keeps the password: %s", s)
	}
}

func TestAValueInATextForAFormattedMailIsText(t *testing.T) {
	file := strings.Replace(messageTask(message("Hello", ""), ""), `"to":{"item":"login"}`, `"to":{"item":"login"},"body_html":{"text":"<p>{item.login}</p>"}`, 1)
	e, f := ownEngine(t, testStore(t), map[string]string{"x": file})
	r := runMessages(t, e, "x", "login\n<b>Ada</b>\n")
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := f.calls[len(f.calls)-1].input["body_html"]; r.State != RunDone || got != "<p>&lt;b&gt;Ada&lt;/b&gt;</p>" {
		t.Errorf("%s %v", r.State, got)
	}
}

func ownTask(t *testing.T, e *Engine, id string) contract.OwnTask {
	t.Helper()
	f, err := e.cfg.Own.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return f.Task
}

func TestAKeptMessageIsSentOnce(t *testing.T) {
	st := testStore(t)
	e, f := ownEngine(t, st, map[string]string{"hold": messageTask(message("Hello {item.login}", `,"hold":true`), "")})
	r := runMessages(t, e, "hold", "login\nada\nben\ncleo\n")
	if r.State != RunDone || r.HeldOf() != 3 || len(sentTexts(f)) != 0 {
		t.Fatalf("%s, %d wait, %q sent", r.State, r.HeldOf(), sentTexts(f))
	}
	all, err := e.Held()
	if err != nil || len(all) != 3 || all[0].Message != "Hello" || all[0].Thing == "" {
		t.Fatalf("%v %+v", err, all)
	}
	raw, err := os.ReadFile(st.notePath(heldDir, all[0].ID))
	if err != nil || strings.Contains(string(raw), "Hello") {
		t.Errorf("%v: a message is kept as it is", err)
	}
	if _, err := e.SendHeld(t.Context(), all[0].ID, By{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendHeld(t.Context(), all[0].ID, By{}, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("sent twice: %v", err)
	}
	if err := e.DropHeld(all[1].ID, By{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendHeld(t.Context(), all[1].ID, By{}, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("a dropped one was sent: %v", err)
	}

	// incentru stopped while it sent the third: nobody can tell whether it went.
	m := all[2]
	if err := e.markHeld(&m, HeldSending, "", nil); err != nil {
		t.Fatal(err)
	}
	if left, err := e.Held(); err != nil || len(left) != 1 || left[0].State != HeldUnclear {
		t.Fatalf("%v %+v", err, left)
	}
	if n, err := e.SendAllHeld(t.Context(), nil, By{}, nil); n != 0 || err != nil {
		t.Errorf("sent by itself: %d %v", n, err)
	}
	if _, err := e.SendHeld(t.Context(), m.ID, By{}, false); !errors.Is(err, ErrUnclear) {
		t.Errorf("sent without a question: %v", err)
	}
	if _, err := e.SendHeld(t.Context(), m.ID, By{}, true); err != nil {
		t.Errorf("sent again on purpose: %v", err)
	}
	if got := sentTexts(f); len(got) != 2 {
		t.Errorf("sent: %q", got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	asked, turnedDown := 0, 0
	for _, x := range f.entries {
		switch x.Approval {
		case activity.ApprovalRequested:
			asked++
		case activity.ApprovalRejected:
			turnedDown++
		}
	}
	if asked != 3 || turnedDown != 1 {
		t.Errorf("the activity record says %d waited and %d were not sent", asked, turnedDown)
	}
}

func TestAKeptMessageWhoseSystemIsGoneStays(t *testing.T) {
	e, f := ownEngine(t, testStore(t), map[string]string{"hold": messageTask(message("Hello", `,"hold":true`), "")})
	runMessages(t, e, "hold", "login\nada\n")
	conns := e.cfg.Conns
	e.cfg.Conns = func() ([]Conn, error) { return nil, nil }
	all, _ := e.Held()
	if _, err := e.SendHeld(context.Background(), all[0].ID, By{}, false); err == nil {
		t.Fatal("it was sent")
	}
	if all, _ = e.Held(); len(all) != 1 || all[0].Why == nil || all[0].State != HeldWaiting {
		t.Fatalf("%+v", all)
	}
	e.cfg.Conns = conns
	f.mu.Lock()
	f.now = f.now.Add(HeldFor + time.Hour)
	f.mu.Unlock()
	e.dropOldHeld(e.cfg.Now())
	if all, _ = e.Held(); len(all) != 0 {
		t.Errorf("it waits for ever: %+v", all)
	}
}

func TestAMessageHasVersions(t *testing.T) {
	st := testStore(t)
	e, _ := ownEngine(t, st, map[string]string{"x": messageTask(message("0", ""), "")})
	change := func(text string) {
		t.Helper()
		m := ownTask(t, e, "x").Messages["m"]
		m.Texts = map[string]contract.OwnWords{"en": {Text: text}}
		if _, err := e.SaveMessage(t.Context(), "x", "m", m, "Ada", nil); err != nil {
			t.Fatal(err)
		}
	}
	for range MaxVersions + 5 {
		change("other")
		change("1")
	}
	all, err := e.MessageVersions("x", "m")
	if err != nil || len(all) != MaxVersions || all[0].Message.Texts["en"].Text != "other" || all[0].By != "Ada" {
		t.Fatalf("%v %d %+v", err, len(all), all[0])
	}
	if _, err := e.RestoreMessage(t.Context(), "x", "m", all[0].At, ""); err != nil || ownTask(t, e, "x").Messages["m"].Texts["en"].Text != "other" {
		t.Errorf("restored: %v", err)
	}
	old := "of an older task"
	if _, err := e.SaveOwn(ownTask(t, e, "x"), "", &old); !errors.Is(err, ErrMessagesChanged) {
		t.Errorf("%v", err)
	}
	bad := ownTask(t, e, "x").Messages["m"]
	bad.Texts = map[string]contract.OwnWords{"en": {Text: "{item.nothing}"}}
	if _, err := e.SaveMessage(t.Context(), "x", "m", bad, "", nil); err == nil {
		t.Error("a message that names nothing was kept")
	}
	if err := e.DeleteOwn(t.Context(), "x"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(st.State, Dir, versionsDir)); len(left) != 0 {
		for _, x := range left {
			if !strings.HasSuffix(x.Name(), "lock") {
				t.Errorf("the versions stay: %s", x.Name())
			}
		}
	}
}

func TestASharedTaskCarriesItsMessagesWithoutNames(t *testing.T) {
	file := messageTask(`{"name":"Hello from Mei","passwords":true,"language":"en","texts":{
  "en":{"text":"Hello {item.login}, ask Mei. {ask.greeting}"},"ro":{"text":"Salut {item.login}, scrie la Mei."}}}`, "")
	file = strings.Replace(file, `"tables":[`, `"inputs":[{"key":"greeting","label":"Last words","type":"text"}],"tables":[`, 1)
	e, _ := ownEngine(t, testStore(t), map[string]string{"x": file})
	d, err := e.Def(t.Context(), PrefixOwn+"x")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := d.Share(func(s string) string { return strings.ReplaceAll(s, "Mei", "[person 1]") })
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(shared.Task)
	m, ok := shared.Task.Messages["m1"]
	if !ok || strings.Contains(string(b), "Mei") || m.Passwords || !shared.Reworded || len(shared.Passwords) != 1 ||
		!strings.Contains(m.Texts["en"].Text, "Hello {item.login}, ask [person 1].") || m.Texts["ro"].Text != "Salut {item.login}, scrie la [person 1]." {
		t.Fatalf("%s", b)
	}
	if strings.Contains(m.Texts["en"].Text, "ask.greeting") {
		t.Errorf("the message names a question by its old key: %s", b)
	}
	if ownTask(t, e, "x").Messages["m"].Passwords != true {
		t.Error("sharing changed the task")
	}
}

func TestChangingAMessageIsNoChangeOfWhatATaskDoes(t *testing.T) {
	a, err := contract.ParseOwnTask([]byte(messageTask(message("Hello", ""), "")))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := contract.ParseOwnTask([]byte(messageTask(message("Good morning", ""), "")))
	if besideSum(&a) != besideSum(&b) || fileSum(&a) == fileSum(&b) {
		t.Error("the words of a message count as what the task does")
	}
}
