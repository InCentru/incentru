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

	"github.com/InCentru/incentru/internal/admission/admissiontest"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/orgapi"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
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
	// admissions are the admission JSON of each input key served in turn, the last one
	// repeated; none sends no admission.
	admissions []string
	// spki, when set, is the intake node's key instead of priv's; inputs are then not unsealed.
	spki     []byte
	keyReads int
	posts    int
	goneOnce bool // the first POST /runs answers node_gone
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
		if f.spki != nil {
			spki = f.spki
		}
		adm := ""
		if n := len(f.admissions); n > 0 {
			adm = `,"admission":` + f.admissions[min(f.keyReads, n-1)]
		}
		f.keyReads++
		io.WriteString(w, `{"sealed":true,"agent_id":"agt_1","public_key_spki_b64":"`+base64.StdEncoding.EncodeToString(spki)+`"`+adm+`}`)
	case "POST /runs":
		raw, _ := io.ReadAll(r.Body)
		f.body = string(raw)
		f.posts++
		if f.goneOnce && f.posts == 1 {
			w.WriteHeader(409)
			io.WriteString(w, `{"detail":{"code":"node_gone","message":"the node went away"}}`)
			return
		}
		var b struct {
			SealedInputs string `json:"sealed_inputs"`
		}
		_ = json.Unmarshal(raw, &b)
		if f.spki == nil {
			in, err := secrets.Unseal(f.priv, b.SealedInputs, secrets.RunInputsSealInfo)
			if err != nil {
				f.t.Errorf("unseal: %v", err)
			}
			f.inputs = in
		} else if b.SealedInputs == "" {
			f.t.Errorf("POST /runs carries no sealed inputs: %s", raw)
		}
		f.created = true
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
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_workflow","arguments":{"workflow_id":1,"inputs":{"email":"[email 1]"}}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"run_workflow","arguments":{"workflow_id":1,"inputs":{"email":"[email 99]"}}}}`)
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "[email 99]") {
		t.Fatalf("unknown placeholder: %s", text)
	}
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

// runWith calls run_workflow once against f with trust as the node's trust state.
func runWith(t *testing.T, f *fakeCP, srv *httptest.Server, trust func() (roster.File, error)) (string, bool) {
	t.Helper()
	cfg := orgConfig(t, &people{}, locks.Locks{}, f, srv)
	cfg.Trust = trust
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"run_workflow","arguments":{"workflow_id":1,"inputs":{"email":"bob@example.com"},"wait_seconds":5}}}`)
	return resultText(t, got[2])
}

func pinned(v admissiontest.Vector) func() (roster.File, error) {
	return func() (roster.File, error) { return roster.File{Pin: v.Pin, Head: v.Head}, nil }
}

func TestPinnedNodeSealsToAnAdmittedIntakeNode(t *testing.T) {
	valid, invalid := admissiontest.Load(t)
	cases := valid
	for _, v := range invalid {
		// The intake node was admitted when it enrolled; its setup key may expire later.
		if v.Name == "expired" {
			cases = append(cases, v)
		}
	}
	for _, v := range cases {
		t.Run(v.Name, func(t *testing.T) {
			f, srv := newFakeCP(t)
			f.spki, f.admissions = v.EncryptionKey, []string{string(v.AdmissionJSON)}
			text, isErr := runWith(t, f, srv, pinned(v))
			if isErr || !f.created {
				t.Fatalf("refused: %s", text)
			}
			if strings.Contains(f.body, "bob@example.com") || strings.Contains(text, "inputs_note") {
				t.Fatalf("POST %s, result %s", f.body, text)
			}
		})
	}
}

func TestPinnedNodeRefusesAnIntakeNodeNotAdmitted(t *testing.T) {
	valid, invalid := admissiontest.Load(t)
	good := valid[0]
	other, _ := ecdh.P256().GenerateKey(rand.Reader)
	otherSPKI, _ := x509.MarshalPKIXPublicKey(other.PublicKey())
	type c struct {
		spki      []byte
		admission string
		trust     func() (roster.File, error)
		want      string
	}
	cases := map[string]c{
		"no admission":       {good.EncryptionKey, "null", pinned(good), "no administrator admitted the organisation's intake node"},
		"admission left out": {good.EncryptionKey, "", pinned(good), "no administrator admitted the organisation's intake node"},
		"another node's key": {otherSPKI, string(good.AdmissionJSON), pinned(good), "enrolment proof"},
		"no verified head":   {good.EncryptionKey, string(good.AdmissionJSON), func() (roster.File, error) { return roster.File{Pin: good.Pin}, nil }, "not verified the administrators' keys yet"},
		"unreadable trust":   {good.EncryptionKey, string(good.AdmissionJSON), func() (roster.File, error) { return roster.File{}, errors.New("damaged") }, "cannot be read"},
	}
	for _, v := range invalid {
		if v.Name == "wrong signer" || v.Name == "removed administrator" || v.Name == "local tag" {
			cases[v.Name] = c{v.EncryptionKey, string(v.AdmissionJSON), pinned(v), "not admitted by an administrator this node trusts"}
		}
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, srv := newFakeCP(t)
			f.spki = tc.spki
			if tc.admission != "" {
				f.admissions = []string{tc.admission}
			}
			text, isErr := runWith(t, f, srv, tc.trust)
			if !isErr || !strings.Contains(text, "did not start this workflow") || !strings.Contains(text, tc.want) {
				t.Fatalf("result %s", text)
			}
			if f.posts != 0 || strings.Contains(text, "bob@example.com") {
				t.Fatalf("%d POST /runs, result %s", f.posts, text)
			}
		})
	}
}

func TestNodeGoneRetryChecksTheNewIntakeNode(t *testing.T) {
	valid, _ := admissiontest.Load(t)
	v := valid[0]
	f, srv := newFakeCP(t)
	f.spki, f.goneOnce = v.EncryptionKey, true
	f.admissions = []string{string(v.AdmissionJSON), "null"}
	text, isErr := runWith(t, f, srv, pinned(v))
	if !isErr || !strings.Contains(text, "no administrator admitted the organisation's intake node") {
		t.Fatalf("result %s", text)
	}
	if f.keyReads != 2 || f.posts != 1 {
		t.Fatalf("%d key reads, %d POST /runs", f.keyReads, f.posts)
	}
}

func TestUnpinnedNodeSealsOnTheControlPlanesWord(t *testing.T) {
	for name, trust := range map[string]func() (roster.File, error){
		"no trust state": nil,
		"not pinned":     func() (roster.File, error) { return roster.File{}, nil },
	} {
		t.Run(name, func(t *testing.T) {
			f, srv := newFakeCP(t)
			text, isErr := runWith(t, f, srv, trust)
			if isErr || f.inputs != `{"email":"bob@example.com"}` {
				t.Fatalf("result %s, inputs %q", text, f.inputs)
			}
			var v struct {
				InputsNote string `json:"inputs_note"`
			}
			if err := json.Unmarshal([]byte(text), &v); err != nil || v.InputsNote != trustNote {
				t.Fatalf("result %s", text)
			}
		})
	}
}
