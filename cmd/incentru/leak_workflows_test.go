// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// leakOrg is an organisation for the leak check: a control plane with one workflow, whose run
// output is sealed under the org key and holds a marked address, and a running node on the
// control socket that holds that key.
type leakOrg struct {
	t      *testing.T
	token  string
	mail   string // the marked address in the run's output
	priv   *ecdh.PrivateKey
	key    *rundata.Key
	mu     sync.Mutex
	bodies []string // every POST /runs body
	inputs []string // their sealed inputs, opened
	opened int      // values the node opened
}

// leakWorkflowInput is the value the model gives run_workflow in clear.
const leakWorkflowInput = "new.person@example.org"

func startLeakOrg(t *testing.T, env map[string]string, marker string) *leakOrg {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := rundata.NewKey("leak-check-org-key")
	if err != nil {
		t.Fatal(err)
	}
	o := &leakOrg{t: t, token: "inc_pat_" + randomMarker(true), mail: "mk" + marker + "@marked.example", priv: priv, key: key}
	cp := httptest.NewServer(o)
	t.Cleanup(cp.Close)

	directory := env["INCENTRU_STATE_DIR"]
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveWorkflows(directory, store, cp.URL, o.token); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	path := filepath.Join(directory, control.SocketFile)
	go control.Serve(ctx, path, leakNode{o}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 100 {
		if _, err := os.Stat(path); err == nil {
			return o
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the control socket did not start")
	return nil
}

func (o *leakOrg) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+o.token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	wf := `{"id":1,"name":"Onboard","description":"Adds a person","definition":{"inputs":[{"name":"email","type":"string","required":true}]}}`
	switch r.Method + " " + r.URL.Path {
	case "GET /auth/me":
		_, _ = io.WriteString(w, `{"username":"ann","org_id":1,"permissions":["workflow:read","run:start"]}`)
	case "GET /workflows":
		_, _ = io.WriteString(w, "["+wf+"]")
	case "GET /workflows/1":
		_, _ = io.WriteString(w, wf)
	case "GET /runs/inputs/key":
		spki, _ := x509.MarshalPKIXPublicKey(o.priv.PublicKey())
		_, _ = io.WriteString(w, `{"sealed":true,"agent_id":"agt_1","public_key_spki_b64":"`+base64.StdEncoding.EncodeToString(spki)+`"}`)
	case "POST /runs":
		raw, _ := io.ReadAll(r.Body)
		o.bodies = append(o.bodies, string(raw))
		var b struct {
			SealedInputs string `json:"sealed_inputs"`
		}
		_ = json.Unmarshal(raw, &b)
		if in, err := secrets.Unseal(o.priv, b.SealedInputs, secrets.RunInputsSealInfo); err == nil {
			o.inputs = append(o.inputs, in)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"id":"r%d","workflow_id":1,"status":"pending"}`, len(o.bodies))
	case "GET /runs/r1/sealed", "GET /runs/r2/sealed", "GET /runs/r3/sealed":
		d, err := rundata.Seal(o.key, []byte(`{"mail":"`+o.mail+`"}`))
		if err != nil {
			o.t.Error(err)
		}
		_, _ = io.WriteString(w, `{"blobs":{"b1":{"key_id":"`+d.GetKeyId()+`","salt_b64":"`+
			base64.StdEncoding.EncodeToString(d.GetSalt())+`","ciphertext_b64":"`+
			base64.StdEncoding.EncodeToString(d.GetCiphertext())+`"}}}`)
	case "GET /runs/r1", "GET /runs/r2", "GET /runs/r3":
		id := strings.TrimPrefix(r.URL.Path, "/runs/")
		_, _ = io.WriteString(w, `{"id":"`+id+`","workflow_id":1,"status":"success","output":{"person":{"$sealed":"b1"}},"steps":[]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// check fails when the control plane was sent a value in clear, or no run's sealed inputs are the
// value the model gave.
func (o *leakOrg) check() {
	o.t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.bodies) == 0 {
		o.t.Error("no workflow run was started")
	}
	for _, b := range o.bodies {
		if strings.Contains(b, "@") {
			o.t.Errorf("the control plane was sent a value in clear: %s", b)
		}
	}
	if !slices.Contains(o.inputs, `{"email":"`+leakWorkflowInput+`"}`) {
		o.t.Errorf("no run's sealed inputs hold the value the model gave: %d runs", len(o.inputs))
	}
	if o.opened == 0 {
		o.t.Error("the node never opened a run's output")
	}
}

// leakNode is the running node on the control socket: it opens run data with the org's key.
type leakNode struct{ o *leakOrg }

func (n leakNode) RestoreOrgKey([]byte) (string, error) { return "", fmt.Errorf("not here") }
func (n leakNode) Trust(string) (string, error)         { return "", fmt.Errorf("not here") }
func (n leakNode) Admit([]byte) error                   { return fmt.Errorf("not here") }

func (n leakNode) SealRunData(map[string][]byte) (map[string]*agentv2.SealedData, error) {
	return nil, fmt.Errorf("not here")
}

func (n leakNode) OpenRunData(blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
	out := map[string][]byte{}
	for id, d := range blobs {
		if v, err := rundata.Open(n.o.key, d); err == nil {
			out[id] = v
		}
	}
	n.o.mu.Lock()
	n.o.opened += len(out)
	n.o.mu.Unlock()
	return out, nil
}
