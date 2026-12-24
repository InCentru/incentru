// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestWebsiteUptimeCountsChecksAndOutages(t *testing.T) {
	var down atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			rw.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer ts.Close()
	w := testWebsite(t, ts)
	clock := time.Date(2026, 11, 3, 10, 0, 0, 0, time.Local)
	w.Now = func() time.Time { return clock }
	ctx := context.Background()
	conn := map[string]any{"addresses": ts.URL}
	check := func(action string) {
		t.Helper()
		if _, err := w.Invoke(ctx, Call{Action: action, Connection: conn}); err != nil {
			t.Fatal(err)
		}
	}
	check("status")
	down.Store(true)
	clock = clock.Add(10 * time.Minute)
	check("watch_down")
	clock = clock.Add(5 * time.Minute)
	check("watch_down")
	down.Store(false)
	clock = clock.Add(5 * time.Minute)
	check("status")
	out, err := w.Invoke(ctx, Call{Action: "uptime", Connection: conn, Input: map[string]any{"from": "2026-11-01", "to": "2026-11-30"}})
	if err != nil {
		t.Fatal(err)
	}
	if out["checks"] != 4 || out["down"] != 2 || out["up_percent"] != "50%" {
		t.Fatalf("uptime: %v", out)
	}
	outages, _ := out["outages"].([]any)
	if len(outages) != 1 || outages[0].(map[string]any)["minutes"] != float64(10) {
		t.Fatalf("outages: %v", outages)
	}
	out, _ = w.Invoke(ctx, Call{Action: "uptime", Connection: conn, Input: map[string]any{"from": "2026-10-01", "to": "2026-10-31"}})
	if out["checks"] != 0 || out["up_percent"] != "" {
		t.Errorf("October: %v", out)
	}
}

// downWorld is a website connector whose sites and "internet" the test turns on and off.
func downWorld(t *testing.T) (w Website, site *atomic.Int32, internet *atomic.Bool, conn map[string]any) {
	site, internet = &atomic.Int32{}, &atomic.Bool{}
	site.Store(200)
	internet.Store(true)
	ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(int(site.Load())) }))
	t.Cleanup(ts.Close)
	iana := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {}))
	t.Cleanup(iana.Close)
	w = testWebsite(t, ts)
	w.Bootstrap = iana.URL
	w.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		up := internet.Load()
		if "http://"+address == ts.URL {
			up = up && site.Load() != 0
		}
		if !up {
			return nil, &net.DNSError{Err: "no such host", Name: address, IsNotFound: true}
		}
		return loopbackOnly(ctx, network, address)
	}
	return w, site, internet, map[string]any{"addresses": ts.URL}
}

func TestWebsiteDownIsNotToldWhenTheComputerIsOffline(t *testing.T) {
	w, site, internet, conn := downWorld(t)
	watch := func() (map[string]any, error) {
		return w.Invoke(context.Background(), Call{Action: "watch_down", Connection: conn})
	}
	internet.Store(false)
	var e *Error
	if out, err := watch(); !errors.As(err, &e) || e.Code != agentv2.ErrorCode_ERROR_CODE_UNREACHABLE || !strings.Contains(e.Message, "offline") {
		t.Fatalf("offline: %v %v", out, err)
	}
	internet.Store(true)
	for code, found := range map[int32]bool{200: false, 404: false, 503: true, 0: true} {
		site.Store(code)
		if out, err := watch(); err != nil || out["found"] != found {
			t.Fatalf("%d: %v %v", code, out, err)
		}
	}
	day := w.now().Format(dayFormat)
	out, _ := w.Invoke(context.Background(), Call{Action: "uptime", Connection: conn, Input: map[string]any{"from": day, "to": day}})
	if out["checks"] != 4 || out["down"] != 2 {
		t.Fatalf("the check made offline is counted: %v", out)
	}
}

func TestWebsiteDownWithoutTheInternetProbe(t *testing.T) {
	w, _, _, conn := downWorld(t)
	for name, err := range map[string]error{
		"a site that refuses the connection":          &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)},
		"an owner whose list leaves the registry out": &EgressRefused{Host: "data.iana.org"},
	} {
		w.Dial = func(context.Context, string, string) (net.Conn, error) { return nil, err }
		if out, err := w.Invoke(context.Background(), Call{Action: "watch_down", Connection: conn}); err != nil || out["found"] != true {
			t.Errorf("%s: %v %v", name, out, err)
		}
	}
}

func TestWebsiteThatAnswersTheSecondTimeIsNotDown(t *testing.T) {
	var asked atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) == 1 {
			rw.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer ts.Close()
	w := testWebsite(t, ts)
	out, err := w.Invoke(context.Background(), Call{Action: "watch_down", Connection: map[string]any{"addresses": ts.URL}})
	if err != nil || out["found"] != false {
		t.Fatalf("%v %v", out, err)
	}
}
