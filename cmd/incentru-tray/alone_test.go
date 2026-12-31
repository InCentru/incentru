// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
)

// program writes a file that may run at dir/name and returns its path.
func program(t *testing.T, dir, name, text string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstalledApps(t *testing.T) {
	state := t.TempDir()
	root, err := filepath.EvalSymlinks(t.TempDir()) // the apps found are named by their real paths
	if err != nil {
		t.Fatal(err)
	}
	both := func(name string) string {
		dir := filepath.Join(root, name)
		program(t, dir, "incentru", "x")
		return program(t, dir, "incentru-tray", "x")
	}
	self := program(t, filepath.Join(root, "downloads"), "incentru-tray", "x")
	only := filepath.Join(root, "command")
	program(t, only, "incentru", "x")
	usual, last := both("usual"), both("last")
	dirs := []string{filepath.Dir(self), only, filepath.Join(root, "nothing"), filepath.Dir(usual), filepath.Dir(usual)}

	if got := installedApps(self, state, dirs); !slices.Equal(got, []string{usual}) {
		t.Fatalf("found %v", got)
	}
	// The app that ran last goes first, wherever it is.
	if err := client.WriteDesktop(state, client.Desktop{Tray: last, Version: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if got := installedApps(self, state, dirs); !slices.Equal(got, []string{last, usual}) {
		t.Fatalf("found %v", got)
	}
	// A record a lone copy left of itself is not an installed app.
	if err := client.WriteDesktop(state, client.Desktop{Tray: self, Version: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if got := installedApps(self, state, dirs); !slices.Equal(got, []string{usual}) {
		t.Fatalf("found %v", got)
	}
}

func TestAloneHandsOverWithTheSameOptions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the app")
	}
	root, state := t.TempDir(), t.TempDir()
	said := filepath.Join(root, "said")
	dir := filepath.Join(root, "installed")
	program(t, dir, "incentru", "x")
	tray := program(t, dir, "incentru-tray", "#!/bin/sh\necho \"$@\" > '"+said+".new' && mv '"+said+".new' '"+said+"'\n")
	if err := client.WriteDesktop(state, client.Desktop{Tray: tray, Version: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(state, "desktop.json"))
	a := newApp(program(t, filepath.Join(root, "downloads"), "incentru-tray", "x"), state)
	if code := a.alone([]string{"--page", "settings/update"}, false); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	var got []byte
	for range 100 {
		if got, _ = os.ReadFile(said); len(got) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if string(got) != "--page settings/update\n" {
		t.Fatalf("the installed app got %q", got)
	}
	if after, _ := os.ReadFile(filepath.Join(state, "desktop.json")); string(after) != string(before) {
		t.Fatalf("desktop.json is %s", after)
	}
}

func TestPlaces(t *testing.T) {
	getenv := func(k string) string { return map[string]string{"LOCALAPPDATA": "/local"}[k] }
	for goos, want := range map[string]string{
		"linux": "/usr/bin", "darwin": "/Applications/InCentru.app/Contents/MacOS", "windows": filepath.Join("/local", "Programs", "InCentru")} {
		if got := places(goos, getenv); !slices.Contains(got, filepath.FromSlash(want)) && !slices.Contains(got, want) {
			t.Errorf("%s: %v", goos, got)
		}
	}
	if filepath.Base(besideApp(background.TrayName)) != strings.Replace("incentruEXE", "EXE", map[bool]string{true: ".exe"}[runtime.GOOS == "windows"], 1) {
		t.Errorf("beside the app is %s", besideApp(background.TrayName))
	}
}

func get(t *testing.T, url, lang string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Accept-Language", lang)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestMessagePage(t *testing.T) {
	state := t.TempDir()
	if err := os.WriteFile(logPath(state), []byte("the port <8765> is taken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pages := &messages{logPath: logPath(state), owner: func() string { return ownerLang(state) }}
	f := fault{kind: faultStops, detail: "the port <8765> is taken"}
	link, origin, err := pages.put(f.message())
	if err != nil {
		t.Fatal(err)
	}
	_, page := get(t, link, "en")
	for _, want := range []string{"InCentru did not start", "InCentru starts and stops again at once.", "&lt;8765&gt;", "Try again", "Show the log"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	if strings.Contains(page, downloadURL) {
		t.Error("the page offers the download")
	}
	if _, page := get(t, link, "ro-RO,ro;q=0.9"); !strings.Contains(page, "InCentru nu a pornit") {
		t.Error("the page is not in the computer's language")
	}
	base, _, _ := strings.Cut(link, "?")
	if _, log := get(t, base+"log", "en"); !strings.Contains(log, "<8765>") {
		t.Errorf("the log is %q", log)
	}
	if code, _ := get(t, origin+"/log", "en"); code != http.StatusNotFound {
		t.Errorf("the log without the key: %d", code)
	}
	again, _, _ := pages.put(message{title: f.say, text: f.say, get: true})
	if again == link {
		t.Error("the next message has the same address")
	}
	if _, page := get(t, again, "en"); !strings.Contains(page, downloadURL) || strings.Contains(page, `id="again"`) {
		t.Error("the page has the wrong buttons")
	}
}

func TestStartFault(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "incentru")
	if f := startFault(missing, errors.New("no such file")); f.kind != faultMissing || !strings.Contains(f.say("en"), missing) {
		t.Errorf("missing: %+v", f)
	}
	there := program(t, dir, "there", "x")
	if f := startFault(there, os.ErrPermission); f.kind != faultDenied {
		t.Errorf("not allowed: %+v", f)
	}
	if f := startFault(there, errors.New("exec format error")); f.kind != faultBroken || f.detail != "exec format error" {
		t.Errorf("damaged: %+v", f)
	}
}

func TestLastWords(t *testing.T) {
	for log, want := range map[string]string{
		"":                                "",
		"2026/01/02 03:04:05 the app\n":   "",
		"one\ntwo\n2026/01/02 03:04:05 x": "two",
		"panic: boom\n\ngoroutine 1 [running]:\nmain.main()\n": "panic: boom",
		"a\x1b[31mb\n": "a [31mb",
	} {
		if got := lastWords(log); got != want {
			t.Errorf("lastWords(%q) = %q, not %q", log, got, want)
		}
	}
	if got := []rune(lastWords(strings.Repeat("é", 1000))); len(got) != maxDetail+1 {
		t.Errorf("%d characters", len(got))
	}
}

func TestLogKeepsItsEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tray.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("a line\n", maxLog/7+10)+"the last\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openLog(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	raw, _ := os.ReadFile(path)
	if len(raw) > maxLog/4 || !strings.HasPrefix(string(raw), "a line\n") || !strings.HasSuffix(string(raw), "the last\n") {
		t.Fatalf("%d bytes left", len(raw))
	}
}

// fakeWindow keeps what the window was asked to show.
type fakeWindow struct{ links chan string }

func (w fakeWindow) show(link, _ string) bool {
	if link != "" {
		w.links <- link
	}
	return true
}
func (fakeWindow) eval(string) {}
func (fakeWindow) quit()       {}

// shown waits for the next page the window shows and returns its text.
func (w fakeWindow) shown(t *testing.T) string {
	t.Helper()
	select {
	case link := <-w.links:
		_, page := get(t, link, "en")
		return page
	case <-time.After(20 * time.Second):
		t.Fatal("the window shows nothing")
		return ""
	}
}

func TestOpenSaysWhyTheClientDoesNotStart(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	state := t.TempDir()
	a := newApp(filepath.Join(t.TempDir(), "incentru-tray"), state)
	w := fakeWindow{links: make(chan string, 4)}
	a.win = w

	a.handle(request{Cmd: "open", Route: "approvals"})
	if page := w.shown(t); !strings.Contains(page, "A part of InCentru is missing") || !strings.Contains(page, downloadURL) {
		t.Fatalf("the page is %s", page)
	}
	if runtime.GOOS == "windows" {
		return // a shell script stands in for incentru below
	}

	// Try again finds a program that starts and stops, and says what it said.
	log, err := openLog(logPath(state))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	a.log = log
	program(t, filepath.Dir(a.incentru), "incentru", "#!/bin/sh\necho 'the folder is read-only' >&2\nexit 1\n")
	a.waitTrouble(t)
	// Failures from before the owner asked again do not cut the new try short.
	a.mu.Lock()
	a.sup.failures = []time.Time{time.Now(), time.Now(), time.Now()}
	a.mu.Unlock()
	a.fromPage(`{"again":true}`)
	if page := w.shown(t); !strings.Contains(page, "starts and stops again") || !strings.Contains(page, "the folder is read-only") {
		t.Fatalf("the page is %s", page)
	}
	a.waitTrouble(t)

	// Closing the window ends it: what comes later opens nothing.
	a.windowClosed()
	a.recovered()
	select {
	case link := <-w.links:
		t.Fatalf("the window opened again at %s", link)
	case <-time.After(300 * time.Millisecond):
	}
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
}

// waitTrouble waits until the app knows that its window says what is wrong.
func (a *app) waitTrouble(t *testing.T) {
	t.Helper()
	for range 100 {
		a.mu.Lock()
		there := a.troubled != nil
		a.mu.Unlock()
		if there {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the window does not say what is wrong")
}
