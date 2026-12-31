// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
)

// The approval tests check the approve_changes guarantees end to end, the way an AI tool meets
// them: `incentru mcp` runs as a process of its own and is driven over stdio by a plain JSON-RPC
// client, against the sample directory and helpdesk; the person approves through the Client's HTTP
// API, from this process, as a browser would. A test fails when a change reaches a system it
// should not.

// waitFor is how long the tests wait for an answer before they fail instead of hanging.
const waitFor = 30 * time.Second

// mcpProc is one `incentru mcp` process, as an AI tool runs it.
type mcpProc struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     io.WriteCloser
	lines  chan string
	errOut *lockedBuffer
	next   int
	exited bool
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// startMCP runs `incentru mcp` and initializes the session.
func startMCP(t *testing.T, env map[string]string) *mcpProc {
	t.Helper()
	cmd := mcpCommand(t, env)
	p := &mcpProc{t: t, cmd: cmd, lines: make(chan string, 16), errOut: &lockedBuffer{}}
	cmd.Stderr = p.errOut
	var err error
	if p.in, err = cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !p.exited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(nil, 16<<20)
		for sc.Scan() {
			p.lines <- sc.Text()
		}
		close(p.lines)
	}()
	p.request("initialize", map[string]any{"protocolVersion": "2025-06-18",
		"clientInfo": map[string]any{"name": "approval-check", "version": "1"}})
	p.sendRaw(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return p
}

// mcpCommand is `incentru mcp` with a tool for each action, env and nothing else of the test's environment.
func mcpCommand(t *testing.T, env map[string]string) *exec.Cmd {
	t.Helper()
	return ownProcess(t, env, "mcp", "--tools", "all")
}

// ownProcess is `incentru` with args, as a process of its own, with env and nothing else of the
// test's environment.
func ownProcess(t *testing.T, env map[string]string, args ...string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = []string{"INCENTRU_TEST_RUN_MAIN=1", "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	if d := os.Getenv("GOCOVERDIR"); d != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+d)
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd
}

// sendRaw writes lines to the server as they are.
func (p *mcpProc) sendRaw(lines ...string) {
	p.t.Helper()
	if _, err := io.WriteString(p.in, strings.Join(lines, "\n")+"\n"); err != nil {
		p.t.Fatalf("send: %v\n%s", err, p.errOut)
	}
}

// read returns the server's next message.
func (p *mcpProc) read() map[string]any {
	p.t.Helper()
	select {
	case line, ok := <-p.lines:
		if !ok {
			p.t.Fatalf("the server stopped:\n%s", p.errOut)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			p.t.Fatalf("not JSON: %s", line)
		}
		return m
	case <-time.After(waitFor):
		p.t.Fatalf("no answer in %s:\n%s", waitFor, p.errOut)
		return nil
	}
}

// response reads messages up to the response to id.
func (p *mcpProc) response(id int) map[string]any {
	p.t.Helper()
	for {
		m := p.read()
		if n, ok := m["id"].(float64); ok && int(n) == id {
			return m
		}
	}
}

func (p *mcpProc) request(method string, params any) map[string]any {
	p.t.Helper()
	p.next++
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": p.next, "method": method, "params": params})
	p.sendRaw(string(line))
	return p.response(p.next)
}

// callLine is the tools/call request with id, as one line.
func callLine(id int, name string, args any) string {
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	return string(line)
}

// answer is a tool's answer: its text and whether it is an error. A protocol error is its message,
// as an error.
type answer struct {
	text  string
	isErr bool
}

// call calls a tool and returns its answer.
func (p *mcpProc) call(name string, args any) answer {
	p.t.Helper()
	p.next++
	p.sendRaw(callLine(p.next, name, args))
	return toolResult(p.response(p.next))
}

func toolResult(resp map[string]any) answer {
	if e, ok := resp["error"].(map[string]any); ok {
		return answer{fmt.Sprint(e["message"]), true}
	}
	res, _ := resp["result"].(map[string]any)
	text := ""
	if c, _ := res["content"].([]any); len(c) > 0 {
		text, _ = c[0].(map[string]any)["text"].(string)
	}
	return answer{text, res["isError"] == true}
}

// close ends the session as an AI tool does, by closing stdin, and wants a clean exit.
func (p *mcpProc) close() {
	p.t.Helper()
	p.in.Close()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		p.exited = true
		if err != nil {
			p.t.Fatalf("incentru mcp: %v\n%s", err, p.errOut)
		}
	case <-time.After(15 * time.Second):
		p.t.Fatalf("incentru mcp did not stop:\n%s", p.errOut)
	}
}

// approvalRig is a machine with the sample systems, the approve_changes lock on, and a Client
// signed in as the person.
type approvalRig struct {
	t       *testing.T
	env     map[string]string
	dir     string
	demoLog func() string
	skew    atomic.Int64 // how far the Client's clock is from the real one
	base    string       // the Client's address
	port    int
	key     string // the Client's launch key
	srv     *client.Server
	session string // the signed-in browser's session
}

func newApprovalRig(t *testing.T, extra map[string]string) *approvalRig {
	t.Helper()
	env, _, demoLog := leakSession(t)
	env["INCENTRU_APPROVE_CHANGES"] = "true"
	for k, v := range extra {
		env[k] = v
	}
	return approvalRigFor(t, env, demoLog)
}

// approvalRigFor is newApprovalRig on a machine the caller set up, with env and the sample
// systems' log.
func approvalRigFor(t *testing.T, env map[string]string, demoLog func() string) *approvalRig {
	t.Helper()
	r := &approvalRig{t: t, env: env, dir: env["INCENTRU_STATE_DIR"], demoLog: demoLog}
	getenv := func(name string) string { return env[name] }
	ops := &nodeOps{directory: r.dir, explicitDir: true, getenv: getenv, log: quietLog(),
		now: func() time.Time { return time.Now().Add(time.Duration(r.skew.Load())) }}
	s, err := client.Start(client.Config{Ops: ops, Log: quietLog(), StateDir: r.dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { _ = s.Serve(ctx); close(served) }()
	t.Cleanup(func() { cancel(); <-served })
	if err := client.WriteClient(r.dir, s.Port(), s.Key()); err != nil {
		t.Fatal(err)
	}
	r.srv, r.port, r.key = s, s.Port(), s.Key()
	r.base = fmt.Sprintf("http://127.0.0.1:%d", s.Port())
	r.session = r.signIn()
	return r
}

// signIn opens a new link of the Client as a browser does and returns its session.
func (r *approvalRig) signIn() string {
	r.t.Helper()
	_, token, _ := strings.Cut(r.srv.URL(), "#t=")
	status, body := r.send("POST", "/api/session", "", map[string]string{"token": token}, nil)
	var out struct {
		Session string `json:"session"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &out) != nil || out.Session == "" {
		r.t.Fatalf("sign in: %d %s", status, body)
	}
	return out.Session
}

// send makes one request of the Client; headers may replace the ones a browser sends.
func (r *approvalRig) send(method, path, session string, in any, headers map[string]string) (int, []byte) {
	r.t.Helper()
	var body io.Reader
	if in != nil {
		raw, _ := json.Marshal(in)
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, r.base+path, body)
	if err != nil {
		r.t.Fatal(err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.Header.Set("Authorization", "Bearer "+session)
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// changes returns the changes the Client lists.
func (r *approvalRig) changes() []client.ApprovalSummary {
	r.t.Helper()
	status, body := r.send("GET", "/api/approvals", r.session, nil, nil)
	var v client.ApprovalsView
	if status != http.StatusOK || json.Unmarshal(body, &v) != nil {
		r.t.Fatalf("list: %d %s", status, body)
	}
	return v.Changes
}

// pending returns the ids of the changes that wait for a decision.
func (r *approvalRig) pending() []string {
	r.t.Helper()
	var ids []string
	for _, c := range r.changes() {
		if c.State == "pending" {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// state returns the state the Client shows for the change id, "" when it lists none.
func (r *approvalRig) state(id string) string {
	r.t.Helper()
	for _, c := range r.changes() {
		if c.ID == id {
			return c.State
		}
	}
	return ""
}

// decide approves or rejects the change id as the person does, and returns the status.
func (r *approvalRig) decide(id, decision string) int {
	r.t.Helper()
	status, _ := r.send("POST", "/api/approvals/"+id, r.session, map[string]string{"decision": decision}, nil)
	return status
}

// approve approves the change id and wants it done.
func (r *approvalRig) approve(id string) {
	r.t.Helper()
	if status := r.decide(id, "approve"); status != http.StatusOK {
		r.t.Fatalf("approve %s: %d", id, status)
	}
}

var demoWrite = regexp.MustCompile(`directory: (added|changed|deleted|moved|set a new password)|helpdesk: (opened|changed)|office suite: (added|changed|deleted)`)

// writes returns what the sample systems changed.
func (r *approvalRig) writes() []string {
	var out []string
	for _, line := range strings.Split(r.demoLog(), "\n") {
		if demoWrite.MatchString(line) {
			out = append(out, line)
		}
	}
	return out
}

// wantWrites fails unless the sample systems changed exactly n times.
func (r *approvalRig) wantWrites(n int) {
	r.t.Helper()
	if got := r.writes(); len(got) != n {
		r.t.Fatalf("the systems changed %d times, want %d:\n%s", len(got), n, strings.Join(got, "\n"))
	}
}

// activity returns the approval entries of the activity log, as "action:approval:id".
func (r *approvalRig) activity() []string {
	r.t.Helper()
	entries, err := activity.Read(r.dir, time.Time{})
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Approval != "" {
			out = append(out, e.Action+":"+e.Approval+":"+e.ApprovalID)
		}
	}
	return out
}

// mcp starts a session of `incentru mcp` on the rig's machine.
func (r *approvalRig) mcp() *mcpProc {
	r.t.Helper()
	return startMCP(r.t, r.env)
}

var approvalLink = regexp.MustCompile(`#approvals/([a-z2-7]{8})`)

// held wants the answer to be a held change and returns its id.
func held(t *testing.T, a answer) string {
	t.Helper()
	if !a.isErr || !(strings.HasPrefix(a.text, "Not run yet") || strings.HasPrefix(a.text, "Still not run") || strings.HasPrefix(a.text, "Not added yet")) {
		t.Fatalf("not held: %s", a.text)
	}
	m := approvalLink.FindStringSubmatch(a.text)
	if m == nil {
		t.Fatalf("held without a link to the Client: %s", a.text)
	}
	return m[1]
}

// ran wants the answer to be a change that ran.
func ran(t *testing.T, a answer) {
	t.Helper()
	if a.isErr {
		t.Fatalf("did not run: %s", a.text)
	}
}

// notRun wants the answer to be a change that was turned down without being held.
func notRun(t *testing.T, a answer) {
	t.Helper()
	if !a.isErr || !strings.HasPrefix(a.text, "Not run:") {
		t.Fatalf("not turned down: %s", a.text)
	}
}

// The tools and inputs the tests change the sample systems with. Each would succeed if it ran.
const (
	modifyTool  = demoDirectoryName + "__modify"
	requestTool = demoAPIName + "__request"
)

func modifyInput(description string) map[string]any {
	return map[string]any{"input": map[string]any{"dn": "uid=mei.chen,ou=people,dc=example,dc=org",
		"changes": map[string]any{"description": map[string]any{"op": "replace", "values": []string{description}}}}}
}

func ticketInput(note string) map[string]any {
	return map[string]any{"input": map[string]any{"method": "PATCH", "path": "/tickets/1", "json": map[string]any{"note": note}}}
}

// callRaw calls a tool with arguments written out as JSON, as they are.
func (p *mcpProc) callRaw(name, args string) answer {
	p.t.Helper()
	p.next++
	p.sendRaw(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, p.next, name, args))
	return toolResult(p.response(p.next))
}

// workflowOrg connects the rig's machine to an organisation with one workflow, before any
// session starts.
func (r *approvalRig) workflowOrg() *leakOrg {
	r.t.Helper()
	return startLeakOrg(r.t, r.env, "approval")
}

// runs returns the workflow runs the organisation was asked to start, and how many of them were
// dry runs.
func (o *leakOrg) runs() (all, dry int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, b := range o.bodies {
		if strings.Contains(b, `"dry_run":true`) {
			dry++
		}
	}
	return len(o.bodies), dry
}

func workflowInput() map[string]any {
	return map[string]any{"workflow_id": 1, "inputs": map[string]any{"email": leakWorkflowInput}, "wait_seconds": 1}
}

// changeFile returns the file the change id is kept in.
func (r *approvalRig) changeFile(id string) string {
	r.t.Helper()
	found, _ := filepath.Glob(filepath.Join(r.dir, approval.Dir, "*", id+".json"))
	if len(found) != 1 {
		r.t.Fatalf("change %s is kept in %v", id, found)
	}
	return found[0]
}
