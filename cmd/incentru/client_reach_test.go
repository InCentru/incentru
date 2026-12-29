// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

func TestReachingAPhoneAndAChat(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &in)
		mu.Lock()
		got = append(got, in)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m1","time":1,"event":"message","topic":"t"}`))
	}))
	defer srv.Close()
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "notifications", Connector: "ntfy", New: true,
		Set: map[string]any{"base_url": srv.URL}}); err != nil {
		t.Fatal(err)
	}
	p, err := ops.ReachPhone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^incentru-[a-z0-9]{24}$`).MatchString(p.Topic) || p.Server != srv.URL ||
		!strings.HasPrefix(p.Link, "ntfy://127.0.0.1:") || !strings.Contains(p.Link, "secure=false") {
		t.Fatalf("phone: %+v", p)
	}
	if again, err := ops.ReachPhone(ctx); err != nil || again.Topic != p.Topic || len(again.View.Ways) != 1 {
		t.Fatalf("asked again: %+v %v", again, err)
	}
	if c := p.View.Candidates; len(c) != 1 || !c[0].NeedsChannel || c[0].Label == "" {
		t.Fatalf("candidates: %+v", c)
	}
	if err := ops.TestReach(ctx, p.View.Ways[0]); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(got) != 1 || got[0]["topic"] != p.Topic || got[0]["title"] != "A test from incentru" ||
		!strings.HasPrefix(got[0]["click"].(string), "http://127.0.0.1:") {
		t.Fatalf("sent: %+v", got)
	}
	mu.Unlock()
	srv.Close()
	if err := ops.TestReach(ctx, p.View.Ways[0]); err == nil {
		t.Fatal("a test to a server that is gone works")
	}

	if err := ops.RemoveConnection(ctx, "notifications"); err != nil {
		t.Fatal(err)
	}
	if v, err := ops.Reach(ctx); err != nil || len(v.Ways) != 0 {
		t.Fatalf("after the connection went: %+v %v", v, err)
	}
}

func TestReachSettingsAreChecked(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "alerts", Connector: "ntfy", New: true,
		Set: map[string]any{"base_url": "https://ntfy.example.org"}}); err != nil {
		t.Fatal(err)
	}
	for what, r := range map[string]local.Reach{
		"a time":              {SummaryAt: "soon"},
		"half of quiet hours": {QuietFrom: "22:00"},
		"no quiet hours":      {QuietFrom: "22:00", QuietTo: "22:00"},
		"no topic":            {Ways: []local.ReachWay{{Kind: local.ReachChat, Connection: "alerts"}}},
		"no such system":      {Ways: []local.ReachWay{{Kind: local.ReachChat, Connection: "Elsewhere", Channel: "x"}}},
		"not an email system": {Ways: []local.ReachWay{{Kind: local.ReachEmail, Connection: "alerts", To: []string{"a@example.org"}}}},
	} {
		if err := ops.saveReach(t.Context(), r); err == nil {
			t.Errorf("%s: saved", what)
		}
	}
	v, err := ops.SetReach(ctx, client.ReachSettings{QuietFrom: "22:00", QuietTo: "7:00", SummaryAt: "8:05",
		Ways: []client.ReachWay{{Kind: local.ReachChat, Connection: "alerts", Channel: " ops ", ReachWhen: client.ReachWhen{Urgent: true}}}})
	if err != nil || v.QuietTo != "07:00" || v.SummaryAt != "08:05" || len(v.Ways) != 1 || v.Ways[0].Channel != "ops" ||
		v.Ways[0].ID == "" || v.Ways[0].Name != "alerts" {
		t.Fatalf("saved: %+v %v", v, err)
	}

	mail, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "mail", Connector: "smtp", New: true,
		Set: map[string]any{"host": "mail.example.org", "from": "incentru@example.org"}})
	if err != nil {
		t.Fatal(err)
	}
	way := local.ReachWay{ID: "computer", Kind: local.ReachEmail, Connection: mail.ID}
	if err := ops.saveReach(t.Context(), local.Reach{Ways: []local.ReachWay{way}}); err != nil {
		t.Errorf("an email way that tells nothing, without an address: %v", err)
	}
	if v, err := ops.Reach(ctx); err != nil || len(v.Ways) != 1 || v.Ways[0].ID == "computer" {
		t.Errorf("a way took this computer's name: %+v %v", v.Ways, err)
	}
	way.Rest = true
	if err := ops.saveReach(t.Context(), local.Reach{Ways: []local.ReachWay{way}}); err == nil {
		t.Error("an email way for the rest was saved without an address")
	}
}
