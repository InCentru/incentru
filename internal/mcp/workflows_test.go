// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/orgapi"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// fakeCP is the control plane's public API for one workflow with an email input.
type fakeCP struct {
	t        *testing.T
	priv     *ecdh.PrivateKey
	key      *rundata.Key
	mu       sync.Mutex
	body     string // the last POST /runs body
	inputs   string // its sealed inputs, unsealed
	reads    int
	created  bool
	requests int // every request, answered or not
}

func newFakeCP(t *testing.T) (*fakeCP, *httptest.Server) {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := rundata.NewKey("test-org-key-material")
	f := &fakeCP{t: t, priv: priv, key: key}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	if r.Header.Get("Authorization") != "Bearer inc_pat_t" {
		w.WriteHeader(401)
		return
	}
	wf := `{"id":1,"name":"Onboard","description":"","definition":{"inputs":[{"name":"email","type":"string","required":true}]}}`
	switch r.Method + " " + r.URL.Path {
	case "GET /workflows":
		io.WriteString(w, "["+wf+"]")
	case "GET /workflows/1":
		io.WriteString(w, wf)
	case "GET /runs/inputs/key":
		spki, _ := x509.MarshalPKIXPublicKey(f.priv.PublicKey())
		io.WriteString(w, `{"sealed":true,"agent_id":"agt_1","public_key_spki_b64":"`+base64.StdEncoding.EncodeToString(spki)+`"}`)
	case "POST /runs":
		raw, _ := io.ReadAll(r.Body)
		f.body = string(raw)
		var b struct {
			SealedInputs string `json:"sealed_inputs"`
		}
		_ = json.Unmarshal(raw, &b)
		in, err := secrets.Unseal(f.priv, b.SealedInputs, secrets.RunInputsSealInfo)
		if err != nil {
			f.t.Errorf("unseal: %v", err)
		}
		f.inputs, f.created = in, true
		w.WriteHeader(201)
		io.WriteString(w, `{"id":"r1","workflow_id":1,"status":"pending"}`)
	case "GET /runs/r1":
		f.reads++
		if f.reads == 1 {
			io.WriteString(w, `{"id":"r1","workflow_id":1,"status":"running","steps":[]}`)
			return
		}
		io.WriteString(w, `{"id":"r1","workflow_id":1,"status":"success","output":{"$sealed":"b1"},"steps":[]}`)
	case "GET /runs/r1/sealed":
		d, _ := rundata.Seal(f.key, []byte(`{"email":"ann@example.com"}`))
		io.WriteString(w, `{"blobs":{"b1":{"key_id":"`+d.GetKeyId()+`","salt_b64":"`+
			base64.StdEncoding.EncodeToString(d.GetSalt())+`","ciphertext_b64":"`+
			base64.StdEncoding.EncodeToString(d.GetCiphertext())+`"}}}`)
	default:
		w.WriteHeader(404)
	}
}

func orgConfig(t *testing.T, p *people, l locks.Locks, f *fakeCP, srv *httptest.Server) Config {
	cfg := config(p, l)
	cfg.Org = func() (*orgapi.Client, error) { return orgapi.New(srv.URL, "inc_pat_t", nil) }
	cfg.Open = func(blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
		out := map[string][]byte{}
		for id, d := range blobs {
			if v, err := rundata.Open(f.key, d); err == nil {
				out[id] = v
			}
		}
		return out, nil
	}
	return cfg
}

func TestRunWorkflowSealsInputsAndMasksTheResult(t *testing.T) {
	f, srv := newFakeCP(t)
	got := session(t, orgConfig(t, &people{}, locks.Locks{}, f, srv), initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_workflow","arguments":{"workflow_id":1,"inputs":{"email":"bob@example.com"},"wait_seconds":5}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"workflows","arguments":{}}}`)
	text, isErr := resultText(t, got[3])
	if isErr {
		t.Fatalf("run: %s", text)
	}
	// The value the user gave is sealed to the organisation's node: the control plane never
	// sees it in clear.
	if f.inputs != `{"email":"bob@example.com"}` {
		t.Fatalf("sealed inputs %q", f.inputs)
	}
	if strings.Contains(f.body, "bob@example.com") || strings.Contains(f.body, `"inputs"`) {
		t.Fatalf("POST body %s", f.body)
	}
	var v struct {
		RunID  string         `json:"run_id"`
		Status string         `json:"status"`
		Output map[string]any `json:"output"`
		Note   string         `json:"note"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil || v.RunID != "r1" || v.Status != "success" || v.Note != "" {
		t.Fatalf("result %s", text)
	}
	if v.Output["email"] != "[email 1]" || strings.Contains(text, "ann@example.com") {
		t.Fatalf("output %s", text)
	}
	if text, _ := resultText(t, got[4]); !strings.Contains(text, `"name":"email"`) {
		t.Fatalf("workflows %s", text)
	}
}

func TestRunWorkflowFillsInNoPlaceholder(t *testing.T) {
	f, srv := newFakeCP(t)
	got := session(t, orgConfig(t, &people{}, locks.Locks{}, f, srv), initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_workflow","arguments":{"workflow_id":1,"inputs":{"email":"[email 1]"}}}}`)
	text, isErr := resultText(t, got[3])
	if !isErr || !strings.Contains(text, "[email 1], from crm") || strings.Contains(text, "ann@example.com") {
		t.Fatalf("result %s", text)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.requests != 0 || f.created {
		t.Fatalf("the control plane was asked %d times", f.requests)
	}
}

func TestRunResultStaysSealedWithoutTheKey(t *testing.T) {
	f, srv := newFakeCP(t)
	f.reads = 1
	cfg := orgConfig(t, &people{}, locks.Locks{}, f, srv)
	cfg.Open = func(map[string]*agentv2.SealedData) (map[string][]byte, error) {
		return nil, errors.New("not running")
	}
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"run_result","arguments":{"run_id":"r1"}}}`)
	text, _ := resultText(t, got[2])
	if !strings.Contains(text, `"status":"success"`) || !strings.Contains(text, `"output":"[sealed]"`) || !strings.Contains(text, "could not open") {
		t.Fatalf("result %s", text)
	}
}

func TestWorkflowToolsNeedAnOrganisation(t *testing.T) {
	f, srv := newFakeCP(t)
	h := hints(t, session(t, config(&people{}, locks.Locks{}), initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)[2])
	if h[toolWorkflows] != nil || h[toolRunWorkflow] != nil {
		t.Fatalf("tools without an organisation %v", h)
	}
	h = hints(t, session(t, orgConfig(t, &people{}, locks.Locks{ReadOnly: true}, f, srv), initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)[2])
	if h[toolWorkflows] == nil || h[toolRunResult] == nil || h[toolRunWorkflow] != nil {
		t.Fatalf("tools under read_only %v", h)
	}
	if f.created {
		t.Fatal("a run was started")
	}
}
