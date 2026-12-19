// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"regexp"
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
		if got := relayLine(c.view); got != c.want {
			t.Errorf("relayLine(%+v) = %q, want %q", c.view, got, c.want)
		}
	}
}
