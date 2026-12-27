// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package relay

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/InCentru/incentru/internal/pairing"
)

type fixture struct {
	relay    *Relay
	url      string
	key      Key
	server   *pairing.Server
	app      *pairing.Servers
	direct   string // the server's address on the local network
	listener *Listener
}

// newFixture starts a relay with a static key, and a server with one paired app.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	rl := &Relay{AcceptTimeout: 2 * time.Second}
	hs := httptest.NewServer(rl)
	t.Cleanup(hs.Close)
	st, err := LoadStatic(t.TempDir(), ".", hs.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	rl.Authority = st
	f := &fixture{relay: rl, url: hs.URL, key: st.Key()}
	if f.server, err = pairing.OpenServer(t.TempDir(), "office-server"); err != nil {
		t.Fatal(err)
	}
	if f.app, err = pairing.OpenServers(t.TempDir(), "laptop"); err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", f.server.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	f.direct = ln.Addr().String()
	serveApps(t, f.server, ln)
	code, _, err := f.server.NewCode("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pairing.Pair(context.Background(), f.app.Identity(), "Laptop", f.direct, code, f.server.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	return f
}

// serveApps serves the server's handler for apps on ln: it echoes what it is sent.
func serveApps(t *testing.T, s *pairing.Server, ln net.Listener) {
	t.Helper()
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, r.Body)
	})
	srv := &http.Server{Handler: s.Handler(func() string { return "Office server" }, echo)}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
}

// listen connects the server to the relay with key and serves apps over it.
func (f *fixture) listen(t *testing.T, key Key) *Listener {
	t.Helper()
	l := Listen(context.Background(), Options{Key: key, Identity: f.server.Identity(), Name: "Office server", Apps: f.server.AppFingerprints})
	t.Cleanup(func() { l.Close() })
	f.server.OnChange(l.AppsChanged)
	serveApps(t, f.server, tls.NewListener(l, f.server.TLSConfig()))
	f.listener = l
	return l
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// client is an app's HTTP client to the server, through the relay only.
func (f *fixture) client(app pairing.Identity) *http.Client {
	fp := f.server.Fingerprint()
	dial := func(ctx context.Context) (net.Conn, error) { return Dial(ctx, f.url, app, fp, nil) }
	return &http.Client{Transport: pairing.Transport(app, fp, dial), Timeout: 10 * time.Second}
}

func TestAppReachesServerThroughRelay(t *testing.T) {
	f := newFixture(t)
	l := f.listen(t, f.key)
	waitFor(t, "the server to connect", func() bool { return l.Status().Connected })
	c := f.client(f.app.Identity())
	body := bytes.Repeat([]byte("incentru "), 1<<17) // over 1 MiB
	resp, err := c.Post("https://server/api/echo", "application/octet-stream", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(got, body) {
		t.Fatalf("status %d, %d bytes back of %d", resp.StatusCode, len(got), len(body))
	}
	if h := resp.Header.Get(pairing.RelayHeader); h != pairing.RelayNone {
		t.Fatalf("relay header = %q", h)
	}
}

func TestWrongTokenIsRefused(t *testing.T) {
	f := newFixture(t)
	bad := f.key
	bad.Token = "not-the-token"
	err := Check(context.Background(), Options{Key: bad, Identity: f.server.Identity(), Name: "Office server"})
	var no *Refused
	if !errors.As(err, &no) || !strings.Contains(no.Message, "not valid") {
		t.Fatalf("Check = %v", err)
	}
	l := f.listen(t, bad)
	waitFor(t, "the refusal", func() bool { s := l.Status(); return s.Refused && s.Error != "" })
	if err := Check(context.Background(), Options{Key: f.key, Identity: f.server.Identity()}); err != nil {
		t.Fatalf("Check with the right key = %v", err)
	}
}

func TestOnlyPairedAppsGetThrough(t *testing.T) {
	f := newFixture(t)
	l := f.listen(t, f.key)
	waitFor(t, "the server to connect", func() bool { return l.Status().Connected })
	stranger, err := pairing.OpenServers(t.TempDir(), "stranger")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Dial(context.Background(), f.url, stranger.Identity(), f.server.Fingerprint(), nil)
	if !errors.Is(err, pairing.ErrUnreachable) || !strings.Contains(err.Error(), "does not let") {
		t.Fatalf("stranger's Dial = %v", err)
	}
	conn, err := Dial(context.Background(), f.url, f.app.Identity(), f.server.Fingerprint(), nil)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if ok, err := f.server.Unpair("Laptop"); !ok || err != nil {
		t.Fatalf("Unpair = %v, %v", ok, err)
	}
	waitFor(t, "the relay to drop the app", func() bool {
		c, err := Dial(context.Background(), f.url, f.app.Identity(), f.server.Fingerprint(), nil)
		if c != nil {
			c.Close()
		}
		return err != nil
	})
}

func TestOfflineServerIsUnreachable(t *testing.T) {
	f := newFixture(t)
	start := time.Now()
	_, err := Dial(context.Background(), f.url, f.app.Identity(), f.server.Fingerprint(), nil)
	if !errors.Is(err, pairing.ErrUnreachable) || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("Dial = %v", err)
	}
	if time.Since(start) > DialTimeout {
		t.Fatal("Dial took longer than its timeout")
	}
}

// serveHandshake runs a server's control handshake by hand, signing with key over the digest
// sign makes of the relay's challenge.
func serveHandshake(t *testing.T, f *fixture, key *ecdsa.PrivateKey, digestOf func(ch []byte) []byte) message {
	t.Helper()
	ctx := context.Background()
	c, _, err := websocket.Dial(ctx, endpoint(f.url, pathServe), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	var h hello
	if err := readJSON(ctx, c, time.Second, &h); err != nil {
		t.Fatal(err)
	}
	sig, err := ecdsa.SignASN1(rand.Reader, key, digestOf(h.Challenge))
	if err != nil {
		t.Fatal(err)
	}
	id := f.server.Identity()
	if err := writeJSON(ctx, c, serveRequest{Cert: id.Cert.Certificate[0], Sig: sig, Token: f.key.Token, Apps: []string{}}); err != nil {
		t.Fatal(err)
	}
	var m message
	if err := readJSON(ctx, c, time.Second, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestServerSignatureIsChecked(t *testing.T) {
	f := newFixture(t)
	own := f.server.Identity().Cert.PrivateKey.(*ecdsa.PrivateKey)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	host := relayHost(f.url)
	right := func(ch []byte) []byte { return digest(serveContext, ch, host, "") }
	if m := serveHandshake(t, f, own, right); !m.OK {
		t.Fatalf("own key: %+v", m)
	}
	if m := serveHandshake(t, f, other, right); m.OK || !m.Refused {
		t.Fatalf("another key: %+v", m)
	}
	stale := func([]byte) []byte { return digest(serveContext, make([]byte, 32), host, "") }
	if m := serveHandshake(t, f, own, stale); m.OK || !m.Refused {
		t.Fatalf("another challenge: %+v", m)
	}
	elsewhere := func(ch []byte) []byte { return digest(serveContext, ch, "relay.example.org", "") }
	if m := serveHandshake(t, f, own, elsewhere); m.OK || !m.Refused {
		t.Fatalf("another relay: %+v", m)
	}
}

func TestAppRejectsAnotherServer(t *testing.T) {
	f := newFixture(t)
	other, err := pairing.OpenServer(t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", other.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	serveApps(t, other, ln)
	// A relay that joins the app to a server other than the one it asked for.
	dial := func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
	}
	app := f.app.Identity()
	c := &http.Client{Transport: pairing.Transport(app, f.server.Fingerprint(), dial), Timeout: 5 * time.Second}
	_, err = c.Get("https://server/api/me")
	if !errors.Is(err, pairing.ErrNotServer) {
		t.Fatalf("Get = %v", err)
	}
}

// flipAuthority allows once, then refuses.
type flipAuthority struct{ calls atomic.Int32 }

func (a *flipAuthority) Allow(context.Context, string, string, string) (Grant, error) {
	if a.calls.Add(1) == 1 {
		return Grant{Recheck: 50 * time.Millisecond}, nil
	}
	return Grant{}, &Refused{Message: "This key was revoked."}
}

func TestRecheckRefusalDisconnects(t *testing.T) {
	f := newFixture(t)
	f.relay.Authority = &flipAuthority{}
	l := f.listen(t, f.key)
	waitFor(t, "the refusal", func() bool { s := l.Status(); return s.Refused && s.Error == "This key was revoked." })
}

func TestHTTPAuthority(t *testing.T) {
	var answer atomic.Value
	var sawSecret atomic.Bool
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		sawSecret.Store(r.Header.Get("Authorization") == "Bearer s3cret" && in["token"] == "tok" && in["server"] == "FP")
		a := answer.Load().(string)
		if a == "500" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		io.WriteString(w, a)
	}))
	defer hs.Close()
	a := &HTTPAuthority{URL: hs.URL, Secret: "s3cret"}
	ctx := context.Background()

	answer.Store(`{"allowed":true,"recheck":5}`)
	g, err := a.Allow(ctx, "tok", "FP", "Office server")
	if err != nil || g.Recheck != time.Minute || !sawSecret.Load() {
		t.Fatalf("allowed: %+v, %v, secret seen %v", g, err, sawSecret.Load())
	}
	answer.Store(`{"allowed":false,"message":"This key was removed."}`)
	var no *Refused
	if _, err := a.Allow(ctx, "tok", "FP", ""); !errors.As(err, &no) || no.Message != "This key was removed." {
		t.Fatalf("refused: %v", err)
	}
	answer.Store("500")
	if _, err := a.Allow(ctx, "tok", "FP", ""); err == nil || errors.As(err, &no) {
		t.Fatalf("500: %v", err)
	}
}

func TestParseKey(t *testing.T) {
	k, err := NewKey("https://relay.example.org/")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseKey("  " + k.String() + "\n")
	if err != nil || got != k || got.URL != "https://relay.example.org" || got.Host() != "relay.example.org" {
		t.Fatalf("ParseKey = %+v, %v", got, err)
	}
	s := k.String()
	if _, err := ParseKey(s[:len(s)-3]); !errors.Is(err, ErrDamagedKey) {
		t.Fatalf("cut short: %v", err)
	}
	if _, err := ParseKey("inc_abc"); !errors.Is(err, ErrSetupKey) {
		t.Fatalf("setup key: %v", err)
	}
	if _, err := ParseKey("hello"); !errors.Is(err, ErrNotKey) {
		t.Fatalf("not a key: %v", err)
	}
	plain := Key{URL: "http://relay.example.org", Token: "t"}.String()
	if _, err := ParseKey(plain); err == nil {
		t.Fatal("http to another machine was accepted")
	}
	local := Key{URL: "http://127.0.0.1:8090", Token: "t"}.String()
	if _, err := ParseKey(local); err != nil {
		t.Fatalf("http to loopback: %v", err)
	}
}
