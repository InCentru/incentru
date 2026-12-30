// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// fakeClip is a clipboard that keeps everything ever put on it.
type fakeClip struct {
	now   string
	mark  uint64
	seen  []string
	other string // what the person copies while the text is being made safe
	stuck bool   // it cannot be changed any more once the text was taken
}

func (c *fakeClip) take(holding string) (string, uint64, error) {
	if c.now == "" {
		return "", 0, errNoText
	}
	text := c.now
	if holding != "" {
		c.now = holding
		c.seen = append(c.seen, holding)
	}
	mark := c.mark
	if c.other != "" {
		c.now, c.mark = c.other, c.mark+1
	}
	return text, mark, nil
}

func (c *fakeClip) put(mark uint64, text string) error {
	if mark != c.mark {
		return errChanged
	}
	if c.stuck {
		return errors.New("stuck")
	}
	c.now = text
	c.seen = append(c.seen, text)
	return nil
}

func (c *fakeClip) say(string, string) bool { return true }

// clientApp is an app whose Client is h.
func clientApp(t *testing.T, h http.HandlerFunc) *app {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/app" {
			fmt.Fprint(w, `{"labels":{}}`)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	a := newApp("incentru-tray", t.TempDir())
	if err := os.WriteFile(filepath.Join(a.stateDir, "client.json"), []byte(`{"port":`+u.Port()+`,"key":"k"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a.quitting = true // the Client is not the app's to start here
	return a
}

func safeClient(w http.ResponseWriter, r *http.Request) {
	var in struct{ Text string }
	_ = json.NewDecoder(r.Body).Decode(&in)
	from, to := "Mei", "[name 1]"
	if r.URL.Path == "/api/app/names-back" {
		from, to = to, from
	}
	out := strings.ReplaceAll(in.Text, from, to)
	_ = json.NewEncoder(w).Encode(client.Clip{Text: out, Title: "1 name replaced", Body: "Read it", Changed: out != in.Text})
}

func TestCopySafeNeverLeavesTheRealTextMeanwhile(t *testing.T) {
	a := clientApp(t, safeClient)
	c := &fakeClip{now: "Mei called"}
	title, body := a.copyWith(c, copySafe)
	if c.now != "[name 1] called" || title != "1 name replaced" || body != "Read it" {
		t.Fatalf("clipboard %q, said %q %q", c.now, title, body)
	}
	if len(c.seen) != 2 || c.seen[0] != english["clip_holding"] {
		t.Fatalf("the clipboard held %q", c.seen)
	}
	if title, _ = a.copyWith(c, copyBack); c.now != "Mei called" || len(c.seen) != 3 {
		t.Fatalf("back: %q, said %q, held %q", c.now, title, c.seen)
	}
	c = &fakeClip{now: "Hello"}
	if a.copyWith(c, copyBack); len(c.seen) != 0 {
		t.Fatalf("a text with nothing to put back was replaced: %q", c.seen)
	}
}

func TestCopySafeThatFailsPutsTheTextBackAndSaysSo(t *testing.T) {
	refuse := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		fmt.Fprint(w, `{"error":"The text is too long."}`)
	}
	a := clientApp(t, refuse)
	c := &fakeClip{now: "Mei called"}
	if title, body := a.copyWith(c, copySafe); c.now != "Mei called" || title != english["safe_failed"] || body != "The text is too long." {
		t.Fatalf("clipboard %q, said %q %q", c.now, title, body)
	}
	c = &fakeClip{now: "Mei called", stuck: true}
	if title, _ := a.copyWith(c, copySafe); c.now != english["clip_holding"] || title != english["safe_lost"] {
		t.Fatalf("clipboard %q, said %q", c.now, title)
	}
	c = &fakeClip{now: "[name 1] called"}
	if title, _ := a.copyWith(c, copyBack); len(c.seen) != 0 || title != english["back_failed"] {
		t.Fatalf("back: held %q, said %q", c.seen, title)
	}
	// An answer with no text is no safe text.
	a = clientApp(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{}`) })
	c = &fakeClip{now: "Mei called"}
	if title, _ := a.copyWith(c, copySafe); c.now != "Mei called" || title != english["safe_failed"] {
		t.Fatalf("clipboard %q, said %q", c.now, title)
	}
}

func TestCopySafeLeavesWhatWasCopiedMeanwhile(t *testing.T) {
	for _, h := range []http.HandlerFunc{safeClient, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }} {
		for _, what := range []string{copySafe, copyBack} {
			c := &fakeClip{now: "Mei and [name 1]", other: "something else"}
			if _, body := clientApp(t, h).copyWith(c, what); what == copySafe && body != english["clip_changed"] || c.now != "something else" {
				t.Fatalf("%s: clipboard %q, said %q", what, c.now, body)
			}
		}
	}
}

func TestCopySafeNeedsText(t *testing.T) {
	c := &fakeClip{}
	if _, body := clientApp(t, safeClient).copyWith(c, copySafe); body != english["clip_no_text"] || len(c.seen) != 0 {
		t.Fatalf("said %q, held %q", body, c.seen)
	}
}

func TestOnlyThisComputerAsksForACopy(t *testing.T) {
	for r, want := range map[request]bool{
		{Cmd: "copy", What: "safe"}: true, {Cmd: "copy", What: "back"}: true,
		{Cmd: "copy"}: false, {Cmd: "copy", What: "all"}: false, {Cmd: "copy", What: "safe", Route: "home"}: false,
		{Cmd: "open", What: "safe"}: false, {Cmd: "quit", What: "safe"}: false, {Cmd: "open"}: true,
	} {
		if r.valid() != want {
			t.Errorf("%+v: valid is %v", r, !want)
		}
	}
	// A web page can open links: one that names the copy only opens its page.
	for _, link := range []string{"incentru://copy-safe", "incentru://copy?what=safe", "incentru://names-back"} {
		if _, err := applink.Parse(link); err == nil {
			t.Errorf("%s is a link", link)
		}
	}
	if l, err := applink.Parse("incentru://copy/safe"); err == nil && (l.Approve != "" || l.Screen != "copy") {
		t.Errorf("the link does more than open a page: %+v", l)
	}
	if code := run([]string{"--copy", "everything"}); code != 2 {
		t.Errorf("--copy everything: %d", code)
	}
}

func TestMenuOffersCopyingWhereItCan(t *testing.T) {
	st := &client.AppState{Labels: map[string]string{"safe": "Fă sigur"}, Paused: true}
	m := menuItems(st, false, true)
	if s, b := m[slotSafe], m[slotBack]; !s.shown || !s.enabled || s.text != "Fă sigur" || !b.shown || !b.enabled || b.text != english["back"] {
		t.Fatalf("got %+v %+v", s, b)
	}
	if m = menuItems(nil, false, true); m[slotSafe].enabled || !m[slotSafe].shown {
		t.Fatalf("before the Client answers: %+v", m[slotSafe])
	}
	if m = menuItems(st, false, false); m[slotSafe].shown || m[slotBack].shown {
		t.Fatal("shown with no clipboard")
	}
}

// fakeBinder counts what is asked of the system.
type fakeBinder struct {
	mu           sync.Mutex
	binds, frees int
	safe         string
	state        string
}

func (b *fakeBinder) bind(safe, _ local.Keys, _ func(string)) client.ShortcutState {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.binds++
	b.safe = safe.String()
	return client.ShortcutState{State: b.state}
}

func (b *fakeBinder) unbind() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.frees++
}

func TestShortcutsFollowTheSettings(t *testing.T) {
	told := make(chan string, 8)
	a := clientApp(t, func(w http.ResponseWriter, r *http.Request) {
		var in client.ShortcutState
		_ = json.NewDecoder(r.Body).Decode(&in)
		told <- in.State
	})
	b := &fakeBinder{state: client.ShortcutsTaken}
	a.clip, a.binder = &fakeClip{}, b
	asked := time.Now()
	sync := func(v client.ShortcutsView) {
		t.Helper()
		// Each settings read follows both the previous read and the last sync.
		a.keys.mu.Lock()
		if a.keys.done.After(asked) {
			asked = a.keys.done
		}
		a.keys.mu.Unlock()
		asked = asked.Add(time.Second)
		a.syncShortcuts(v, asked)
		for range 200 {
			a.keys.mu.Lock()
			busy := a.keys.busy
			a.keys.mu.Unlock()
			if !busy {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("still busy")
	}
	view := func(on bool, safe, state string) client.ShortcutsView {
		return client.ShortcutsView{Shortcuts: local.Shortcuts{On: on, Safe: safe, Back: "Ctrl+Alt+Shift+V"}, ShortcutState: client.ShortcutState{State: state}}
	}
	check := func(what string, binds, frees int, state string) {
		t.Helper()
		if b.binds != binds || b.frees != frees {
			t.Fatalf("%s: asked %d times and gave back %d times", what, b.binds, b.frees)
		}
		select {
		case got := <-told:
			if got != state || state == "none" {
				t.Fatalf("%s: told %q", what, got)
			}
		default:
			if state != "none" {
				t.Fatalf("%s: the Client was not told", what)
			}
		}
	}
	const keys = "Ctrl+Alt+Shift+C"
	sync(view(false, keys, ""))
	check("off", 0, 0, "none")
	sync(view(true, keys, ""))
	check("on", 1, 0, "taken")
	sync(view(true, keys, "taken"))
	check("nothing new", 1, 0, "none")
	b.state = client.ShortcutsOn
	sync(view(true, keys, "")) // saved again
	check("again", 2, 1, "on")
	sync(view(true, keys, "")) // the Client started again
	check("told again", 2, 1, "on")
	sync(view(true, "Ctrl+Alt+F5", ""))
	check("other keys", 3, 2, "on")
	if b.safe != "Ctrl+Alt+F5" {
		t.Fatalf("asked for %s", b.safe)
	}
	sync(view(false, "Ctrl+Alt+F5", ""))
	check("off again", 3, 3, "none")
	a.binder = nil
	sync(view(true, keys, ""))
	check("no shortcuts here", 3, 3, "unsupported")
}
