// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package orgapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAIChangeCalls(t *testing.T) {
	bodies := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			bodies[r.URL.Path] = b
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/ai-changes":
			if b := bodies[r.URL.Path]; b["call_hash"] == "free" {
				io.WriteString(w, `{"required":false}`)
				return
			} else if b["call_hash"] == "busy" {
				w.WriteHeader(429)
				io.WriteString(w, `{"detail":"too many changes wait for an approver"}`)
				return
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"required":true,"id":"c1","status":"pending","expires_at":"2026-12-04T00:00:00Z","link":"https://console.example/approvals/c1"}`)
		case "GET /api/ai-changes/c1":
			io.WriteString(w, `{"id":"c1","status":"rejected","comment":"not today","decided_by_name":"Ann Example"}`)
		case "POST /api/ai-changes/c1/claim":
			io.WriteString(w, `{"status":"used"}`)
		case "POST /api/ai-changes/c2/claim":
			w.WriteHeader(409)
			io.WriteString(w, `{"status":"rejected"}`)
		case "POST /api/ai-changes/c1/outcome":
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL+"/api/", "inc_pat_x", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	req := AIChangeRequest{AgentID: "node-1", AITool: "Example Tool", Tool: "people_create_person",
		Connection: AIChangeConnection{LocalID: "l1", Name: "people", ConnectorKey: "people"},
		Action:     AIChangeAction{Key: "create_person", Label: "Create person"},
		CallHash:   "h1", Change: map[string]any{"name": map[string]any{"$sealed": "m1"}},
		Sealed:       map[string]SealedBlob{"m1": {KeyID: "k1", Salt: []byte("salt"), Ciphertext: []byte("ct")}},
		ValuesSealed: true}
	a, err := c.RequestAIChange(ctx, req)
	if err != nil || !a.Required || a.ID != "c1" || a.Link == "" {
		t.Fatalf("held: %+v %v", a, err)
	}
	b := bodies["/api/ai-changes"]
	blob := b["sealed"].(map[string]any)["m1"].(map[string]any)
	if b["agent_id"] != "node-1" || b["values_sealed"] != true || blob["salt"] != "c2FsdA==" || blob["ciphertext"] != "Y3Q=" ||
		b["connection"].(map[string]any)["local_id"] != "l1" || b["action"].(map[string]any)["key"] != "create_person" {
		t.Fatalf("body %v", b)
	}
	req.CallHash = "free"
	if a, err := c.RequestAIChange(ctx, req); err != nil || a.Required {
		t.Fatalf("free: %+v %v", a, err)
	}
	req.CallHash = "busy"
	if _, err := c.RequestAIChange(ctx, req); Status(err) != 429 {
		t.Fatalf("busy: %v", err)
	}
	if s, err := c.AIChange(ctx, "c1"); err != nil || s.Status != "rejected" || s.Comment != "not today" {
		t.Fatalf("state: %+v %v", s, err)
	}
	if st, err := c.ClaimAIChange(ctx, "c1", "h1"); err != nil || st != "used" ||
		bodies["/api/ai-changes/c1/claim"]["call_hash"] != "h1" {
		t.Fatalf("claim: %q %v", st, err)
	}
	if st, err := c.ClaimAIChange(ctx, "c2", "h1"); !errors.Is(err, ErrNotClaimed) || st != "rejected" {
		t.Fatalf("claim refused: %q %v", st, err)
	}
	if err := c.AIChangeOutcome(ctx, "c1", false, "not_run"); err != nil {
		t.Fatal(err)
	}
	if o := bodies["/api/ai-changes/c1/outcome"]; o["ok"] != false || o["error_code"] != "not_run" {
		t.Fatalf("outcome %v", o)
	}
	if err := c.AIChangeOutcome(ctx, "c1", true, ""); err != nil {
		t.Fatal(err)
	}
	if o := bodies["/api/ai-changes/c1/outcome"]; o["ok"] != true || o["error_code"] != nil {
		t.Fatalf("outcome %v", o)
	}
	if _, err := c.AIChange(ctx, "gone"); Status(err) != 404 {
		t.Fatalf("unknown: %v", err)
	}
}
