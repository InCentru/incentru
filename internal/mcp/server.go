// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/version"
)

// Config is what Serve runs with.
type Config struct {
	// Load reads the local connections; it is called on every tools/list and tools/call, so
	// edits made with `incentru connection` show up at once.
	Load func() (local.Data, error)
	// Registry holds the connectors the owner's locks leave.
	Registry *connector.Registry
	Locks    locks.Locks
	// Run runs a task on this node: agent.(*Agent).RunLocal.
	Run     func(context.Context, *agentv2.Task) *agentv2.Result
	Masking masking.Settings
	// Rows is how many items of a list a client sees; a longer list is sent compact.
	Rows int
	Log  *slog.Logger
	// Activity, when set, is told of every tools/call: names and counts only.
	Activity func(activity.Entry)
}

// DefaultRows is Config.Rows when it is not set.
const DefaultRows = 20

// The protocol versions this server speaks, newest first.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

const instructions = "This server runs actions on the user's InCentru node, against the connections " +
	"configured on it. Call `connections` first to see them. Values in results that look like " +
	"[email 1] are tokens for data the node did not hand over: pass them back unchanged, in any " +
	"input, and the node fills in the real values. Tools that write to a target are marked " +
	"destructive; ask the user before calling one, and use dry_run to check first."

const (
	toolConnections = "connections"
	toolTest        = "test_connection"
	toolDiscover    = "discover"
	toolSearch      = "search"

	maxToolName = 64
	maxLimit    = 100
)

// Serve answers MCP requests from r on w until r ends or ctx is done.
func Serve(ctx context.Context, r io.Reader, w io.Writer, cfg Config) error {
	if cfg.Rows < 1 {
		cfg.Rows = DefaultRows
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := &server{cfg: cfg, table: masking.NewTable()}
	return newConn(r, w).serve(ctx, s.handle)
}

type server struct {
	cfg   Config
	table *masking.Table
	tasks int
	// client is the name the AI tool gave in initialize.
	client string
}

func (s *server) handle(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(params, &p)
		s.client = activity.ToolName(p.ClientInfo.Name)
		v := protocolVersions[0]
		if slices.Contains(protocolVersions, p.ProtocolVersion) {
			v = p.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "incentru", "version": version.Version},
			"instructions":    instructions,
		}, nil
	case "ping":
		return struct{}{}, nil
	case "tools/list":
		tools, err := s.tools()
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, len(tools))
		for i, t := range tools {
			out[i] = t.describe()
		}
		return map[string]any{"tools": out}, nil
	case "tools/call":
		return s.call(ctx, params)
	}
	if strings.HasPrefix(method, "notifications/") {
		return nil, nil
	}
	return nil, &rpcError{Code: codeNoMethod, Message: "unknown method " + method}
}

// tool is one tool a client can call.
type tool struct {
	name        string
	title       string
	description string
	schema      map[string]any
	readOnly    bool
	// For a per-action tool:
	conn   *local.Connection
	c      connector.Connector
	action connector.Action
}

func (t tool) describe() map[string]any {
	return map[string]any{
		"name":        t.name,
		"title":       t.title,
		"description": t.description,
		"inputSchema": t.schema,
		"annotations": map[string]any{
			"title":           t.title,
			"readOnlyHint":    t.readOnly,
			"destructiveHint": !t.readOnly,
			"idempotentHint":  false,
			"openWorldHint":   true,
		},
	}
}

// usable are the connections a client may use: their connector is one the locks leave, and
// not the secret connector, which needs the organisation's key.
func (s *server) usable() ([]local.Connection, error) {
	data, err := s.cfg.Load()
	if err != nil {
		return nil, err
	}
	var out []local.Connection
	for _, c := range data.Connections {
		if _, ok := s.cfg.Registry.Get(c.Connector); ok && c.Connector != "secret" {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// listed reports whether action of c is offered: with the owner's read_only lock on, write
// actions are left out, except those of a connector whose call may only read.
func (s *server) listed(c connector.Connector, a connector.Action) bool {
	if a.ReadOnly || !s.cfg.Locks.ReadOnly {
		return true
	}
	_, maybe := c.(connector.ReadsOnlyCall)
	return maybe
}

func (s *server) tools() ([]tool, error) {
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	connArg := map[string]any{"type": "string", "description": "the connection's name, from `connections`"}
	tools := []tool{
		{name: toolConnections, title: "List connections", readOnly: true,
			description: "Lists the connections on this node, the tool for each of their actions, " +
				"and whether each can be tested, discovered or searched. Never shows configuration.",
			schema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{name: toolTest, title: "Test a connection", readOnly: true,
			description: "Checks that a connection works.",
			schema: map[string]any{"type": "object", "properties": map[string]any{"connection": connArg},
				"required": []string{"connection"}}},
		{name: toolDiscover, title: "Discover a target", readOnly: true,
			description: "Describes a connection's target: its kinds of entity, attributes and " +
				"containers. Structure only, never records.",
			schema: map[string]any{"type": "object", "properties": map[string]any{"connection": connArg},
				"required": []string{"connection"}}},
		{name: toolSearch, title: "Search a target", readOnly: true,
			description: "Looks up entities on a connection's target.",
			schema: map[string]any{"type": "object", "properties": map[string]any{
				"connection": connArg,
				"query":      map[string]any{"type": "string", "description": "what to look for"},
				"entity":     map[string]any{"type": "string", "description": "the kind of entity; empty for the connector's default"},
				"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit, "description": "at most this many results (default 20)"},
			}, "required": []string{"connection", "query"}}},
	}
	taken := map[string]bool{}
	for _, t := range tools {
		taken[t.name] = true
	}
	for i := range conns {
		conn := &conns[i]
		c, _ := s.cfg.Registry.Get(conn.Connector)
		for _, a := range c.Manifest().Actions {
			if !s.listed(c, a) {
				continue
			}
			name := toolName(conn.Name, a.Key, taken)
			taken[name] = true
			tools = append(tools, actionTool(name, conn, c, a))
		}
	}
	return tools, nil
}

// toolName is `<connection>__<action>`, cut to what clients accept and made unique.
func toolName(conn, action string, taken map[string]bool) string {
	full := conn + "__" + action
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, full)
	if len(name) <= maxToolName && !taken[name] {
		return name
	}
	sum := sha256.Sum256([]byte(full))
	return name[:min(len(name), maxToolName-9)] + "_" + hex.EncodeToString(sum[:4])
}

func actionTool(name string, conn *local.Connection, c connector.Connector, a connector.Action) tool {
	input := map[string]any{"type": "object", "description": "the action's input"}
	if req := connector.RequiredInput(c, a.Key); len(req) > 0 {
		props := map[string]any{}
		for _, r := range req {
			props[r] = map[string]any{"type": "string"}
		}
		input["properties"] = props
		input["required"] = req
	}
	desc := fmt.Sprintf("Runs %s on the connection %s (connector %s). ", a.Key, conn.Name, conn.Connector)
	_, maybe := c.(connector.ReadsOnlyCall)
	switch {
	case a.ReadOnly:
		desc += "It only reads."
	case maybe:
		desc += "It writes to the target unless the call only reads (for HTTP: GET and HEAD); " +
			"ask the user first. dry_run true checks the call without sending a write."
	default:
		desc += "It writes to the target: ask the user first. dry_run true checks the call without writing."
	}
	schema := map[string]any{"type": "object", "properties": map[string]any{
		"input":   input,
		"dry_run": map[string]any{"type": "boolean", "description": "check without writing"},
	}}
	if _, ok := input["required"]; ok {
		schema["required"] = []string{"input"}
	}
	return tool{name: name, title: a.Key + " on " + conn.Name, description: desc, schema: schema,
		readOnly: a.ReadOnly, conn: conn, c: c, action: a}
}

func invalid(format string, a ...any) error {
	return &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf(format, a...)}
}

func (s *server) call(ctx context.Context, params json.RawMessage) (any, error) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, invalid("tools/call needs a tool name")
	}
	args := map[string]any{}
	if len(p.Arguments) > 0 && string(p.Arguments) != "null" {
		dec := json.NewDecoder(bytes.NewReader(p.Arguments))
		dec.UseNumber()
		if err := dec.Decode(&args); err != nil {
			return nil, invalid("the arguments must be an object")
		}
	}
	tools, err := s.tools()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(tools, func(t tool) bool { return t.name == p.Name })
	if i < 0 {
		return nil, invalid("unknown tool %s", p.Name)
	}
	t := tools[i]
	var out any
	e := activity.Entry{Tool: s.client, Change: !t.readOnly}
	switch t.name {
	case toolConnections:
		e.Action = t.name
		out, err = s.listConnections()
	case toolTest, toolDiscover, toolSearch:
		e.Connection, _ = args["connection"].(string)
		e.Action = t.name
		out, err = s.connectionOp(ctx, t.name, args)
	default:
		e.Connection, e.Action = t.conn.Name, t.action.Key
		e.DryRun, _ = args["dry_run"].(bool)
		out, err = s.invoke(ctx, t, args)
	}
	s.record(e, out, err)
	return out, err
}

// record tells Config.Activity of a call: whether it worked and how many values its result hid.
func (s *server) record(e activity.Entry, out any, err error) {
	if s.cfg.Activity == nil {
		return
	}
	if e.Tool == "" {
		e.Tool = activity.ToolName("")
	}
	if m, ok := out.(map[string]any); ok && err == nil {
		e.OK = m["isError"] != true
		if c, ok := m["content"].([]map[string]any); ok {
			for _, part := range c {
				text, _ := part["text"].(string)
				e.Hidden += masking.CountHidden(text)
			}
		}
	}
	e.Time = time.Now()
	s.cfg.Activity(e)
}

func (s *server) listConnections() (any, error) {
	tools, err := s.tools()
	if err != nil {
		return nil, err
	}
	type action struct {
		Key      string `json:"key"`
		ReadOnly bool   `json:"read_only"`
		Tool     string `json:"tool"`
	}
	type entry struct {
		Name      string   `json:"name"`
		Connector string   `json:"connector"`
		Actions   []action `json:"actions"`
		Test      bool     `json:"test"`
		Discover  bool     `json:"discover"`
		Search    bool     `json:"search"`
	}
	out := []*entry{}
	byName := map[string]*entry{}
	for _, t := range tools {
		if t.conn == nil {
			continue
		}
		e := byName[t.conn.Name]
		if e == nil {
			e = &entry{Name: t.conn.Name, Connector: t.conn.Connector, Actions: []action{},
				Test: supports(t.c, "test"), Discover: supports(t.c, "discover"), Search: supports(t.c, "search")}
			byName[e.Name] = e
			out = append(out, e)
		}
		e.Actions = append(e.Actions, action{Key: t.action.Key, ReadOnly: t.action.ReadOnly, Tool: t.name})
	}
	conns, err := s.usable() // connections whose every action the locks leave out
	if err != nil {
		return nil, err
	}
	for _, c := range conns {
		if byName[c.Name] == nil {
			k, _ := s.cfg.Registry.Get(c.Connector)
			out = append(out, &entry{Name: c.Name, Connector: c.Connector, Actions: []action{},
				Test: supports(k, "test"), Discover: supports(k, "discover"), Search: supports(k, "search")})
		}
	}
	return textResult(compactJSON(map[string]any{"connections": out}), false), nil
}

func supports(c connector.Connector, op string) bool {
	var ok bool
	switch op {
	case "test":
		_, ok = c.(connector.Tester)
	case "discover":
		_, ok = c.(connector.Discoverer)
	case "search":
		_, ok = c.(connector.Searcher)
	}
	if p, partial := c.(connector.Partial); ok && partial {
		return p.Supports(op)
	}
	return ok
}

// find returns the usable connection the arguments name.
func (s *server) find(args map[string]any) (*local.Connection, error) {
	name, _ := args["connection"].(string)
	if name == "" {
		return nil, invalid("give the connection's name")
	}
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	for i := range conns {
		if conns[i].Name == name {
			return &conns[i], nil
		}
	}
	return nil, invalid("there is no connection %q on this node; call `connections` to see them", name)
}

func (s *server) connectionOp(ctx context.Context, op string, args map[string]any) (any, error) {
	conn, err := s.find(args)
	if err != nil {
		return nil, err
	}
	pc, err := conn.Proto()
	if err != nil {
		return nil, err
	}
	t := &agentv2.Task{}
	switch op {
	case toolTest:
		t.Kind = &agentv2.Task_TestConnection{TestConnection: &agentv2.TestConnection{Connector: conn.Connector, Connection: pc}}
	case toolDiscover:
		t.Kind = &agentv2.Task_Discover{Discover: &agentv2.Discover{Connector: conn.Connector, Connection: pc}}
	case toolSearch:
		query, _ := args["query"].(string)
		entity, _ := args["entity"].(string)
		limit := DefaultRows
		if n, ok := args["limit"].(json.Number); ok {
			if v, err := n.Int64(); err == nil && v >= 1 {
				limit = int(min(v, maxLimit))
			}
		}
		t.Kind = &agentv2.Task_Search{Search: &agentv2.Search{Connector: conn.Connector, Connection: pc,
			Entity: entity, Query: fmt.Sprint(s.table.Reveal(query)), Limit: uint32(limit)}}
	}
	return s.run(ctx, conn, t), nil
}

func (s *server) invoke(ctx context.Context, t tool, args map[string]any) (any, error) {
	input := map[string]any{}
	if v, ok := args["input"]; ok && v != nil {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, invalid("input must be an object")
		}
		input = m
	}
	dryRun, _ := args["dry_run"].(bool)
	raw, err := json.Marshal(s.table.Reveal(input))
	if err != nil {
		return nil, err
	}
	pc, err := t.conn.Proto()
	if err != nil {
		return nil, err
	}
	return s.run(ctx, t.conn, &agentv2.Task{DryRun: dryRun, Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
		Connector: t.conn.Connector, Action: t.action.Key, InputJson: raw, Connection: pc}}}), nil
}

// run runs t and returns its result as the client may see it.
func (s *server) run(ctx context.Context, conn *local.Connection, t *agentv2.Task) map[string]any {
	s.tasks++
	t.TaskId = fmt.Sprintf("mcp-%d", s.tasks)
	r := s.cfg.Run(ctx, t)
	if ok := r.GetSucceeded(); ok != nil {
		return textResult(s.mask(conn, ok.GetOutputJson()), false)
	}
	f := r.GetFailed()
	if f == nil {
		return textResult("the task gave no result", true)
	}
	msg := f.GetError().GetMessage()
	if msg == "" {
		msg = "the task failed"
	}
	s.cfg.Log.Warn("an MCP call failed", "task", t.GetTaskId(), "connection", conn.Name)
	text := s.table.HideKnown(msg)
	if out := f.GetOutputJson(); len(out) > 0 {
		text += "\n" + s.mask(conn, out)
	}
	return textResult(text, true)
}

// mask returns raw, a JSON output, masked and compact.
func (s *server) mask(conn *local.Connection, raw []byte) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "{}"
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "the result could not be read"
	}
	return compactJSON(masking.Mask(v, s.table, s.cfg.Masking, conn.ID, "", s.cfg.Rows))
}

func compactJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "{}"
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func textResult(text string, isError bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isError}
}
