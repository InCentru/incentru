// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newHarnessIn(t *testing.T, dir string, now time.Time) *harness {
	h := &harness{t: t, now: now}
	s, err := Start(Config{Ops: fakeOps{}, StateDir: dir, Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	h.s, h.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	return h
}

func (h *harness) newLink(header map[string]string) (string, int) {
	w := h.do("POST", "/api/link", "{}", header)
	var out struct{ URL string }
	json.Unmarshal(w.Body.Bytes(), &out)
	return out.URL, w.Code
}

func (h *harness) exchange(url string) (string, int) {
	_, t, _ := strings.Cut(url, "#t=")
	w := h.do("POST", "/api/session", `{"token":"`+t+`"}`, nil)
	var out struct{ Session string }
	json.Unmarshal(w.Body.Bytes(), &out)
	return out.Session, w.Code
}

func (h *harness) overview(session string) int {
	return h.do("GET", "/api/overview", "", map[string]string{"Authorization": "Bearer " + session}).Code
}

func TestLaunchKeyGivesNewLinks(t *testing.T) {
	h := newHarness(t)
	key := map[string]string{"Authorization": "Bearer " + h.s.Key()}
	if _, code := h.newLink(nil); code != 401 {
		t.Fatalf("no key: %d", code)
	}
	if _, code := h.newLink(map[string]string{"Authorization": "Bearer nope"}); code != 401 {
		t.Fatalf("wrong key: %d", code)
	}
	session := h.session()
	if _, code := h.newLink(map[string]string{"Authorization": "Bearer " + session}); code != 401 {
		t.Fatalf("a session is not the key: %d", code)
	}
	if _, code := h.newLink(map[string]string{"Authorization": key["Authorization"], "Origin": "https://example.com"}); code != 403 {
		t.Fatalf("from another site: %d", code)
	}
	if _, code := h.newLink(map[string]string{"Authorization": key["Authorization"], "Sec-Fetch-Site": "cross-site"}); code != 403 {
		t.Fatalf("cross-site: %d", code)
	}
	if h.overview(h.s.Key()) != 401 {
		t.Fatal("the key opens the API")
	}
	a, code := h.newLink(key)
	b, _ := h.newLink(key)
	if code != 200 || !strings.HasPrefix(a, "http://"+h.host+"/#t=") || a == b {
		t.Fatalf("links %d %q %q", code, a, b)
	}
	for _, link := range []string{b, a} {
		s, code := h.exchange(link)
		if code != 200 || h.overview(s) != 200 {
			t.Fatalf("exchange %d", code)
		}
		if _, code := h.exchange(link); code != 403 {
			t.Fatalf("second exchange: %d", code)
		}
	}
	if h.overview(session) != 200 {
		t.Fatal("a new session signed the first browser out")
	}
}

func TestOldLinksMakeRoom(t *testing.T) {
	h := newHarness(t)
	key := map[string]string{"Authorization": "Bearer " + h.s.Key()}
	var links []string
	for range maxLinks + 2 {
		h.now = h.now.Add(time.Second)
		l, _ := h.newLink(key)
		links = append(links, l)
	}
	if _, code := h.exchange(links[0]); code != 403 {
		t.Fatalf("the oldest link still works: %d", code)
	}
	if _, code := h.exchange(links[len(links)-1]); code != 200 {
		t.Fatalf("the newest link: %d", code)
	}
}

func TestSessionsOutliveARestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	a := newHarnessIn(t, dir, now)
	session := a.session()
	raw, err := os.ReadFile(filepath.Join(dir, sessionsFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), session) {
		t.Fatal("the session token is written down")
	}
	if fi, _ := os.Stat(filepath.Join(dir, sessionsFile)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	b := newHarnessIn(t, dir, now.Add(time.Hour))
	if b.overview(session) != 200 {
		t.Fatal("the session did not survive the restart")
	}
	c := newHarnessIn(t, dir, now.Add(time.Hour+SessionIdle+time.Minute))
	if c.overview(session) != 401 {
		t.Fatal("an idle session still works")
	}
	if err := ForgetSessions(dir); err != nil {
		t.Fatal(err)
	}
	if d := newHarnessIn(t, t.TempDir(), now); d.overview(session) != 401 {
		t.Fatal("a session works on another state directory")
	}
}

func TestIdleSessionExpires(t *testing.T) {
	h := newHarness(t)
	session := h.session()
	h.now = h.now.Add(SessionIdle - time.Minute)
	if h.overview(session) != 200 {
		t.Fatal("used in time")
	}
	h.now = h.now.Add(SessionIdle - time.Minute)
	if h.overview(session) != 200 {
		t.Fatal("using a session keeps it")
	}
	h.now = h.now.Add(SessionIdle + time.Minute)
	if h.overview(session) != 401 {
		t.Fatal("idle too long")
	}
}

func TestTooManySessionsDropTheLeastUsed(t *testing.T) {
	h := newHarness(t)
	key := map[string]string{"Authorization": "Bearer " + h.s.Key()}
	var sessions []string
	for range maxSessions + 1 {
		h.now = h.now.Add(time.Second)
		l, _ := h.newLink(key)
		s, _ := h.exchange(l)
		sessions = append(sessions, s)
	}
	if h.overview(sessions[0]) != 401 || h.overview(sessions[1]) != 200 || h.overview(sessions[maxSessions]) != 200 {
		t.Fatal("the least used session should go")
	}
}

func TestStopNeedsTheKey(t *testing.T) {
	h := newHarness(t)
	done := make(chan error, 1)
	go func() { done <- h.s.Serve(context.Background()) }()
	if w := h.do("POST", "/api/stop", "{}", map[string]string{"Authorization": "Bearer " + h.session()}); w.Code != 401 {
		t.Fatalf("a session stops the Client: %d", w.Code)
	}
	if w := h.do("POST", "/api/stop", "{}", map[string]string{"Authorization": "Bearer " + h.s.Key()}); w.Code != 200 {
		t.Fatalf("stop: %d", w.Code)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the Client did not stop")
	}
}

func TestClientFile(t *testing.T) {
	dir := t.TempDir()
	if _, _, ok := ReadClient(dir); ok || ReadPort(dir) != DefaultPort {
		t.Fatal("no file")
	}
	if err := WriteClient(dir, 7500, "k1"); err != nil {
		t.Fatal(err)
	}
	if port, key, ok := ReadClient(dir); !ok || port != 7500 || key != "k1" || ReadPort(dir) != 7500 {
		t.Fatalf("read %d %q %v", port, key, ok)
	}
	if err := RemoveClient(dir, "k2"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := ReadClient(dir); !ok {
		t.Fatal("another Client's file was removed")
	}
	if err := RemoveClient(dir, "k1"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := ReadClient(dir); ok {
		t.Fatal("the file is left")
	}
}
