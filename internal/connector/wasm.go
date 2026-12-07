// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/sandbox"
)

// Wasm is a connector run from a wasm module. The module's code runs in the sandbox, in a fresh
// instance for every call; its requests go through the host (wasmHost), which sends them the way
// a declarative request is sent, under the module's connection-level request keys.
type Wasm struct {
	m *Module
	// engine runs the module's connection-level request keys: base URL, TLS, timeout, retry and
	// sign-in.
	engine *Declarative
	mu     sync.Mutex
	prog   *sandbox.Program
}

// wasmPoller is a Wasm whose module declares the poll capability.
type wasmPoller struct{ *Wasm }

func newWasm(m *Module) (Connector, error) {
	if m.Host != contract.HostVersion {
		return nil, fmt.Errorf("the module %q is built for host API %d, and this incentru provides host API %d",
			m.Key, m.Host, contract.HostVersion)
	}
	if len(m.Wasm()) == 0 {
		return nil, fmt.Errorf("the module %q has no %s", m.Key, contract.WasmFile)
	}
	engine, err := compileDeclarative(m)
	if err != nil {
		return nil, fmt.Errorf("the module %q: %w", m.Key, err)
	}
	w := &Wasm{m: m, engine: engine}
	if m.HasCapability("poll") {
		return wasmPoller{w}, nil
	}
	return w, nil
}

// Module is the module the connector runs from.
func (w *Wasm) Module() *Module { return w.m }

func (w *Wasm) Manifest() Manifest { return ManifestOf(w.m) }

// InputSchema is the action's input_schema from the module.
func (w *Wasm) InputSchema(action string, _ bool) map[string]any { return w.m.InputSchema(action) }

// Supports says whether the module declares the operation.
func (w *Wasm) Supports(op string) bool { return w.m.HasCapability(op) }

// Program compiles the module, once, and returns it.
func (w *Wasm) Program(ctx context.Context) (*sandbox.Program, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.prog != nil {
		return w.prog, nil
	}
	p, err := sandbox.Compile(ctx, w.m.Wasm(), w.m.Host)
	if err != nil {
		return nil, err
	}
	w.prog = p
	return p, nil
}

func (w *Wasm) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	a, ok := w.m.Actions[call.Action]
	if !ok {
		return nil, invalidf("unknown action %q", call.Action)
	}
	return w.run(ctx, wasmCall{op: "invoke", action: call.Action, input: call.Input, conn: call.Connection,
		opened: call.Opened, key: call.IdempotencyKey, readOnly: a.ReadOnly})
}

func (w *Wasm) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	return w.op(ctx, "test", conn)
}

func (w *Wasm) Discover(ctx context.Context, conn map[string]any) (map[string]any, error) {
	return w.op(ctx, "discover", conn)
}

func (w *Wasm) FieldClasses(ctx context.Context, conn map[string]any) (map[string]FieldClass, error) {
	out, err := w.op(ctx, "classify", conn)
	if err != nil {
		return nil, err
	}
	return fieldClassesOf(out), nil
}

func (w *Wasm) Search(ctx context.Context, conn map[string]any, q Query) (map[string]any, error) {
	if !w.m.HasCapability("search") {
		return w.op(ctx, "search", conn)
	}
	return w.run(ctx, wasmCall{op: "search", conn: conn, readOnly: true,
		query: map[string]any{"entity": q.Entity, "text": strings.TrimSpace(q.Text), "limit": q.Limit}})
}

func (p wasmPoller) Poll(ctx context.Context, conn map[string]any, q PollQuery) (map[string]any, error) {
	return p.run(ctx, wasmCall{op: "poll", conn: conn, readOnly: true,
		poll: map[string]any{"trigger": q.Trigger, "config": q.Config, "cursor": q.Cursor, "max_events": q.MaxEvents}})
}

// op runs an operation that takes the connection alone.
func (w *Wasm) op(ctx context.Context, op string, conn map[string]any) (map[string]any, error) {
	if !w.m.HasCapability(op) {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: "the " + w.m.Key + " connector does not support this"}
	}
	return w.run(ctx, wasmCall{op: op, conn: conn, readOnly: true})
}

// wasmCall is one call of a module.
type wasmCall struct {
	op, action  string
	input, conn map[string]any
	// opened are the JSON pointers of the input's opened secrets.
	opened   []string
	key      string
	readOnly bool
	query    map[string]any
	poll     map[string]any
}

// moduleCodes maps the codes a module answers with to error codes.
var moduleCodes = map[string]agentv2.ErrorCode{
	"invalid_input":     agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT,
	"not_found":         agentv2.ErrorCode_ERROR_CODE_NOT_FOUND,
	"permission_denied": agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED,
	"conflict":          agentv2.ErrorCode_ERROR_CODE_CONFLICT,
	"rate_limited":      agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED,
	"unreachable":       agentv2.ErrorCode_ERROR_CODE_UNREACHABLE,
	"timeout":           agentv2.ErrorCode_ERROR_CODE_TIMEOUT,
	"transient":         agentv2.ErrorCode_ERROR_CODE_TRANSIENT,
	"permanent":         agentv2.ErrorCode_ERROR_CODE_PERMANENT,
}

func (w *Wasm) run(ctx context.Context, c wasmCall) (map[string]any, error) {
	what := c.action
	if c.op != "invoke" {
		what = c.op
	}
	failed := w.m.Name + " " + what + " failed"
	prog, err := w.Program(ctx)
	if err != nil {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the %s connector's module does not load: %v", w.m.Key, err)
	}
	if c.key == "" {
		var b [16]byte
		_, _ = rand.Read(b[:])
		c.key = fmt.Sprintf("%x", b)
	}
	conn := withDefaults(w.m.ConnectionDefaults(), c.conn)
	h := newWasmHost(w, conn, c)
	input, err := h.hideOpened(c.input, c.opened)
	if err != nil {
		return nil, err
	}
	env := map[string]any{"host": contract.HostVersion, "op": c.op, "action": c.action, "input": input,
		"connection": w.visibleConnection(conn), "idempotency_key": c.key, "secret_tag": h.tag,
		"now": time.Now().UTC().Format(time.RFC3339Nano)}
	if c.query != nil {
		env["query"] = c.query
	}
	if c.poll != nil {
		env["poll"] = c.poll
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return nil, invalidf("the input does not encode: %v", err)
	}
	answer, err := prog.Call(ctx, raw, h)
	if h.fatal != nil {
		return nil, h.fatal
	}
	if err != nil {
		e := &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: failed}
		var se *sandbox.Error
		if errors.As(err, &se) {
			e.Detail = KeepDetail(h.scrubText(se.Message))
			switch se.Kind {
			case sandbox.Deadline:
				e.Code = agentv2.ErrorCode_ERROR_CODE_TIMEOUT
			case sandbox.Load:
				e.Code = agentv2.ErrorCode_ERROR_CODE_AGENT
			}
		}
		return nil, e
	}
	var a struct {
		Output map[string]any `json:"output"`
		Error  *struct {
			Code        string  `json:"code"`
			Message     string  `json:"message"`
			RetryAfterS float64 `json:"retry_after_s"`
		} `json:"error"`
	}
	if err := json.Unmarshal(answer, &a); err != nil || (a.Output == nil) == (a.Error == nil) {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: failed,
			Detail: "the module's answer is not {\"output\": {...}} or {\"error\": {...}}"}
	}
	if a.Error != nil {
		code, ok := moduleCodes[a.Error.Code]
		if !ok {
			code = agentv2.ErrorCode_ERROR_CODE_PERMANENT
		}
		e := &Error{Code: code, Message: failed, Detail: KeepDetail(h.scrubText(a.Error.Message))}
		if a.Error.RetryAfterS > 0 {
			e.RetryAfter = time.Duration(min(a.Error.RetryAfterS, 3600) * float64(time.Second))
		}
		return nil, e
	}
	out, _ := h.scrubValue(a.Output).(map[string]any)
	return out, nil
}

// visibleConnection is what the module sees of a connection: its declared fields, without the
// secret ones and the credentials.
func (w *Wasm) visibleConnection(conn map[string]any) map[string]any {
	classes := w.m.FieldClasses()
	out := map[string]any{}
	for _, f := range w.m.Connection.Fields {
		if f.Secret || classes[strings.ToLower(f.Key)] == contract.ClassCredential {
			continue
		}
		if v, ok := conn[f.Key]; ok {
			out[f.Key] = v
		}
	}
	return out
}

// secretFields are the connection's secret values by field: the fields marked secret and those
// of class credential.
func (w *Wasm) secretFields(conn map[string]any) map[string]string {
	classes := w.m.FieldClasses()
	out := map[string]string{}
	for _, f := range w.m.Connection.Fields {
		if !f.Secret && classes[strings.ToLower(f.Key)] != contract.ClassCredential {
			continue
		}
		if v, ok := conn[f.Key]; ok && v != nil {
			out[f.Key] = scalarText(v)
		}
	}
	return out
}

// Installed loads the connector modules installed under dir, one per subdirectory, sorted by
// directory name. A module that does not load is left out, with its error.
func Installed(dir string) ([]Connector, []error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, []error{err}
	}
	var out []Connector
	var errs []error
	fsys := os.DirFS(dir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := contract.Load(fsys, e.Name())
		if err == nil && m.TheKind() == contract.KindBuiltin {
			err = errors.New("a builtin module describes a connector compiled into incentru, and cannot be installed")
		}
		var c Connector
		if err == nil {
			c, err = FromModule(m)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the connector installed in %s: %w", filepath.Join(dir, e.Name()), err))
			continue
		}
		out = append(out, c)
	}
	return out, errs
}
