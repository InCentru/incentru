// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/InCentru/incentru/internal/pairing"
)

// logBuffer is a log two goroutines use.
type logBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

var shownCode = regexp.MustCompile(`(?m)^    ([0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4})$`)

func openPairServer(t *testing.T) *pairing.Server {
	t.Helper()
	s, err := pairing.OpenServer(t.TempDir(), "home")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// spend uses the pending code up with a wrong proof.
func spend(t *testing.T, s *pairing.Server) {
	t.Helper()
	r := httptest.NewRequest("POST", "/pair", nil)
	r.TLS = &tls.ConnectionState{Version: tls.VersionTLS13, HandshakeComplete: true, PeerCertificates: []*x509.Certificate{s.Identity().Cert.Leaf}}
	defer func() { _ = recover() }() // the connection has no key material, which comes after the code is spent
	if _, err := s.Pair(r, pairing.PairRequest{Name: "x", Proof: []byte("wrong")}, "home"); err == nil {
		t.Fatal("a wrong proof paired")
	}
}

func startCodes(ctx context.Context, s *pairing.Server, env map[string]string) *logBuffer {
	out := &logBuffer{}
	go logPairCodes(ctx, s, "home", out, out, func(k string) string { return env[k] })
	return out
}

func TestCodesInTheLogUntilTheHourIsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openPairServer(t)
		out := startCodes(t.Context(), s, map[string]string{"INCENTRU_PAIR_CODE": "first-start"})
		synctest.Wait()
		codes := func() int { return len(shownCode.FindAllString(out.String(), -1)) }
		if codes() != 1 || !strings.Contains(out.String(), "Type this machine's address") {
			t.Fatalf("at the start:\n%s", out)
		}
		// A code someone spends is replaced, but not at once.
		spend(t, s)
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if codes() != 1 {
			t.Fatal("a new code came right after the last one")
		}
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if codes() != 2 || !s.Pending() {
			t.Fatalf("%d codes after one was spent", codes())
		}
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if n := codes(); n < 6 || n > 8 || s.Pending() || !strings.Contains(out.String(), "Restart incentru") {
			t.Fatalf("%d codes after three hours, pending %v", n, s.Pending())
		}
	})
}

func TestWhenACodeIsLogged(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		want string // "" for nothing at all
	}{
		{"unset", nil, ""},
		{"off", map[string]string{"INCENTRU_PAIR_CODE": "off"}, ""},
		{"a wrong value", map[string]string{"INCENTRU_PAIR_CODE": "always"}, "no pairing code is shown"},
		{"with an address", map[string]string{"INCENTRU_PAIR_CODE": "every-start", "INCENTRU_PAIR_ADDRESS": "nas.example"}, "address=nas.example%3A7438"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				out := startCodes(t.Context(), openPairServer(t), c.env)
				synctest.Wait()
				if got := out.String(); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
					t.Fatalf("log:\n%s", got)
				}
			})
		})
	}
}

func TestCodesInTheLogStopOnceAnAppPairs(t *testing.T) {
	out := &logBuffer{}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	env := map[string]string{"INCENTRU_CONTAINER": "1", "INCENTRU_PAIR_CODE": "first-start",
		"INCENTRU_PAIR_DISCOVERY": "off", "INCENTRU_STATE_DIR": dir}
	addr := freeAddress(t)
	env["INCENTRU_PAIR_LISTEN"], env["INCENTRU_PAIR_ADDRESS"] = addr, addr
	serve := func(ctx context.Context) chan int {
		done := make(chan int, 1)
		go func() {
			done <- serveClient(ctx, clientRun{dir: dir, explicitDir: true, background: true, noBrowser: true, headless: true},
				out, out, func(k string) string { return env[k] })
		}()
		return done
	}
	first, stop := context.WithCancel(ctx)
	done := serve(first)
	waitLog(t, ctx, out, "Pairing code for incentru:")
	code := shownCode.FindStringSubmatch(out.String())[1]
	app, err := pairing.OpenServers(t.TempDir(), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pairing.Pair(ctx, app.Identity(), "laptop", addr, code, ""); err != nil {
		t.Fatal(err)
	}
	waitLog(t, ctx, out, "Paired with laptop.")
	if _, err := pairing.Pair(ctx, app.Identity(), "laptop", addr, code, ""); !errors.Is(err, pairing.ErrCode) {
		t.Fatalf("the code worked twice: %v", err)
	}
	stop()
	<-done
	// Started again, a paired server shows no code.
	again, stop := context.WithCancel(ctx)
	done = serve(again)
	for {
		if _, err := pairedApps(ctx, dir); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	stop()
	<-done
	if n := strings.Count(out.String(), "Pairing code for"); n != 1 {
		t.Fatalf("%d codes:\n%s", n, out)
	}
}

// freeAddress is a loopback address nothing listens on.
func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func waitLog(t *testing.T, ctx context.Context, out *logBuffer, want string) {
	t.Helper()
	for !strings.Contains(out.String(), want) {
		select {
		case <-ctx.Done():
			t.Fatalf("no %q in:\n%s", want, out)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
