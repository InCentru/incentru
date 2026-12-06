// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/sandbox"
)

// wasmConnectionKeys are the declarative language's keys a wasm module may carry: how the host
// reaches and signs in to the API. The module's code does the rest.
var wasmConnectionKeys = []string{"base_url", "timeout_s", "verify_tls", "ca_cert", "client_cert", "client_key",
	"retry", "auth", "error_message", "headers"}

// describeTimeout is how long a module may take to describe itself.
const describeTimeout = 5 * time.Second

func (c *checker) wasm(fsys fs.FS, m *Module) {
	if m.Host != contract.HostVersion {
		c.errorf("host", "say which host API the module is built for: \"host\": %d", contract.HostVersion)
	}
	var refused []string
	for _, k := range engineKeys(m) {
		if !slices.Contains(wasmConnectionKeys, k) {
			refused = append(refused, k)
		}
	}
	if len(refused) > 0 {
		c.errorf("", "a wasm module carries only the connection-level request keys (%s), not %s",
			strings.Join(wasmConnectionKeys, ", "), strings.Join(refused, ", "))
	}
	for _, k := range m.ActionKeys() {
		if keys := actionEngine(m.Actions[k]); len(keys) > 0 {
			c.errorf("actions."+k, "a wasm module's action is its code, and has no declarative keys (%s)", strings.Join(keys, ", "))
		}
	}
	for i, a := range m.Auth {
		if !slices.Contains(contract.AuthTypes[max(m.Language, contract.MinLanguage)], a.Type) {
			c.errorf(fmt.Sprintf("auth.%d", i), "unknown auth type %q", a.Type)
		}
	}
	for _, expr := range expressions(m) {
		if _, err := program(expr); err != nil {
			c.errorf("", "the expression %q does not compile: %v", expr, err)
		}
	}
	if m.Host != contract.HostVersion {
		return
	}
	loaded, err := contract.Load(fsys, ".")
	if err != nil {
		c.errorf(contract.WasmFile, "%v", err)
		return
	}
	ctx := context.Background()
	prog, err := sandbox.Compile(ctx, loaded.Wasm(), loaded.Host)
	if err != nil {
		c.errorf(contract.WasmFile, "%v", err)
		return
	}
	c.describe(ctx, prog, m)
	if c.failed() {
		return
	}
	conn, err := FromModule(loaded)
	if err != nil {
		c.errorf(contract.WasmFile, "%v", err)
		return
	}
	c.fixtures(ctx, fsys, conn)
}

func (c *checker) failed() bool { return Failed(c.out) }

// noHost answers a module's requests while it describes itself: it may send none.
type noHost struct{}

func (noHost) Request(context.Context, []byte) []byte {
	return []byte(`{"error":{"code":"refused","message":"a module sends no requests while it describes itself"}}`)
}

func (noHost) Log(int, string, int64) {}

// describe runs the module's describe operation and checks that its actions and capabilities are
// the ones connector.json declares.
func (c *checker) describe(ctx context.Context, prog *sandbox.Program, m *Module) {
	ctx, cancel := context.WithTimeout(ctx, describeTimeout)
	defer cancel()
	raw, err := prog.Call(ctx, []byte(`{"host":1,"op":"describe"}`), noHost{})
	if err != nil {
		var se *sandbox.Error
		if errors.As(err, &se) && se.Stderr != "" {
			c.errorf(contract.WasmFile, "describe: %v; the module wrote:\n%s", err, se.Stderr)
			return
		}
		c.errorf(contract.WasmFile, "describe: %v", err)
		return
	}
	var answer struct {
		Output *struct {
			Actions      []string `json:"actions"`
			Capabilities []string `json:"capabilities"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil || answer.Output == nil {
		c.errorf(contract.WasmFile, "describe answers %.200s, not {\"output\": {\"actions\": [...], \"capabilities\": [...]}}", raw)
		return
	}
	for _, k := range answer.Output.Actions {
		if m.Actions[k] == nil {
			c.errorf("actions", "the module's code has the action %q: describe it in connector.json", k)
		}
	}
	for _, k := range m.ActionKeys() {
		if !slices.Contains(answer.Output.Actions, k) {
			c.errorf("actions."+k, "the module's code has no action %q", k)
		}
	}
	c.capabilities(m, answer.Output.Capabilities)
}

// wasmFixture is one test of a wasm module, in tests/<name>.json: a call, the responses the API
// gives, and what the call must answer.
type wasmFixture struct {
	Op         string            `json:"op"`
	Action     string            `json:"action"`
	Input      map[string]any    `json:"input"`
	Connection map[string]any    `json:"connection"`
	Secrets    map[string]string `json:"secrets"`
	Query      string            `json:"query"`
	Responses  []struct {
		Method  string            `json:"method"`
		Path    string            `json:"path"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    any               `json:"body"`
	} `json:"responses"`
	Expect struct {
		Output    map[string]any `json:"output"`
		ErrorCode string         `json:"error_code"`
	} `json:"expect"`
}

// fixtures runs the module's tests/*.json against a local server that gives each fixture's
// responses.
func (c *checker) fixtures(ctx context.Context, fsys fs.FS, conn Connector) {
	names, _ := fs.Glob(fsys, "tests/*.json")
	for _, name := range names {
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			c.errorf(name, "%v", err)
			continue
		}
		var f wasmFixture
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&f); err != nil {
			c.errorf(name, "the fixture does not decode: %v", err)
			continue
		}
		if msg := runFixture(ctx, conn, f); msg != "" {
			c.errorf(name, "%s", msg)
		}
	}
}

func runFixture(ctx context.Context, conn Connector, f wasmFixture) string {
	var mu sync.Mutex
	var unmatched []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, resp := range f.Responses {
			method := resp.Method
			if method == "" {
				method = http.MethodGet
			}
			if !strings.EqualFold(method, r.Method) || resp.Path != r.URL.Path {
				continue
			}
			for k, v := range resp.Headers {
				w.Header().Set(k, v)
			}
			status := resp.Status
			if status == 0 {
				status = http.StatusOK
			}
			body, ok := resp.Body.(string)
			if !ok && resp.Body != nil {
				b, _ := json.Marshal(resp.Body)
				body = string(b)
				if w.Header().Get("Content-Type") == "" {
					w.Header().Set("Content-Type", "application/json")
				}
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}
		mu.Lock()
		unmatched = append(unmatched, r.Method+" "+r.URL.Path)
		mu.Unlock()
		http.Error(w, "no response in the fixture", http.StatusNotImplemented)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "the fixture server does not start: " + err.Error()
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	target := "http://" + ln.Addr().String()

	connection := map[string]any{}
	for k, v := range f.Connection {
		if s, ok := v.(string); ok {
			v = strings.ReplaceAll(s, "{{target}}", target)
		}
		connection[k] = v
	}
	for k, v := range f.Secrets {
		connection[k] = v
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var out map[string]any
	switch op := cmp.Or(f.Op, "invoke"); op {
	case "invoke":
		out, err = conn.Invoke(ctx, Call{Action: f.Action, Input: f.Input, Connection: connection})
	case "test", "discover", "classify", "search", "poll":
		out, err = runOp(ctx, conn, op, connection, f.Query)
	default:
		return fmt.Sprintf("unknown op %q: invoke, test, discover, classify, search or poll", f.Op)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(unmatched) > 0 {
		return "the module sent requests the fixture has no response for: " + strings.Join(unmatched, ", ")
	}
	if f.Expect.ErrorCode != "" {
		var e *Error
		if !errors.As(err, &e) {
			return fmt.Sprintf("expected the error %s, and the call answered %v", f.Expect.ErrorCode, out)
		}
		if want := moduleCodes[f.Expect.ErrorCode]; e.Code != want {
			return fmt.Sprintf("expected the error %s, and got %s (%s)", f.Expect.ErrorCode, e.Code, e.Text())
		}
		return ""
	}
	if err != nil {
		return "the call failed: " + err.Error()
	}
	for k, want := range f.Expect.Output {
		if !reflect.DeepEqual(normal(out[k]), normal(want)) {
			got, _ := json.Marshal(out[k])
			exp, _ := json.Marshal(want)
			return fmt.Sprintf("output.%s is %.300s, expected %.300s", k, got, exp)
		}
	}
	return ""
}

// runOp runs an operation that takes the connection.
func runOp(ctx context.Context, c Connector, op string, conn map[string]any, query string) (map[string]any, error) {
	switch op {
	case "test":
		if t, ok := c.(Tester); ok {
			return t.Test(ctx, conn)
		}
	case "discover":
		if d, ok := c.(Discoverer); ok {
			return d.Discover(ctx, conn)
		}
	case "classify":
		if cl, ok := c.(Classifier); ok {
			classes, err := cl.FieldClasses(ctx, conn)
			if err != nil {
				return nil, err
			}
			out := map[string]any{}
			for k, v := range classes {
				out[k] = map[string]any{"class": v.Class, "kind": v.Kind}
			}
			return out, nil
		}
	case "search":
		if s, ok := c.(Searcher); ok {
			return s.Search(ctx, conn, Query{Text: query, Limit: 10})
		}
	case "poll":
		if p, ok := c.(Poller); ok {
			return p.Poll(ctx, conn, PollQuery{MaxEvents: 10})
		}
	}
	return nil, invalidf("the connector has no %s", op)
}

// normal is v as encoding/json reads it, so that numbers compare equal.
func normal(v any) any {
	raw, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}
