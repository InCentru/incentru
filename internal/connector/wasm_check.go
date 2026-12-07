// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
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
