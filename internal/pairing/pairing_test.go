// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package pairing

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// listen serves s's listener for apps on loopback, answering "hello" to paired apps.
func listen(t *testing.T, s *Server) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", s.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	hello := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app, _ := AppOf(r)
		io.WriteString(w, "hello "+app.Name)
	})
	srv := &http.Server{Handler: s.Handler(func() string { return "Office server" }, hello)}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String()
}

func newServer(t *testing.T) *Server {
	t.Helper()
	s, err := OpenServer(t.TempDir(), "office-server")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newApp(t *testing.T) *Servers {
	t.Helper()
	a, err := OpenServers(t.TempDir(), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func get(t *testing.T, app Identity, fingerprint, address string) (int, string) {
	t.Helper()
	c := &http.Client{Transport: Transport(app, fingerprint, nil), Timeout: 5 * time.Second}
	resp, err := c.Get("https://" + address + "/api/me")
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestPairThenTalkOverPinnedKeys(t *testing.T) {
	s, app := newServer(t), newApp(t)
	address := listen(t, s)
	code, _, err := s.NewCode("")
	if err != nil {
		t.Fatal(err)
	}
	typed := strings.ToLower(ShowCode(code))
	p, err := Pair(context.Background(), app.Identity(), "Alex's laptop", address, typed, s.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Office server" || !SameFingerprint(p.Fingerprint, s.Fingerprint()) {
		t.Fatalf("paired = %+v", p)
	}
	if apps := s.Apps(); len(apps) != 1 || apps[0].Name != "Alex's laptop" {
		t.Fatalf("apps = %+v", apps)
	}
	if code, body := get(t, app.Identity(), p.Fingerprint, address); code != 200 || body != "hello Alex's laptop" {
		t.Fatalf("paired app: %d %q", code, body)
	}
	entry, err := app.Add(p, address, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	again, err := OpenServers(filepath.Dir(filepath.Dir(app.path)), "laptop")
	if err != nil || len(again.List()) != 1 || again.List()[0].ID != entry.ID ||
		again.Identity().Fingerprint != app.Identity().Fingerprint {
		t.Fatalf("the app's servers were not kept: %v %+v", err, again.List())
	}

	// A second computer with the same name pairs beside the first under a name of its own.
	other := newApp(t)
	code, _, err = s.NewCode("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(context.Background(), other.Identity(), "Alex's laptop", address, code, ""); err != nil {
		t.Fatal(err)
	}
	if apps := s.Apps(); len(apps) != 2 || apps[0].Name != "Alex's laptop" || apps[1].Name != "Alex's laptop (2)" {
		t.Fatalf("apps = %+v", apps)
	}

	// Unpairing takes effect on the next request, on the same kept-alive connection too.
	if ok, err := s.Unpair("Alex's laptop"); !ok || err != nil {
		t.Fatalf("unpair = %v, %v", ok, err)
	}
	if code, _ := get(t, app.Identity(), p.Fingerprint, address); code != http.StatusUnauthorized {
		t.Fatalf("an unpaired app got %d", code)
	}
}

func TestAnAppThatNeverPairedIsRefused(t *testing.T) {
	s, app := newServer(t), newApp(t)
	address := listen(t, s)
	if code, _ := get(t, app.Identity(), s.Fingerprint(), address); code != http.StatusUnauthorized {
		t.Fatalf("got %d", code)
	}
}

func TestTheAppRefusesAServerWithAnotherKey(t *testing.T) {
	s, other, app := newServer(t), newServer(t), newApp(t)
	address := listen(t, s)
	if code, _ := get(t, app.Identity(), other.Fingerprint(), address); code != 0 {
		t.Fatalf("the app talked to a server with another key: %d", code)
	}
	code, _, _ := s.NewCode("")
	if _, err := Pair(context.Background(), app.Identity(), "laptop", address, code, other.Fingerprint()); !errors.Is(err, ErrNotServer) {
		t.Fatalf("pairing with the wrong key = %v", err)
	}
}

func TestAWrongCodeFailsAndSpendsTheCode(t *testing.T) {
	s, app := newServer(t), newApp(t)
	address := listen(t, s)
	code, _, _ := s.NewCode("")
	wrong, _ := NewCode()
	if _, err := Pair(context.Background(), app.Identity(), "laptop", address, wrong, ""); !errors.Is(err, ErrCode) {
		t.Fatalf("wrong code = %v", err)
	}
	if _, err := Pair(context.Background(), app.Identity(), "laptop", address, code, ""); !errors.Is(err, ErrCode) {
		t.Fatalf("the right code after a wrong try = %v; want it spent", err)
	}
	if len(s.Apps()) != 0 {
		t.Fatal("an app was paired")
	}
}

func TestAnExpiredCodeFails(t *testing.T) {
	s, app := newServer(t), newApp(t)
	address := listen(t, s)
	code, _, _ := s.NewCode("")
	s.mu.Lock()
	s.now = func() time.Time { return time.Now().Add(CodeLife + time.Second) }
	s.mu.Unlock()
	if _, err := Pair(context.Background(), app.Identity(), "laptop", address, code, ""); !errors.Is(err, ErrCode) {
		t.Fatalf("expired code = %v", err)
	}
}

// A relay in the middle holds its own TLS connection with each side: the proofs bind to the
// connection, so it cannot pair even when it passes the right code along unchanged.
func TestARelayInTheMiddleCannotPair(t *testing.T) {
	s, app := newServer(t), newApp(t)
	address := listen(t, s)
	relayKey, err := LoadIdentity(filepath.Join(t.TempDir(), "relay.json"), "relay")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{relayKey.Cert}, ClientAuth: tls.RequireAnyClientCert})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer in.Close()
				out, err := tls.Dial("tcp", address, &tls.Config{
					MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, Certificates: []tls.Certificate{relayKey.Cert}})
				if err != nil {
					return
				}
				defer out.Close()
				go io.Copy(out, in)
				io.Copy(in, out)
			}()
		}
	}()
	code, _, _ := s.NewCode("")
	if _, err := Pair(context.Background(), app.Identity(), "laptop", ln.Addr().String(), code, ""); err == nil {
		t.Fatal("paired through a relay")
	}
	if len(s.Apps()) != 0 {
		t.Fatal("the relay was paired")
	}
}

func TestCodesAreReadAsTyped(t *testing.T) {
	code, _ := NewCode()
	shown := ShowCode(code)
	if len(shown) != 19 || strings.Count(shown, "-") != 3 {
		t.Fatalf("shown = %q", shown)
	}
	for _, typed := range []string{shown, strings.ToLower(code), strings.ReplaceAll(shown, "-", " ")} {
		if got, ok := NormalCode(typed); !ok || got != code {
			t.Fatalf("NormalCode(%q) = %q, %v", typed, got, ok)
		}
	}
	if got, ok := NormalCode("oooo-iiii-llll-0000"); !ok || got != "0000111111110000" {
		t.Fatalf("look-alikes: %q %v", got, ok)
	}
	if _, ok := NormalCode("ABCD-EFGH"); ok {
		t.Fatal("a short code was taken")
	}
}

func TestAnAppPairedToApproveKeepsItsRights(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenServer(dir, "office-server")
	if err != nil {
		t.Fatal(err)
	}
	app := newApp(t)
	address := listen(t, s)
	if _, _, err := s.NewCode("everything"); !errors.Is(err, ErrRights) {
		t.Fatalf("a code with unknown rights: %v", err)
	}
	code, _, err := s.NewCode(RightsApprove)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(context.Background(), app.Identity(), "Front desk", address, code, s.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	if apps := s.Apps(); len(apps) != 1 || apps[0].Rights != RightsApprove || !apps[0].ApprovesOnly() {
		t.Fatalf("apps = %+v", apps)
	}

	if ok, err := s.SetRights("Front desk", RightsFull); !ok || err != nil {
		t.Fatalf("set rights = %v, %v", ok, err)
	}
	if ok, _ := s.SetRights("Nobody", RightsFull); ok {
		t.Fatal("rights were set on an app that isn't paired")
	}
	again, err := OpenServer(dir, "office-server")
	if err != nil {
		t.Fatal(err)
	}
	if apps := again.Apps(); len(apps) != 1 || apps[0].ApprovesOnly() || apps[0].RightsName() != "full" {
		t.Fatalf("the rights were not kept: %+v", apps)
	}
}

func TestRightsTheServerDoesNotKnowApproveOnly(t *testing.T) {
	if !(App{Rights: "admin"}).ApprovesOnly() || (App{}).ApprovesOnly() {
		t.Fatal("unknown rights must count as approve only, and no rights as full")
	}
	for in, want := range map[string]string{"": RightsFull, "full": RightsFull, " Approve ": RightsApprove} {
		if got, err := ParseRights(in); err != nil || got != want {
			t.Fatalf("ParseRights(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseRights("admin"); err == nil {
		t.Fatal("unknown rights were accepted")
	}
}

func TestTheAppTravelsInTheContext(t *testing.T) {
	if _, ok := AppFrom(context.Background()); ok {
		t.Fatal("an empty context carried an app")
	}
	want := App{Name: "Front desk", Fingerprint: "ab12"}
	if got, ok := AppFrom(WithApp(context.Background(), want)); !ok || got != want {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestReadServerTellsOfTheServerAndMakesNone(t *testing.T) {
	dir := t.TempDir()
	if info, ok := ReadServer(dir); ok {
		t.Fatalf("a server where none ran: %+v", info)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Fatalf("reading made %v, %v", left, err)
	}
	s, err := OpenServer(dir, "office-server")
	if err != nil {
		t.Fatal(err)
	}
	app := newApp(t)
	info, ok := ReadServer(dir)
	if !ok || info.Name != "office-server" || len(info.Apps) != 0 {
		t.Fatalf("server = %+v, %v", info, ok)
	}
	code, _, err := s.NewCode(RightsApprove)
	if err != nil {
		t.Fatal(err)
	}
	address := listen(t, s)
	p, err := Pair(context.Background(), app.Identity(), "Front desk", address, code, s.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	kept, err := app.Add(p, address, time.Now())
	if err != nil || kept.ID != info.ID {
		t.Fatalf("the app names the server %q, %v; its links say %q", kept.ID, err, info.ID)
	}
	if _, err := OpenServer(dir, "lab-server"); err != nil {
		t.Fatal(err)
	}
	if info, _ = ReadServer(dir); info.Name != "lab-server" || info.ID != kept.ID || len(info.Apps) != 1 || !info.Apps[0].ApprovesOnly() {
		t.Fatalf("after a new name and an app: %+v", info)
	}
}
