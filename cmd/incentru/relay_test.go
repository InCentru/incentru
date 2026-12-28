// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/relay"
)

func TestRelayKeyIsMadeOnceAndReplacedOnRequest(t *testing.T) {
	dir := t.TempDir()
	keyOf := func(args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		args = append([]string{"key", "--public-url", "https://relay.example.org", "--state-dir", dir}, args...)
		if code := runRelay(context.Background(), args, &out, &errs, func(string) string { return "" }); code != 0 {
			t.Fatalf("relay key: %d %s", code, errs.String())
		}
		key := regexp.MustCompile(`inr_[A-Za-z0-9_-]+`).FindString(out.String())
		k, err := relay.ParseKey(key)
		if err != nil || k.URL != "https://relay.example.org" {
			t.Fatalf("key %q: %+v %v", key, k, err)
		}
		if !strings.Contains(out.String(), "incentru server relay "+key) {
			t.Fatalf("no command for the servers: %s", out.String())
		}
		return key
	}
	first := keyOf()
	if again := keyOf(); again != first {
		t.Fatal("the key changed without --new")
	}
	if renewed := keyOf("--new"); renewed == first {
		t.Fatal("--new kept the key")
	}
}

func TestRelayLineSaysHowTheServerStands(t *testing.T) {
	since := time.Date(2026, 3, 2, 9, 30, 0, 0, time.Local)
	for _, c := range []struct {
		view client.RelayView
		want string
	}{
		{client.RelayView{}, "off"},
		{client.RelayView{On: true, Status: relay.Status{Host: "relay.example.org", Connected: true}}, "through relay.example.org, connected"},
		{client.RelayView{On: true, Status: relay.Status{Host: "relay.example.org", Since: since, Error: "the relay stopped answering"}},
			"through relay.example.org, not connected since 2026-03-02 09:30:00: the relay stopped answering"},
	} {
		if got := relayLine("en", c.view); got != c.want {
			t.Errorf("relayLine(%+v) = %q, want %q", c.view, got, c.want)
		}
	}
}

func TestServerRelayPassesKeyAndOffToTheService(t *testing.T) {
	dir := t.TempDir()
	type call struct{ method, key string }
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/server/relay" || r.Header.Get("Authorization") != "Bearer launch-key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		var in struct{ Key string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		calls = append(calls, call{r.Method, in.Key})
		_ = json.NewEncoder(w).Encode(client.RelayView{On: r.Method == http.MethodPost, Status: relay.Status{Host: "relay.example.org"}})
	}))
	defer srv.Close()
	port, err := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	if err != nil {
		t.Fatal(err)
	}
	if err := client.WriteClient(dir, port, "launch-key"); err != nil {
		t.Fatal(err)
	}
	old := relayServiceDir
	relayServiceDir = func(string, io.Writer) (string, int, bool) { return dir, 0, true }
	defer func() { relayServiceDir = old }()

	for _, tc := range []struct {
		args []string
		want call
		says string
	}{
		{[]string{"inr_example"}, call{http.MethodPost, "inr_example"}, "through relay.example.org"},
		{[]string{"off"}, call{http.MethodDelete, ""}, "same network"},
	} {
		calls = nil
		var out, errs bytes.Buffer
		if code := serverRelay(context.Background(), tc.args, &out, &errs); code != 0 {
			t.Fatalf("server relay %v: exit %d: %s", tc.args, code, errs.String())
		}
		if len(calls) != 1 || calls[0] != tc.want {
			t.Errorf("server relay %v: service got %v, want %v", tc.args, calls, tc.want)
		}
		if !strings.Contains(out.String(), tc.says) {
			t.Errorf("server relay %v said %q", tc.args, out.String())
		}
	}
	var out, errs bytes.Buffer
	if code := serverRelay(context.Background(), []string{"a", "b"}, &out, &errs); code != 2 {
		t.Errorf("server relay with two arguments: exit %d, want 2", code)
	}
}
