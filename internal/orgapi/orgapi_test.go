// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package orgapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientCalls(t *testing.T) {
	var posted map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer inc_pat_x" {
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/auth/me":
			io.WriteString(w, `{"username":"ann","org_id":1,"permissions":["run:start","workflow:read"]}`)
		case "GET /api/workflows":
			io.WriteString(w, `[{"id":1,"name":"Onboard","description":"d","definition":{"inputs":[{"name":"email","type":"string","required":true}]}},{"id":2,"name":"x"}]`)
		case "GET /api/runs/inputs/key":
			io.WriteString(w, `{"sealed":true,"agent_id":"a1","public_key_spki_b64":"`+base64.StdEncoding.EncodeToString([]byte("spki"))+`"}`)
		case "POST /api/runs":
			_ = json.NewDecoder(r.Body).Decode(&posted)
			if posted["agent_id"] == "stale" {
				w.WriteHeader(409)
				io.WriteString(w, `{"detail":{"code":"node_gone","message":"the node went away"}}`)
				return
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"id":"r1","workflow_id":1,"status":"pending"}`)
		case "GET /api/runs/r1":
			io.WriteString(w, `{"id":"r1","workflow_id":1,"status":"success","output":{"$sealed":"b1"},"steps":[{"node_id":"n","status":"failed","error_sealed_id":"b2"}]}`)
		case "GET /api/runs/r1/sealed":
			io.WriteString(w, `{"blobs":{"b1":{"key_id":"k","salt_b64":"AAAA","ciphertext_b64":"AQID"}}}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"detail":"Not found"}`)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	c, err := New(srv.URL+"/api/", "inc_pat_x", nil)
	if err != nil {
		t.Fatal(err)
	}
	me, err := c.Me(ctx)
	if err != nil || me.Username != "ann" || !me.May("run:start", "workflow:read") || me.May("admin") {
		t.Fatalf("me %+v %v", me, err)
	}
	ws, err := c.Workflows(ctx)
	if err != nil || len(ws) != 1 || ws[0].ID != 1 || len(ws[0].Inputs) != 1 {
		t.Fatalf("workflows %+v %v", ws, err)
	}
	k, err := c.InputKey(ctx)
	if err != nil || !k.Sealed || k.AgentID != "a1" || string(k.SPKI) != "spki" {
		t.Fatalf("key %+v %v", k, err)
	}
	run, err := c.StartRun(ctx, StartRun{WorkflowID: 1, SealedInputs: "blob", AgentID: "a1"})
	if err != nil || run.ID != "r1" || run.Status != "pending" {
		t.Fatalf("start %+v %v", run, err)
	}
	if _, clear := posted["inputs"]; clear || posted["sealed_inputs"] != "blob" {
		t.Fatalf("posted %v", posted)
	}
	_, err = c.StartRun(ctx, StartRun{WorkflowID: 1, SealedInputs: "blob", AgentID: "stale"})
	if Code(err) != "node_gone" || Status(err) != 409 || err.Error() != "the node went away" {
		t.Fatalf("stale %v", err)
	}
	run, err = c.Run(ctx, "r1")
	if err != nil || !run.Done() || run.Steps[0].ErrorSealedID != "b2" || run.WorkflowID != 1 {
		t.Fatalf("run %+v %v", run, err)
	}
	blobs, err := c.Sealed(ctx, "r1")
	if err != nil || len(blobs) != 1 || string(blobs["b1"].Ciphertext) != "\x01\x02\x03" {
		t.Fatalf("sealed %v %v", blobs, err)
	}
	if _, err := c.Run(ctx, "nope"); Status(err) != 404 || err.Error() != "Not found" {
		t.Fatalf("missing %v", err)
	}
	bad, _ := New(srv.URL+"/api", "wrong", nil)
	if _, err := bad.Me(ctx); Status(err) != 401 {
		t.Fatalf("bad token %v", err)
	}
}

func TestCheckURL(t *testing.T) {
	for base, ok := range map[string]bool{
		"https://dev.example.com/api": true,
		"http://127.0.0.1:8000/api":   true,
		"http://localhost/api":        true,
		"http://example.com/api":      false,
		"ftp://example.com":           false,
		"example.com":                 false,
	} {
		if err := CheckURL(base); (err == nil) != ok {
			t.Errorf("%s: %v", base, err)
		}
	}
}

func TestInputKeyAdmission(t *testing.T) {
	b := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	key := `"sealed":true,"agent_id":"a1","public_key_spki_b64":"` + b("spki") + `"`
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	defer srv.Close()
	c, err := New(srv.URL+"/api/", "inc_pat_x", nil)
	if err != nil {
		t.Fatal(err)
	}
	body = `{` + key + `,"admission":{"setup_key":{"statement":"` + b("st") + `","signatures":[{"signer":"device-A","signature":"` + b("sig") + `"}]},"csr":"` + b("csr") + `","name":"intake","key_proof":"` + b("proof") + `"}}`
	k, err := c.InputKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := k.Admission
	if m == nil || string(m.GetSetupKey().GetStatement()) != "st" || len(m.GetSetupKey().GetSignatures()) != 1 ||
		m.GetSetupKey().GetSignatures()[0].GetSigner() != "device-A" || string(m.GetSetupKey().GetSignatures()[0].GetSignature()) != "sig" ||
		string(m.GetCsr()) != "csr" || m.GetName() != "intake" || string(m.GetKeyProof()) != "proof" {
		t.Fatalf("admission %v", m)
	}
	for _, none := range []string{`{` + key + `,"admission":null}`, `{` + key + `}`} {
		body = none
		if k, err := c.InputKey(context.Background()); err != nil || k.Admission != nil {
			t.Fatalf("%s: %+v %v", none, k, err)
		}
	}
	body = `{` + key + `,"admission":{"csr":"not base64!"}}`
	if _, err := c.InputKey(context.Background()); err == nil {
		t.Fatal("took an admission that is not base64")
	}
}
