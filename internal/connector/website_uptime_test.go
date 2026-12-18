// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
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
