// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package orgapi is a client for the control plane's public API, acting as a person with their API
// token (the console's Tokens page). The MCP server uses it to list and run the organisation's
// workflows. Errors carry the control plane's message only, never a request body.
package orgapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const maxBody = 16 << 20

// Client calls the control plane as the token's person.
type Client struct {
	base  string
	token string
	hc    *http.Client
}

// CheckURL reports whether base may carry a token: https, or http to a loopback host.
func CheckURL(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return errors.New("InCentru Cloud's address must be a URL like https://example.com/api")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if host == "localhost" {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return errors.New("InCentru Cloud's address must use https (http only to this machine)")
}

// New returns a client for the API at base. hc nil is a client with a 30-second timeout.
func New(base, token string, hc *http.Client) (*Client, error) {
	if err := CheckURL(base); err != nil {
		return nil, err
	}
	if token == "" || strings.ContainsAny(token, "\r\n ") {
		return nil, errors.New("that is not an API token")
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{base: strings.TrimRight(base, "/"), token: token, hc: hc}, nil
}

// APIError is an answer the control plane refused with.
type APIError struct {
	Status  int
	Code    string
	Message string
	// State is the "status" field of the answer, where the control plane names the state that
	// made it refuse (an approval that is no longer approved, for one).
	State string
}

func (e *APIError) Error() string { return e.Message }

// Code returns the APIError's code when err is one, else "".
func Code(err error) string {
	var e *APIError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Status returns the APIError's HTTP status when err is one, else 0.
func Status(err error) int {
	var e *APIError
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	clear(raw)
	if err != nil {
		return errors.New("InCentru Cloud could not be reached")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return errors.New("InCentru Cloud's answer could not be read")
	}
	if resp.StatusCode >= 300 {
		return apiError(resp.StatusCode, data)
	}
	if out == nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return errors.New("InCentru Cloud's answer could not be read")
	}
	return nil
}

func apiError(status int, data []byte) error {
	e := &APIError{Status: status}
	var body struct {
		Detail json.RawMessage `json:"detail"`
		State  string          `json:"status"`
	}
	if json.Unmarshal(data, &body) == nil {
		e.State = body.State
	}
	if len(body.Detail) > 0 {
		var obj struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			State   string `json:"status"`
		}
		var text string
		if json.Unmarshal(body.Detail, &text) == nil {
			e.Message = text
		} else if json.Unmarshal(body.Detail, &obj) == nil {
			e.Code, e.Message = obj.Code, obj.Message
			if e.State == "" {
				e.State = obj.State
			}
		}
	}
	if e.Message == "" {
		switch status {
		case http.StatusUnauthorized:
			e.Message = "InCentru Cloud did not accept the API token"
		case http.StatusForbidden:
			e.Message = "the API token's user may not do this"
		default:
			e.Message = fmt.Sprintf("InCentru Cloud answered %d", status)
		}
	}
	return e
}

// Me is the token's person.
type Me struct {
	Username    string   `json:"username"`
	OrgID       any      `json:"org_id"`
	Permissions []string `json:"permissions"`
}

// May reports whether the person holds every one of perms.
func (m Me) May(perms ...string) bool {
	for _, p := range perms {
		found := false
		for _, q := range m.Permissions {
			if q == p || q == "*" {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Me returns the token's person.
func (c *Client) Me(ctx context.Context) (Me, error) {
	var m Me
	err := c.do(ctx, http.MethodGet, "/auth/me", nil, &m)
	return m, err
}

// Workflow is a workflow the person may see, with its input schema.
type Workflow struct {
	ID          int64
	Name        string
	Description string
	// Inputs is the definition's `inputs` list, as intake.Prepare takes it.
	Inputs []any
}

type rawWorkflow struct {
	ID          json.Number `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Definition  *struct {
		Inputs []any `json:"inputs"`
	} `json:"definition"`
}

func (r rawWorkflow) workflow() (Workflow, bool) {
	id, err := r.ID.Int64()
	if err != nil || r.Definition == nil {
		return Workflow{}, false
	}
	inputs := r.Definition.Inputs
	if inputs == nil {
		inputs = []any{}
	}
	return Workflow{ID: id, Name: r.Name, Description: r.Description, Inputs: inputs}, true
}

// Workflows returns the workflows the person may see.
func (c *Client) Workflows(ctx context.Context) ([]Workflow, error) {
	var raw []rawWorkflow
	if err := c.do(ctx, http.MethodGet, "/workflows", nil, &raw); err != nil {
		return nil, err
	}
	out := []Workflow{}
	for _, r := range raw {
		if w, ok := r.workflow(); ok {
			out = append(out, w)
		}
	}
	return out, nil
}

// Workflow returns one workflow.
func (c *Client) Workflow(ctx context.Context, id int64) (Workflow, error) {
	var r rawWorkflow
	if err := c.do(ctx, http.MethodGet, "/workflows/"+strconv.FormatInt(id, 10), nil, &r); err != nil {
		return Workflow{}, err
	}
	w, ok := r.workflow()
	if !ok {
		return Workflow{}, errors.New("InCentru Cloud's answer could not be read")
	}
	return w, nil
}

// InputKey is where a run's inputs are sealed to: the organisation's intake node.
type InputKey struct {
	// Sealed is false when the organisation takes inputs in clear.
	Sealed  bool
	AgentID string
	SPKI    []byte
	// Admission is an administrator's admission of that node, as the control plane forwards it:
	// the setup key it enrolled with and its enrolment proof over SPKI. Nil when the control
	// plane has none.
	Admission *agentv2.NodeAdmission
}

// nodeAdmission is a NodeAdmission as JSON; byte fields are standard base64.
type nodeAdmission struct {
	SetupKey *struct {
		Statement  []byte `json:"statement"`
		Signatures []struct {
			Signer    string `json:"signer"`
			Signature []byte `json:"signature"`
		} `json:"signatures"`
	} `json:"setup_key"`
	Csr      []byte `json:"csr"`
	Name     string `json:"name"`
	KeyProof []byte `json:"key_proof"`
}

func (a nodeAdmission) proto() *agentv2.NodeAdmission {
	m := &agentv2.NodeAdmission{Csr: a.Csr, Name: a.Name, KeyProof: a.KeyProof}
	if a.SetupKey != nil {
		m.SetupKey = &agentv2.SignedStatement{Statement: a.SetupKey.Statement}
		for _, s := range a.SetupKey.Signatures {
			m.SetupKey.Signatures = append(m.SetupKey.Signatures, &agentv2.StatementSignature{Signer: s.Signer, Signature: s.Signature})
		}
	}
	return m
}

// InputKey returns the key the next run's inputs are sealed to.
func (c *Client) InputKey(ctx context.Context) (InputKey, error) {
	var r struct {
		Sealed    bool            `json:"sealed"`
		AgentID   string          `json:"agent_id"`
		SPKI      string          `json:"public_key_spki_b64"`
		Admission json.RawMessage `json:"admission"`
	}
	if err := c.do(ctx, http.MethodGet, "/runs/inputs/key", nil, &r); err != nil {
		return InputKey{}, err
	}
	k := InputKey{Sealed: r.Sealed, AgentID: r.AgentID}
	if r.Sealed {
		unusable := errors.New("InCentru Cloud gave an input key this node cannot use")
		spki, err := base64.StdEncoding.DecodeString(r.SPKI)
		if err != nil || len(spki) == 0 || r.AgentID == "" {
			return InputKey{}, unusable
		}
		k.SPKI = spki
		if len(r.Admission) > 0 && string(r.Admission) != "null" {
			var a nodeAdmission
			if err := json.Unmarshal(r.Admission, &a); err != nil {
				return InputKey{}, unusable
			}
			k.Admission = a.proto()
		}
	}
	return k, nil
}

// StartRun is a run to start. Inputs are sent only when SealedInputs is empty.
type StartRun struct {
	WorkflowID   int64
	Inputs       map[string]any
	SealedInputs string
	AgentID      string
	DryRun       bool
}

// Step is one step of a run.
type Step struct {
	NodeID        string `json:"node_id"`
	Status        string `json:"status"`
	Error         any    `json:"error"`
	ErrorSealedID string `json:"error_sealed_id"`
}

// Run is a run as the control plane shows it.
type Run struct {
	ID         string `json:"-"`
	WorkflowID int64  `json:"-"`
	Status     string `json:"status"`
	DryRun     bool   `json:"dry_run"`
	SealData   bool   `json:"seal_data"`
	Output     any    `json:"output"`
	Error      any    `json:"error"`
	Steps      []Step `json:"steps"`
}

// Done reports whether the run stopped: it ended, or waits for someone.
func (r Run) Done() bool {
	switch r.Status {
	case "success", "failed", "cancelled", "waiting":
		return true
	}
	return false
}

func (c *Client) run(ctx context.Context, method, path string, body any) (Run, error) {
	var r struct {
		Run
		ID         any         `json:"id"`
		WorkflowID json.Number `json:"workflow_id"`
	}
	if err := c.do(ctx, method, path, body, &r); err != nil {
		return Run{}, err
	}
	run := r.Run
	run.ID = fmt.Sprint(r.ID)
	run.WorkflowID, _ = r.WorkflowID.Int64()
	if r.ID == nil || run.ID == "" {
		return Run{}, errors.New("InCentru Cloud's answer could not be read")
	}
	return run, nil
}

// StartRun starts a run and returns it as created.
func (c *Client) StartRun(ctx context.Context, s StartRun) (Run, error) {
	body := map[string]any{"workflow_id": s.WorkflowID, "dry_run": s.DryRun}
	if s.SealedInputs != "" {
		body["sealed_inputs"] = s.SealedInputs
		body["agent_id"] = s.AgentID
	} else {
		inputs := s.Inputs
		if inputs == nil {
			inputs = map[string]any{}
		}
		body["inputs"] = inputs
	}
	return c.run(ctx, http.MethodPost, "/runs", body)
}

// Run returns one run.
func (c *Client) Run(ctx context.Context, id string) (Run, error) {
	return c.run(ctx, http.MethodGet, "/runs/"+url.PathEscape(id), nil)
}

// Sealed returns a run's sealed values by marker id. Each read is audited on the control plane.
func (c *Client) Sealed(ctx context.Context, id string) (map[string]*agentv2.SealedData, error) {
	var r struct {
		Blobs map[string]struct {
			KeyID      string `json:"key_id"`
			Salt       string `json:"salt_b64"`
			Ciphertext string `json:"ciphertext_b64"`
		} `json:"blobs"`
	}
	if err := c.do(ctx, http.MethodGet, "/runs/"+url.PathEscape(id)+"/sealed", nil, &r); err != nil {
		return nil, err
	}
	out := make(map[string]*agentv2.SealedData, len(r.Blobs))
	for k, b := range r.Blobs {
		salt, err1 := base64.StdEncoding.DecodeString(b.Salt)
		ct, err2 := base64.StdEncoding.DecodeString(b.Ciphertext)
		if err1 != nil || err2 != nil {
			continue
		}
		out[k] = &agentv2.SealedData{KeyId: b.KeyID, Salt: salt, Ciphertext: ct}
	}
	return out, nil
}
