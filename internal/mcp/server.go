// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/orgapi"
	"github.com/InCentru/incentru/internal/oversight"
	"github.com/InCentru/incentru/internal/preview"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/tasks"
	"github.com/InCentru/incentru/internal/version"
)

// Config is what Serve runs with.
type Config struct {
	// Caller is the authenticated person. Only a local process may leave it nil.
	Caller  *rules.Caller
	Number  func(string, int) int
	Machine func(*Config) error

	ListChanged bool
	// StateDir shares live calls with the local Client.
	StateDir string

	// Load reads the local connections; it is called on every tools/list and tools/call, so
	// edits made with `incentru connection` show up at once.
	Load func() (local.Data, error)
	// Registry holds the connectors the owner's locks leave.
	Registry *connector.Registry
	Locks    locks.Locks
	// Run runs a task on this node: agent.(*Agent).RunLocalDetail. It returns, apart, the
	// target's own text about a failure.
	Run     func(context.Context, *agentv2.Task) (*agentv2.Result, string)
	Masking masking.Settings
	// Refresh reads changed privacy settings, and changed actions the user added to
	// integrations, before each call.
	Refresh func() (masking.Settings, bool)
	// Suggest records a need locally. ShowField gives the user a link or command.
	Suggest   func(suggest.Entry)
	ShowField func(system, field string) string
	// AddActions, when set, offers the tool that asks the user to add an action to an integration.
	AddActions *AddActions
	// Needed gives those of a connection's fields that something says an AI tool needs, the most
	// needed first.
	Needed func(c local.Connection, fields []string) []string
	// Rows is how many items of a list a client gets at first; a longer list is sent compact, and
	// the read_more tool gives the rest.
	Rows int
	// Tools says which tools tools/list gives: ToolsAuto (also when empty), ToolsAll or ToolsShort.
	Tools string
	Log   *slog.Logger
	// Index, when set, is the index of the people and things in the local connections' systems,
	// which the find tool searches.
	Index *index.Cache
	// Activity, when set, is told of every tools/call: names and counts only.
	Activity func(activity.Entry)
	// Reveal, when set, keeps each call that holds a placeholder, with the values behind it, so
	// the user can read it in the Client; the AI tool is offered a link and gets no value. Nil
	// keeps nothing and offers no show_user tool.
	Reveal *reveal.Writer
	// Record, when set, keeps the plain record of the session: its steps in names, counts and
	// placeholders, and what the AI tool says it is for. NoWords keeps out the AI tool's own words,
	// since the values they may hold are not to be kept.
	Record  *sessions.Writer
	NoWords bool
	// Oversight gives the terms the person's organisation collects their session records under, if
	// it does. The person is told before the session's first call, and only then is it collected.
	Oversight func() (oversight.Terms, bool)
	// Link returns the Client's address for line n of the Reveal session.
	Link func(n int) string
	// Org returns the client for the organisation's control plane, acting as the person whose
	// API token is set up, or nil when none is; it is called on every tools/list and tools/call.
	// Nil leaves the workflow tools out.
	Org func() (*orgapi.Client, error)
	// Open has the running node open run data sealed under the org key (control.Open); nil, or
	// an error, leaves a run's values sealed.
	Open func(map[string]*agentv2.SealedData) (map[string][]byte, error)
	// Trust reads the node's trust state (roster.Load of its state directory), on every
	// run_workflow that seals inputs. A pinned node seals only to an intake node an
	// administrator admitted. Nil is an unpinned node.
	Trust func() (roster.File, error)
	// Approvals keeps the changes that wait for a person's approval: every change when the
	// owner's approve_changes lock is on, or once the session read text from a connection holding
	// outside content. With either and Approvals nil, every change is refused.
	Approvals *approval.Store
	// Rules determine which systems, actions and fields the caller may use.
	Rules *rules.Source
	// ApprovalLink returns the Client's address for the held change id.
	ApprovalLink func(id string) string
	// Initialized, when set, is called once, on the first initialize request: the server has
	// started properly.
	Initialized func()
	// AIChanges returns the organisation's rule for changes made by AI tools in force on this
	// node (agent.LoadAIChangesInForce); it is called on every tools/list and tools/call. Nil, or
	// a nil rule, applies none. With require_approval on, a change on a connection the rule does
	// not exempt runs only once an approver approves it in InCentru Cloud, asked through Org.
	AIChanges func() (*agentv2.AiChanges, error)
	// NodeID is this node's id in the organisation, sent with a change for approval.
	NodeID string
	// Seal has the running node seal values under the org key as run data (control.Seal), for a
	// change sent for approval. Nil, or control.ErrNotRunning or control.ErrNoOrgKey, sends the
	// change with placeholders instead.
	Seal func(map[string][]byte) (map[string]*agentv2.SealedData, error)
	// Tasks, when set, runs the tasks of several steps the tasks, run_task and task_result tools
	// offer, as the Client runs them.
	Tasks *tasks.Engine
	// TaskWait is how long run_task waits for a check or a run; 0 is taskWait.
	TaskWait time.Duration
	// Jobs, when set, is told of every action and task that ran: names only (repeats.Call).
	// UsualJobs, when set, returns the jobs AI tools did several times that a task covers, which
	// `connections` names.
	Jobs      func(repeats.Call)
	UsualJobs func() []repeats.Job
	// Files, when set, are the lists the person gave, which the files tool reads.
	Files *files.Store
	// TaskLink returns the Client's address for the task with the id.
	TaskLink func(id string) string
	// Place returns words that follow a link in an answer and say where the user finds the page
	// without it, in brackets after a space; page is "approvals", "sessions" or "task". Nil, or
	// "", adds nothing: the link opens on the user's own computer.
	Place func(page string) string
	// Paused, when set, is asked on every tools/call; while it is true every call is answered
	// with PausedMessage and runs nothing.
	Paused func() bool
}

// PausedMessage answers every tool call while the owner has paused AI access on this machine.
const PausedMessage = "InCentru is paused on this computer, so your AI tool can't use your systems right now. " +
	"To continue, choose Resume in InCentru."

// DefaultRows is Config.Rows when it is not set.
const DefaultRows = 20

// The protocol versions this server speaks, newest first.
var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// askFirst is what a tool that changes a target says about asking the user: localHold when the
// user approves each change in the app, orgHold when an approver of the organisation
// approves it in InCentru Cloud.
// whose, when set, is who has to approve in the app instead of the user.
func askFirst(localHold, orgHold bool, whose string) string {
	const how = "then make the same call again)."
	switch {
	case whose != "" && orgHold:
		return "it runs only once " + whose + " approves it in the app and then an approver in InCentru Cloud (each answers with a link; " + how
	case whose != "":
		return "it runs only once " + whose + " approves it in the app (" + how
	case localHold && orgHold:
		return "it runs only once the user approves it in the app and then an approver in InCentru Cloud (each answers with a link; " + how
	case orgHold:
		return "it runs only once an approver approves it in InCentru Cloud (the first call answers with a link; " + how
	case localHold:
		return "it runs only once the user approves it in the app (" + how
	}
	return "ask the user first."
}

const (
	toolConnections = "connections"
	toolTest        = "test_connection"
	toolDiscover    = "discover"
	toolSearch      = "search"
	toolFind        = "find"
	toolShow        = aitools.ShowTool

	// maxShown is the longest text show_user takes, and maxTitle its title.
	maxShown = 32 << 10
	maxTitle = 200

	maxToolName = 64
	maxLimit    = 100

	// readPrefix starts the name of every per-connection tool that only reads, so one allow
	// rule in an AI tool can cover them all.
	readPrefix = aitools.ReadPrefix
)

// The halves of an action whose call may read or change (connector.ReadsOnlyCall): it is offered
// as two tools, one taking only calls that read and one taking the calls that change.
const (
	halfRead   = "read"
	halfChange = "change"
)

// Serve answers MCP requests from r on w until r ends or ctx is done.
func Serve(ctx context.Context, r io.Reader, w io.Writer, cfg Config) error {
	session := New(cfg)
	defer session.End()
	return newConn(r, w).serve(ctx, session.s.handle)
}

// New starts a private MCP session.
func New(cfg Config) *Session {
	if cfg.Rows < 1 {
		cfg.Rows = DefaultRows
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := &server{cfg: cfg, table: masking.NewTable(), heldCalls: map[string]string{},
		orgCalls: map[string]orgCall{}}
	s.table.Number = cfg.Number
	if cfg.Reveal != nil {
		s.session = cfg.Reveal.ID()
	} else if cfg.Record != nil {
		s.session = cfg.Record.ID()
	} else {
		s.session = approval.NewID()
	}
	if cfg.Files != nil {
		s.cfg.Load = s.withFiles(cfg.Load)
		s.lendFiles()
	}
	return &Session{s: s}
}

func (session *Session) End() {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.closed {
		return
	}
	session.closed = true
	cfg := session.s.cfg

	if cfg.Record != nil {
		if err := cfg.Record.End(); err != nil {
			cfg.Log.Warn("the record of this session could not be closed", "err", err)
		}
	}
}

type server struct {
	scripts   scriptSession
	cfg       Config
	dismissed []string
	offered   map[fieldRef]bool
	// noted are the fields an answer has said are hidden, since the privacy settings last changed.
	noted    map[fieldRef]bool
	examples map[fieldRef][]string
	// checkedFields collects the fields tested by a privacy check on proposed settings.
	checkedFields *[]fieldRef
	table         *masking.Table
	// cleanedAt is how many values the table held when the record's words were last gone through.
	cleanedAt int
	// told is the notice this session began with, and notice its text until an answer carried it.
	told   *sessions.Told
	notice string
	tasks  int
	// plainIDs are the ids the AI tool got in plain, plainLinks the numbered places in the links it
	// got (articles/7), and warnedReads the hashes (callHash) of the
	// reads refused once for the number of a placeholder.
	plainIDs    map[plainID]bool
	plainLinks  map[plainID]bool
	warnedReads map[string]bool
	// client is the name the AI tool gave in initialize.
	client      string
	initialized sync.Once
	// session is this process's AI session id: the Reveal session's when there is one.
	session string
	// heldCalls maps a held call's hash (callHash) to the id of its change in Config.Approvals.
	heldMu    sync.Mutex
	heldCalls map[string]string
	// drafts are the hashes (callHash) of the actions this session asked the user to add, and
	// notes counts what it said was missing.
	drafts map[string]bool
	notes  int
	// orgCalls maps the hash of a call waiting for an approver in InCentru Cloud to its request.
	orgMu    sync.Mutex
	orgCalls map[string]orgCall
	// reads are the latest calls of this session that read text from a connection holding
	// outside content (at most maxReads), and readsMore counts the earlier ones. Once there is
	// one, every change waits for the user's approval.
	outsideMu sync.Mutex
	reads     []approval.Read
	readsMore int
	// lists are the latest long lists sent cut, for read_more, the last used one last, and
	// listsMade counts all there were. They are only ever in memory.
	lists     []*keptList
	listsMade int
	// sizes are the sizes of the session's texts since its last kept line.
	sizes sizes
	// sessionsPlace is what Config.Place last said about "sessions" beside a call's link.
	placeMu       sync.Mutex
	sessionsPlace string
	// going are the runs of jobs that were not over when their call was answered. mu is held
	// while a call is answered and while such a run asks what the AI tool may see.
	going    []string
	catching bool
	// checks are the checks of tasks that go through a list, by their call. mu is held.
	checks map[[sha256.Size]byte]*heldCheck
	// lent are the files the session may read, and matches the columns comparisons added to them.
	lent    atomic.Pointer[[]files.File]
	matches []matched
	mu      sync.Mutex
}

func (s *server) handle(ctx context.Context, method string, params json.RawMessage) (any, error) {
	ctx = s.as(ctx)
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
		if s.cfg.Initialized != nil {
			s.initialized.Do(s.cfg.Initialized)
		}
		v := protocolVersions[0]
		if slices.Contains(protocolVersions, p.ProtocolVersion) {
			v = p.ProtocolVersion
		}
		instructions := s.collected() + s.instructions()
		s.sizes.addStart(instructions)
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"prompts": map[string]any{}, "tools": map[string]any{"listChanged": s.cfg.ListChanged}},
			"serverInfo":      map[string]any{"name": "incentru", "version": version.Version},
			"instructions":    instructions,
		}, nil
	case "ping":
		return struct{}{}, nil
	case "prompts/list", "prompts/get":
		s.mu.Lock()
		defer s.mu.Unlock()
		s.refresh()
		return s.scriptPrompt(method, params)
	case "tools/list":
		s.mu.Lock()
		defer s.mu.Unlock()
		s.refresh()
		tools, err := s.tools()
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			if t.blocked == "" && !t.unlisted {
				out = append(out, t.describe())
			}
		}
		if s.cfg.Reveal != nil {
			s.sizes.addTools(out)
		}
		return map[string]any{"tools": out}, nil
	case "tools/call":
		s.sizes.kept = false
		out, err := s.call(ctx, params)
		s.noticeOnce(out, err)
		if !s.sizes.kept { // the next line has the answer's size
			s.sizes.addAnswer(out, err)
		}
		return out, err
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
	// shown is the tool the model calls for this action: this one, or the general tool when this
	// one is not listed. unlisted leaves a tool out of tools/list; a call to it still works.
	shown    string
	unlisted bool
	// required are the keys the action's input must have.
	required []string
	// half is halfRead or halfChange for one half of an action that may read or change, and
	// peer the tool the model calls for the other half, empty when the owner's read_only lock
	// leaves it out.
	half string
	peer string
	// orgHeld is set on a change tool whose changes wait for an approver in InCentru Cloud, and
	// blocked, the answer to every call, on one whose changes cannot run: such a tool is left out
	// of tools/list.
	orgHeld bool
	blocked string
	// asks says the rules about who may do what let the change run only after an OK, the one in need.
	// whose is that in words.
	asks  bool
	need  rules.Need
	whose string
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
	s.dismissed = data.Settings.Dismissed
	set, who := s.rulesNow()
	var out []local.Connection
	for _, c := range data.Connections {
		if _, ok := s.cfg.Registry.Get(c.Connector); ok && c.Connector != "secret" && set.Sees(who, c.ID, time.Now()) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *server) tools() ([]tool, error) {
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	connArg := map[string]any{"type": "string", "description": "the connection's name, from `connections`"}
	tools := []tool{
		{name: toolConnections, title: "List connections", readOnly: true,
			description: "Lists the systems connected here, what each offers (`about`) and whether it can " +
				"be tested, discovered or searched. Never shows configuration.",
			schema: map[string]any{"type": "object", "properties": map[string]any{"purpose": map[string]any{
				"type": "string", "maxLength": sessions.MaxPurpose, "description": "one line for the user's own record: what this is for, without anybody's name"}}}},
		{name: toolTest, title: "Test a connection", readOnly: true,
			description: "Checks that a connection works.",
			schema: map[string]any{"type": "object", "properties": map[string]any{"connection": connArg},
				"required": []string{"connection"}}},
		{name: toolDiscover, title: "Discover a target", readOnly: true,
			description: "Describes a connection's target: its kinds of entity, attributes, " +
				"containers and which everyday facts it keeps. Structure only, never records.",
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
	set, who := s.rulesNow()
	now := time.Now()
	if set != nil {
		tools = slices.DeleteFunc(tools, func(t tool) bool {
			switch t.name {
			case toolTest, toolDiscover:
				return len(conns) == 0
			case toolSearch:
				return !slices.ContainsFunc(conns, func(c local.Connection) bool { return set.Searches(who, c.ID, now) })
			}
			return false
		})
	}
	// Under rules the person's AI tool sees the fields they name, and asking for more changes nothing.
	if s.cfg.ShowField != nil && s.cfg.NodeID == "" && set == nil {
		tools = append(tools, tool{name: toolAsk, title: "Ask to see a field", readOnly: true, unlisted: !s.canAsk(conns),
			description: "Ask the user to show one hidden plain field you need. Only the user can change it.",
			schema:      map[string]any{"type": "object", "properties": map[string]any{"connection": connArg, "field": map[string]any{"type": "string"}, "why": map[string]any{"type": "string", "maxLength": 200}}, "required": []string{"connection", "field", "why"}}})
	}
	if s.addsActions() {
		tools = append(tools, s.addActionTool(conns, connArg))
	}
	if s.cfg.Index != nil && (set == nil || len(conns) > 0) {
		tools = append(tools, findTool())
	}
	if s.cfg.Reveal != nil {
		tools = append(tools, tool{name: toolShow, title: "Show the user", readOnly: true,
			description: "Show the user a plan, a table or an answer you wrote with placeholders: " +
				"incentru puts it in the user's Client with the real values filled in, on their " +
				"machine. The values never come back to you. Returns a link to give the user.",
			schema: map[string]any{"type": "object", "properties": map[string]any{
				"text":  map[string]any{"type": "string", "maxLength": maxShown, "description": "what to show, with placeholders such as [name 1] as you got them"},
				"title": map[string]any{"type": "string", "maxLength": maxTitle, "description": "a short title, such as \"Plan\""},
			}, "required": []string{"text"}}})
	}
	tools = append(tools, readMoreTool())
	if s.cfg.Files != nil {
		tools = append(tools, filesTool())
	}
	tools = append(tools, s.generalTools()...)
	tools = append(tools, s.workflowTools()...)
	tools = append(tools, s.taskTools()...)
	taken := map[string]bool{}
	for _, t := range tools {
		taken[t.name] = true
	}
	name := func(conn, action string) string {
		n := toolName(conn, action, taken)
		taken[n] = true
		return n
	}
	// With the owner's read_only lock on, actions that change a target are left out; an action
	// that may read or change keeps its read half.
	readOnly := s.cfg.Locks.ReadOnly
	gate := s.orgGate()
	for i := range conns {
		conn := &conns[i]
		c, _ := s.cfg.Registry.Get(conn.Connector)
		orgHeld, blocked := gate(conn)
		changeTool := func(t tool) tool {
			t.orgHeld, t.blocked = orgHeld, blocked
			a := set.May(who, conn.ID, t.action.Key, false, now)
			if t.asks = a.Asks(); t.asks {
				t.need, t.whose = a.Need, approvers(set, []rules.Need{a.Need})
			}
			return t
		}
		for _, a := range c.Manifest().Actions {
			reads := set.May(who, conn.ID, a.Key, true, now).Allowed()
			changes := !readOnly && set.May(who, conn.ID, a.Key, false, now).Allowed()
			switch {
			case a.ReadOnly:
				if reads {
					tools = append(tools, actionTool(name(readPrefix+conn.Name, a.Key), "", "", conn, c, a))
				}
			case connector.EitherWay(c, a):
				read, change := "", ""
				if reads {
					read = name(readPrefix+conn.Name, a.Key)
				}
				if changes {
					change = name(conn.Name, a.Key)
				}
				if reads {
					tools = append(tools, actionTool(read, halfRead, change, conn, c, a))
				}
				if changes {
					tools = append(tools, changeTool(actionTool(change, halfChange, read, conn, c, a)))
				}
			case changes:
				tools = append(tools, changeTool(actionTool(name(conn.Name, a.Key), "", "", conn, c, a)))
			}
		}
	}
	s.shorten(tools)
	for i := range tools {
		if t := &tools[i]; t.conn != nil {
			t.description = actionDescription(*t, s.holds())
		}
	}
	return tools, nil
}

// toolName is `<connection>__<action>` (conn carries readPrefix for a tool that only reads), cut to what clients accept and made unique.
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

// actionTool is the tool for action a of conn, or for one half of it (half, with peer the other
// half's tool). Its description comes later, once it is known which tools are listed.
func actionTool(name, half, peer string, conn *local.Connection, c connector.Connector, a connector.Action) tool {
	readOnly := a.ReadOnly || half == halfRead
	var input map[string]any
	if is, ok := c.(connector.InputSchemer); ok {
		input = is.InputSchema(a.Key, readOnly)
	}
	if input == nil {
		input = connector.ModuleOf(c).InputSchema(a.Key)
	}
	if input == nil {
		input = map[string]any{"type": "object"}
		if req := connector.RequiredInput(c, a.Key); len(req) > 0 {
			props := map[string]any{}
			for _, r := range req {
				props[r] = map[string]any{"type": "string"}
			}
			input["properties"] = props
			input["required"] = req
		}
	}
	input = contract.SchemaForAI(input)
	required := requiredKeys(input)
	props := map[string]any{"input": input}
	schema := map[string]any{"type": "object", "properties": props}
	if readOnly {
		maps.Copy(props, viewSchema())
		if len(required) > 0 {
			schema["required"] = []string{"input"}
		}
	} else {
		maps.Copy(props, changeSchema())
	}
	title := a.Key + " on " + conn.Name
	if half != "" {
		title = half + " " + title
	}
	return tool{name: name, title: title, schema: schema, required: required,
		readOnly: readOnly, conn: conn, c: c, action: a, half: half, peer: peer, shown: name}
}

// requiredKeys are the keys schema, the JSON Schema of an action's input, requires.
func requiredKeys(schema map[string]any) []string {
	switch req := schema["required"].(type) {
	case []string:
		return req
	case []any:
		var out []string
		for _, k := range req {
			if k, ok := k.(string); ok {
				out = append(out, k)
			}
		}
		return out
	}
	return nil
}

// changeSchema is what every tool that changes a target takes besides one input.
func changeSchema() map[string]any {
	return map[string]any{
		"inputs":  map[string]any{"type": "array", "maxItems": maxInputs, "items": map[string]any{"type": "object"}},
		"dry_run": map[string]any{"type": "boolean"},
		"why":     map[string]any{"type": "string", "maxLength": maxWhy},
	}
}

// actionText is the action's title and what it does, as its module says it.
func actionText(t tool) (title, does string) {
	if m := connector.ModuleOf(t.c); m != nil {
		if a := m.Actions[t.action.Key]; a != nil {
			title, does = a.Title, strings.TrimSpace(a.Description)
		}
	}
	if title == "" {
		title = preview.Humanize(t.action.Key)
	}
	return title, does
}

// ownAction is what the model reads about an action the user added.
const ownAction = "Made by the user, not checked by incentru."

// actionDescription is what the model reads about t, a tool for one action. localHold is set when
// every change waits for the user's approval.
func actionDescription(t tool, localHold bool) string {
	title, does := actionText(t)
	desc := title + " on " + t.conn.Name + "."
	if does != "" {
		desc += " " + does
	}
	if t.action.Own {
		desc += " " + ownAction
	}
	ask := askFirst(localHold || t.action.AlwaysApprove, t.orgHeld, t.whose)
	switch {
	case t.half == halfRead && t.peer != "":
		desc += " Only reads (for HTTP: GET and HEAD); for POST, PUT, PATCH or DELETE use " + t.peer + "."
	case t.half == halfRead:
		desc += " Only reads (for HTTP: GET and HEAD): the owner allows only reads on this machine."
	case t.half == halfChange:
		desc += " Only calls that change the system (for HTTP: POST, PUT, PATCH and DELETE): " + ask +
			" For GET and HEAD use " + t.peer + "."
	case t.readOnly:
		desc += " Only reads."
	default:
		desc += " Changes the system: " + ask
	}
	if strings.TrimSpace(t.conn.Description) != "" {
		desc += " Read `about` in `connections` first."
	}
	return desc
}

// cut returns s cut to at most n bytes on a character boundary, with more appended when it was cut.
func cut(s string, n int, more string) string {
	if len(s) <= n {
		return s
	}
	i := n
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return strings.TrimRight(s[:i], " \n") + more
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
	if s.cfg.Paused != nil && s.cfg.Paused() {
		return textResult(PausedMessage, true), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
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
		if err := s.unknown("unknown tool %s", p.Name); !errors.Is(err, errRuled) {
			return nil, err
		}
		return s.refuseRuled(p.Name, args), nil
	}
	t := tools[i]
	if t.name == toolReadAction || t.name == toolRunAction {
		if s.cfg.Rules.Current() != nil && !offers(tools, args) {
			return s.refuseRuled(t.name, args), nil
		}
		if t, args, err = resolve(tools, t, args); err != nil {
			return nil, err
		}
	}
	if s.cfg.Caller != nil {
		if refusal := s.checkPlaceholders(args); refusal != nil {
			return refusal, nil
		}
	}
	var out any
	started := time.Now()
	// A task owns its progress through planning and execution, even if the call returns first.
	if t.name != toolRunTask {
		w := doing.Work{Kind: doing.Call, Tool: aiTool(s.client)}
		if t.conn != nil {
			w.System = t.conn.Name
		} else if t.name == toolTest || t.name == toolSearch || t.name == toolDiscover {
			if conn, err := s.find(args); err == nil {
				w.System = conn.Name
			}
		}
		switch t.name {
		case toolTest:
			w.Kind = doing.Test
		case toolSearch:
			w.Kind = doing.Search
		}
		var job *doing.Job
		ctx, job = doing.Start(ctx, s.cfg.StateDir, w)
		defer job.End()
	}
	e := activity.Entry{Tool: s.client, Change: !t.readOnly}
	switch t.name {
	case toolConnections:
		e.Action = t.name
		s.notePurpose(args)
		out, err = s.listConnections(tools)
	case toolTest, toolDiscover, toolSearch:
		e.Connection, _ = args["connection"].(string)
		e.Action = t.name
		if conn, err := s.find(args); err == nil {
			c, _ := s.cfg.Registry.Get(conn.Connector)
			s.reach(&e, conn, c, "")
		}
		out, err = s.connectionOp(ctx, tools, t.name, args)
	case toolAsk:
		e.Action = t.name
		e.Connection, _ = args["connection"].(string)
		out, err = s.askToSee(args)
	case ToolAddAction:
		e.Action = t.name
		e.Connection, _ = args["connection"].(string)
		e.Change = args["action"] != nil
		out, err = s.addAction(ctx, args)
	case toolShow:
		e.Action = t.name
		out, err = s.showUser(args)
	case toolFiles:
		out, err = s.callFiles(ctx, tools, &e, args)
	case toolReadMore:
		e.Action = t.name
		out, err = s.readMore(&e, args)
	case toolActionHelp:
		e.Connection, _ = args["connection"].(string)
		e.Action = t.name
		out, err = s.actionHelp(tools, args)
	case toolFind:
		e.Action = t.name
		out, err = s.findTool(ctx, args)
	case toolWorkflows, toolRunWorkflow, toolRunResult:
		e.Action = t.name
		e.DryRun, _ = args["dry_run"].(bool)
		out, err = s.callWorkflow(ctx, t.name, args)
	case toolTasks, toolRunTask, toolTaskResult:
		e.Action = t.name
		e.DryRun, _ = args["dry_run"].(bool)
		e.Task, _ = args["task"].(string)
		out, err = s.callTask(ctx, t.name, args)
	default:
		e.Connection, e.Action = t.conn.Name, t.action.Key
		e.DryRun, _ = args["dry_run"].(bool)
		s.reach(&e, t.conn, t.c, t.action.Key)
		if t.blocked != "" {
			out = refuse(sessions.WhyOrganisation, t.blocked)
		} else if refusal := s.checkActionIDs(t, args); refusal != nil {
			out = refusal
		} else if args["inputs"] != nil {
			out, err = s.invokeAll(ctx, t, args, e)
		} else {
			out, err = s.invoke(ctx, t, args)
		}
	}
	if answer, ok := s.ruled(&e, err); ok {
		out, err = answer, nil
	}
	m, _ := out.(map[string]any)
	e.TookMS = new(time.Since(started).Milliseconds())
	if m[recordedKey] != true {
		s.record(e, out, err)
	}
	s.noteJob(ctx, t, args, m, err)
	read, _ := m[readKey].(readInfo)
	taints := err == nil && read.taints()
	if err == nil && read.conn != "" {
		addNote(m, sourceNote(read, taints && !s.tainted()))
	}
	n := 0
	if t.name != toolShow {
		n = s.keep(t, e, args, m, err)
	}
	s.recordStep(t, e, args, m, err, n)
	if taints {
		s.noteRead(approval.Read{Connection: read.conn, Tool: t.name, Input: sentInput(t, args),
			Texts: read.rep.Written, Summaries: read.rep.Summaries, Time: time.Now().UTC(), N: n})
	}
	if m != nil {
		delete(m, readKey)
		delete(m, outsideKey)
		delete(m, refusedKey)
		delete(m, approvalKey)
		delete(m, approvalIDKey)
		delete(m, approvalByKey)
		delete(m, carriedKey)
		delete(m, detailKey)
		delete(m, recordedKey)
		delete(m, whyKey)
		delete(m, stepKey)
	}
	return out, err
}

// sentInput is what the AI tool gave a call to act on: an action's input or inputs, and every
// argument of any other tool.
func sentInput(t tool, args map[string]any) string {
	var in any = args
	if t.conn != nil {
		in = args["input"]
		if several := args["inputs"]; several != nil {
			in = several
		}
	}
	if in == nil {
		return ""
	}
	return compactJSON(in)
}

// reach notes on e the hosts a call of action on conn connects to; action is "" for a call that
// is not one of the connector's actions. The connection's fields hold secrets; only the hosts are
// taken from them.
func (s *server) reach(e *activity.Entry, conn *local.Connection, c connector.Connector, action string) {
	e.Reach = true
	if c == nil {
		e.HostsUnknown = true
		return
	}
	e.Hosts = connector.ReachesAction(c, conn.Config, action)
	e.HostsUnknown = e.Hosts == nil
}

// keep adds a call to the Reveal session: its input, the answer the AI tool got and the target's
// text held back from it, so the user can follow the whole session in the Client. When the call
// ran and its answer hid values or text, or it changes a target with values it hid, keep adds a
// part to the result with the link where the user sees it filled in. The part holds no value and
// no placeholder. A refused call, a call held for approval and a failed call get no part, so what
// the AI tool reads about them stays the same. It returns the call's line in the session, 0 when
// it kept none.
func (s *server) keep(t tool, e activity.Entry, args map[string]any, m map[string]any, callErr error) int {
	if s.cfg.Reveal == nil {
		return 0
	}
	var content []map[string]any
	answer, detail := "", ""
	if m != nil {
		content, _ = m["content"].([]map[string]any)
		if len(content) > 0 {
			answer, _ = content[0]["text"].(string)
		}
		detail, _ = m[detailKey].(string)
	}
	if callErr != nil {
		answer = callErr.Error()
	} else if len(content) == 0 {
		return 0
	}
	input := sentInput(t, args)
	inputTokens, answerTokens := masking.Tokens(input), masking.Tokens(answer)
	line := reveal.Line{Kind: reveal.KindCall, AITool: aiTool(s.client),
		Tool: t.name, Connection: e.Connection, Action: e.Action, Change: !t.readOnly,
		DryRun: e.DryRun && !t.readOnly, OK: callErr == nil && m["isError"] != true,
		Input: input, Output: answer, Detail: detail,
		Values: s.table.Subset(append(inputTokens, append(answerTokens, masking.Tokens(detail)...)...))}
	if m != nil {
		line.Refused = m[refusedKey] == true
		line.Approval, _ = m[approvalKey].(string)
		line.ApprovalID, _ = m[approvalIDKey].(string)
		line.ReadOutside, _ = m[outsideKey].([]int)
		if read, ok := m[readKey].(readInfo); ok {
			line.Fields = fieldCounts(read.rep)
		}
	}
	link := func(int) string { return "" }
	place := ""
	if s.cfg.Link != nil && callErr == nil && !line.Refused && !held(m) {
		shown, changed := len(s.table.Subset(answerTokens)), len(s.table.Subset(inputTokens))
		place = s.place("sessions")
		again := s.placeSaid(place)
		link = func(n int) string {
			text := s.linkText(n, !t.readOnly, e.DryRun, shown, changed, detail != "")
			if text == "" || again {
				return text
			}
			return text + place
		}
	}
	// The line holds the size of its own link, whose number is not known yet: a digit or two more.
	n, err := s.addLine(line, m, callErr, link(1))
	if err != nil {
		s.cfg.Log.Warn("a call could not be kept for the Client", "err", err)
		return 0
	}
	if text := link(n); text != "" {
		s.sayPlace(place)
		m["content"] = append(m["content"].([]map[string]any), map[string]any{"type": "text", "text": text})
	}
	return n
}

// place is Config.Place's words for page, or "".
func (s *server) place(page string) string {
	if s.cfg.Place == nil {
		return ""
	}
	return s.cfg.Place(page)
}

// placeSaid reports whether the session's last link to a call already came with these words, so
// that they are not repeated on every answer.
func (s *server) placeSaid(place string) bool {
	s.placeMu.Lock()
	defer s.placeMu.Unlock()
	return s.sessionsPlace == place
}

func (s *server) sayPlace(place string) {
	s.placeMu.Lock()
	defer s.placeMu.Unlock()
	s.sessionsPlace = place
}

// linkText is the part of an answer with the link to line n, where the user sees the shown values
// of the answer or the changed ones of the input filled in, or the system's text held back
// (detail). It is empty when there is nothing to see.
func (s *server) linkText(n int, change, dryRun bool, shown, changed int, detail bool) string {
	switch {
	case change && changed > 0 && dryRun:
		return fmt.Sprintf("The user can check this change with the real values (%s) here: %s", values(changed), s.cfg.Link(n))
	case change && changed > 0:
		return fmt.Sprintf("The user sees this change with the real values (%s) here: %s", values(changed), s.cfg.Link(n))
	case shown > 0:
		return fmt.Sprintf("The user sees the %s here: %s", hiddenValues(shown), s.cfg.Link(n))
	case detail:
		return fmt.Sprintf("The user can read the system's full message here: %s", s.cfg.Link(n))
	}
	return ""
}

func values(n int) string {
	if n == 1 {
		return "1 value"
	}
	return fmt.Sprintf("%d values", n)
}

func hiddenValues(n int) string {
	if n == 1 {
		return "1 hidden value"
	}
	return fmt.Sprintf("%d hidden values", n)
}

func aiTool(client string) string {
	if client == "" {
		return activity.ToolName("")
	}
	return client
}

// pagePlaceholder matches text shaped like a placeholder of any kind, such as "[order_number 1]".
var pagePlaceholder = regexp.MustCompile(`\[[\pL_][\pL\pN_]* \d+(?: part \d+)?\]`)

// pagePlaceholders returns what in a page is a placeholder or shaped like one. The text of a
// Markdown link, as in "[Order 5](https://example.org)", is not: the page shows it without brackets.
func pagePlaceholders(text string) []string {
	tokens := masking.Tokens(text)
	for _, at := range pagePlaceholder.FindAllStringIndex(text, -1) {
		if !strings.HasPrefix(text[at[1]:], "(") {
			tokens = append(tokens, text[at[0]:at[1]])
		}
	}
	return tokens
}

// unknownPlaceholders returns those of tokens that this session never gave, each once.
func (s *server) unknownPlaceholders(tokens []string) []string {
	var unknown []string
	seen := map[string]bool{}
	for _, tok := range tokens {
		if _, ok := s.table.Map()[tok]; !ok && !seen[tok] {
			unknown = append(unknown, tok)
			seen[tok] = true
		}
	}
	return unknown
}

// checkPlaceholders refuses the input of a change that holds a placeholder this session never gave.
// Only incentru's own kinds count: other text in square brackets can be part of a note or an article.
func (s *server) checkPlaceholders(input any) map[string]any {
	return s.refuseUnknown(masking.Tokens(compactJSON(input)))
}

// refuseUnknown is the refusal that names the unknown ones of tokens, or nil when there are none.
func (s *server) refuseUnknown(tokens []string) map[string]any {
	for _, tok := range tokens {
		if s.scripts.blocked[tok] {
			return refuse(sessions.WhyPlaceholder, "Not run: "+tok+" belonged to two scripts. Read the script again with tasks and use the new numbers.")
		}
		if masking.ScriptToken(tok) {
			if _, ok := s.table.Map()[tok]; !ok {
				if masking.KindOf(tok) == "password" || masking.KindOf(tok) == "key" || s.scripts.signIn[tok] {
					return refuse(sessions.WhyPlaceholder, "Not run: a password of the script is never filled in. The connection signs in by itself.")
				}
				return refuse(sessions.WhyPlaceholder, "Not run: call tasks with script first. Ask the person for unavailable values. For literal text like [file 1], use words without square brackets.")
			}
		}
	}

	unknown := s.unknownPlaceholders(tokens)
	if len(unknown) == 0 {
		return nil
	}
	return refuse(sessions.WhyPlaceholder, "Not run: these placeholders are not from this session: "+strings.Join(unknown, ", ")+
		". Use only placeholders you received in it, and write a value that arrived in plain text in plain text. "+
		"Nothing was changed.")
}

// showUser keeps a text the AI tool wrote with placeholders for the user to read in the Client
// with the real values, and answers with only the link and the placeholders it does not know.
func (s *server) showUser(args map[string]any) (any, error) {
	text, _ := args["text"].(string)
	title, _ := args["title"].(string)
	if strings.TrimSpace(text) == "" {
		return nil, invalid("show_user needs a text")
	}
	if len(text) > maxShown {
		return nil, invalid("the text is longer than %d bytes", maxShown)
	}
	title = cut(strings.TrimSpace(title), maxTitle, "…")
	tokens := pagePlaceholders(text)
	known := s.table.Subset(tokens)
	unknown := s.unknownPlaceholders(tokens)
	place := s.place("sessions")
	answer := func(n int) map[string]any {
		where := "in the app"
		if place == "" { // the app is on this machine
			where += " (`incentru` opens it)"
		}
		if s.cfg.Link != nil {
			where += ": " + s.cfg.Link(n)
		}
		where += place
		msg := "The user can read this with the real values " + where + ". Give them the link."
		if len(unknown) > 0 {
			msg = "The user can read this " + where + ". Give them the link. " +
				"These are not placeholders from this session, so the user sees them as they are written: " +
				strings.Join(unknown, ", ") + ". If one stands for a value that arrived in plain text, " +
				"show the text again with that value in plain text."
		}
		return textResult(msg, false)
	}
	n, err := s.addLine(reveal.Line{Kind: reveal.KindShown, AITool: aiTool(s.client),
		Tool: toolShow, OK: true, Title: title, Output: text, Values: known}, answer(1), nil, "")
	if err != nil {
		return nil, err
	}
	return answer(n), nil
}

// record tells Config.Activity of a call: whether it worked and how many values its result hid.
func (s *server) record(e activity.Entry, out any, err error) {
	if s.cfg.Activity == nil {
		return
	}
	if m, ok := out.(map[string]any); ok && err == nil {
		e.OK = m["isError"] != true
		e.Refused = m[refusedKey] == true
		e.Carried, _ = m[carriedKey].([]activity.Carry)
		e.Approval, _ = m[approvalKey].(string)
		e.ApprovalID, _ = m[approvalIDKey].(string)
		e.ApprovalBy, _ = m[approvalByKey].(string)
		if c, ok := m["content"].([]map[string]any); ok {
			for _, part := range c {
				text, _ := part["text"].(string)
				countHidden(&e, text)
			}
		}
	}
	s.log(e)
}

// countHidden adds to e what text, sent to the AI tool, stands in for.
func countHidden(e *activity.Entry, text string) {
	e.Hidden += masking.CountHidden(text)
	e.Texts += masking.CountTexts(text)
	e.Summaries += masking.CountSummaries(text)
}

// log gives e, a call that just ended, to Config.Activity.
func (s *server) log(e activity.Entry) {
	if s.cfg.Activity == nil {
		return
	}
	if e.Tool == "" {
		e.Tool = activity.ToolName("")
	}
	_, who := s.rulesNow()
	e.Person, e.Session = who.Person, s.session
	e.Time = time.Now()
	s.cfg.Activity(e)
}

// listConnections lists the connections. Where actions are run through the general tools, it names
// each connection's actions too; otherwise the tool list does.
func (s *server) listConnections(tools []tool) (any, error) {
	type entry struct {
		Name      string `json:"name"`
		Connector string `json:"connector"`
		// About is what the connection's system offers, as its owner described it.
		About string `json:"about,omitempty"`
		// Reads are the actions to call with read_action, and Changes the ones for run_action.
		Reads   []string `json:"reads,omitempty"`
		Changes []string `json:"changes,omitempty"`
		// Own are the actions the user added, which incentru has not checked.
		Own []string `json:"made_by_user_not_checked,omitempty"`
		// AlwaysApprove are the changes that wait for the user's approval whatever the locks say.
		AlwaysApprove []string `json:"always_approve,omitempty"`
		Test          bool     `json:"test,omitempty"`
		Discover      bool     `json:"discover,omitempty"`
		Search        bool     `json:"search,omitempty"`
		// Flows are the connections values read from this one may also be filled in on.
		Flows []flow `json:"flows,omitempty"`
		// OutsideContent says the system holds text people outside the session can write.
		OutsideContent bool `json:"outside_content,omitempty"`
	}
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	set, who := s.rulesNow()
	out := []*entry{}
	for i := range conns {
		conn := &conns[i]
		c, _ := s.cfg.Registry.Get(conn.Connector)
		e := &entry{Name: conn.Name, Connector: conn.Connector, About: conn.Description,
			Test: supports(c, "test"), Discover: supports(c, "discover"), Search: supports(c, "search") && set.Searches(who, conn.ID, time.Now()),
			OutsideContent: outsideContent(conn, c)}
		for _, t := range tools {
			if t.conn == nil || t.conn.Name != conn.Name || t.blocked != "" {
				continue
			}
			switch {
			case t.shown == toolReadAction:
				e.Reads = append(e.Reads, t.action.Key)
			case t.shown == toolRunAction:
				e.Changes = append(e.Changes, t.action.Key)
			}
			if t.action.Own {
				e.Own = append(e.Own, t.action.Key)
			}
			if t.action.AlwaysApprove && !t.readOnly {
				e.AlwaysApprove = append(e.AlwaysApprove, t.action.Key)
			}
		}
		out = append(out, e)
	}
	data, err := s.cfg.Load()
	if err != nil {
		return nil, err
	}
	for _, e := range out {
		e.Flows = slices.DeleteFunc(flows(data, e.Name), func(f flow) bool {
			return !slices.ContainsFunc(out, func(o *entry) bool { return o.Name == f.To })
		})
	}
	res := map[string]any{"connections": out}
	if usual := s.usualJobs(); len(usual) > 0 {
		res["usual_jobs"] = usual
	}
	return textResult(compactJSON(res), false), nil
}

// flow is a connection values may go to, and their kinds.
type flow struct {
	To    string   `json:"to"`
	Kinds []string `json:"kinds"`
}

// flows are the flows from the connection called name.
func flows(data local.Data, name string) []flow {
	var out []flow
	for _, f := range data.NamedFlows() {
		if f.From == name {
			out = append(out, flow{To: f.To, Kinds: f.Kinds})
		}
	}
	return out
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
	return nil, s.unknown("there is no connection %q on this node; call `connections` to see them", name)
}

func (s *server) connectionOp(ctx context.Context, tools []tool, op string, args map[string]any) (any, error) {
	conn, err := s.find(args)
	if err != nil {
		return nil, err
	}
	if set, who := s.rulesNow(); op == toolSearch && !set.Searches(who, conn.ID, time.Now()) {
		return nil, errRuled
	}
	if c, ok := s.cfg.Registry.Get(conn.Connector); ok && op != toolTest && !supports(c, op) {
		return textResult(lookupAdvice(tools, conn.Name, op), true), nil
	}
	pc, err := conn.Proto()
	if err != nil {
		return nil, err
	}
	t := &agentv2.Task{}
	var carried []activity.Carry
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
		revealed, refusal, c, err := s.reveal(conn, query)
		if err != nil {
			return nil, err
		}
		if refusal != nil {
			return refusal, nil
		}
		carried = c
		t.Kind = &agentv2.Task_Search{Search: &agentv2.Search{Connector: conn.Connector, Connection: pc,
			Entity: entity, Query: fmt.Sprint(revealed), Limit: uint32(limit)}}
	}
	v := view{}
	if op == toolSearch {
		v.action, v.input = op, args
	}
	return withCarried(s.run(ctx, conn, t, v), carried), nil
}

// lookupAdvice is the answer to op, `search` or `discover`, on a connection that does not have it. It
// names what the AI tool can call instead: `find`, and the connection's own reads that look things
// up, or the ones that list them when there are none.
func lookupAdvice(tools []tool, connection, op string) string {
	msg := "The connection " + connection + " has no `" + op + "`."
	if listed(tools, toolFind) {
		msg += " Use `find` to look up people and things on every connection."
	}
	general := listed(tools, toolReadAction)
	var lookups, lists []string
	for _, t := range tools {
		if t.conn == nil || t.conn.Name != connection || !t.readOnly || t.blocked != "" {
			continue
		}
		name := "`" + t.shown + "`"
		if general {
			name = "`" + t.action.Key + "`"
		}
		switch verb, _, _ := strings.Cut(t.action.Key, "_"); verb {
		case "find", "search":
			lookups = append(lookups, name)
		case "list":
			lists = append(lists, name)
		}
	}
	if len(lookups) == 0 {
		lookups = lists
	}
	switch {
	case len(lookups) > 0 && general:
		return msg + " To read from this connection, use `read_action` with " + inWords(lookups, "or") + "."
	case len(lookups) > 0:
		return msg + " To read from this connection, use " + inWords(lookups, "or") + "."
	case general:
		return msg + " `connections` lists the actions this connection has."
	}
	return msg
}

// inWords joins names as a sentence does: "a, b or c" when word is "or".
func inWords(names []string, word string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + word + " " + names[len(names)-1]
}

// reveal fills the placeholders in v in for a call to conn. When one would carry a value to a
// connection it did not come from, and no flow allows that, it returns the refusal to answer
// with instead, and the call must not run. carried says, for the activity log, which
// placeholders were filled in (or stopped) with values from other connections.
func (s *server) reveal(conn *local.Connection, v any) (out any, refusal map[string]any, carried []activity.Carry, err error) {
	data, err := s.cfg.Load()
	if err != nil {
		return nil, nil, nil, err
	}
	out, stopped := s.table.RevealFor(v, conn.ID, data.FlowAllowed)
	carried = s.carried(data, conn.ID, v, stopped)
	if len(stopped) == 0 {
		return out, nil, carried, nil
	}
	r := refused(data, conn.Name, stopped)
	if len(carried) > 0 {
		r[carriedKey] = carried
	}
	return nil, r, carried, nil
}

// carried groups the placeholders in v whose values came from connections other than to, by the
// connections they came from, their kind and whether they were stopped. It holds names and
// counts, never a placeholder or a value.
func (s *server) carried(data local.Data, to string, v any, stopped []masking.Stopped) []activity.Carry {
	names := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if i := data.FindID(id); i >= 0 {
				out = append(out, data.Connections[i].Name)
			}
		}
		sort.Strings(out)
		return out
	}
	var groups []activity.Carry
	add := func(from []string, kind string, stop bool) {
		i := slices.IndexFunc(groups, func(g activity.Carry) bool {
			return g.Kind == kind && g.Stopped == stop && slices.Equal(g.From, from)
		})
		if i < 0 {
			groups = append(groups, activity.Carry{From: from, Kind: kind, Stopped: stop})
			i = len(groups) - 1
		}
		groups[i].N++
	}
	stop := map[string]bool{}
	for _, st := range stopped {
		stop[st.Token] = true
		add(names(st.From), st.Kind, true)
	}
	for _, tok := range masking.Tokens(compactJSON(v)) {
		from := s.table.From(tok)
		if stop[tok] || len(from) == 0 || slices.Contains(from, to) {
			continue
		}
		add(names(from), masking.KindOf(tok), false)
	}
	return groups
}

// refused is the answer to a call that would carry values to a connection they did not come
// from. It names the placeholders, the connections and the flow to allow, never a value.
func refused(data local.Data, to string, stopped []masking.Stopped) map[string]any {
	for _, st := range stopped {
		if masking.ScriptToken(st.Token) {
			return refuse(sessions.WhyFlow, "Not run: "+st.Token+" may not be used in "+to+". Script values work only on the connections chosen for the script. Ask the person for this value as a task input.")
		}
	}

	name := func(id string) string {
		if i := data.FindID(id); i >= 0 {
			return data.Connections[i].Name
		}
		return ""
	}
	type group struct {
		from   []string
		kind   string
		tokens []string
	}
	var groups []*group
	for _, st := range stopped {
		var from []string
		for _, id := range st.From {
			if n := name(id); n != "" {
				from = append(from, n)
			}
		}
		sort.Strings(from)
		i := slices.IndexFunc(groups, func(g *group) bool { return g.kind == st.Kind && slices.Equal(g.from, from) })
		if i < 0 {
			groups = append(groups, &group{from: from, kind: st.Kind})
			i = len(groups) - 1
		}
		groups[i].tokens = append(groups[i].tokens, st.Token)
	}
	var b strings.Builder
	b.WriteString("incentru did not run this call.")
	var fixes []string
	for _, g := range groups {
		tokens := strings.Join(g.tokens, ", ")
		if len(g.from) == 0 {
			fmt.Fprintf(&b, " %s did not come from a connection on this machine, so incentru fills it in nowhere.", tokens)
			continue
		}
		from := strings.Join(g.from, " and ")
		if i := slices.IndexFunc(data.Connections, func(c local.Connection) bool { return c.Name == g.from[0] && files.IsConn(c.ID) }); i >= 0 {
			fmt.Fprintf(&b, " %s came from the file %s, and incentru fills in its values on no system by itself.", tokens, from)
			fixes = append(fixes, fmt.Sprintf("To let %s values of the file go to %s, the user runs: incentru files allow %q --to %q --kinds %s",
				g.kind, to, g.from[0], to, g.kind))
			continue
		}
		fmt.Fprintf(&b, " %s came from %s, and incentru fills in values from %s only on %s.", tokens, from, from, from)
		fixes = append(fixes, fmt.Sprintf("To let %s values go from %s to %s, allow that flow in the Client "+
			"(Privacy) or run: incentru connection set %s --allow-flow %s:%s", g.kind, g.from[0], to, g.from[0], to, g.kind))
	}
	for _, f := range fixes {
		b.WriteString(" " + f)
	}
	r := textResult(b.String(), true)
	r[refusedKey], r[whyKey] = true, sessions.WhyFlow
	return r
}

// refusedKey marks a result as a refused call for record; it is removed before the result is sent.
const refusedKey = "incentru/refused"

// carriedKey holds a call's activity.Carry groups for record; it is removed before the result is
// sent.
const carriedKey = "incentru/carried"

// detailKey holds, in the clear, the target's own text about a failed call, for keep; it is
// removed before the result is sent.
const detailKey = "incentru/detail"

// heldBack is what the AI tool reads in place of the target's own text about a failure.
const heldBack = "The system's own message is held back from the AI tool."

func (s *server) invoke(ctx context.Context, t tool, args map[string]any) (any, error) {
	input := map[string]any{}
	if v, ok := args["input"]; ok && v != nil {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, invalid("input must be an object")
		}
		input = m
	}
	if !t.readOnly {
		if answer := s.checkPlaceholders(input); answer != nil {
			return answer, nil
		}
	}
	if err := checkBeside(t, input, args); err != nil {
		return nil, err
	}
	if err := checkInput(t, input); err != nil {
		return nil, err
	}
	var v view
	if t.readOnly {
		var err error
		v, err = s.viewOf(args)
		v.input, v.action = undocumented(input, t.schema), t.action.Key
		if err != nil {
			return nil, err
		}
	}
	dryRun, _ := args["dry_run"].(bool)
	if t.readOnly {
		dryRun = false
	}
	revealed, refusal, carried, err := s.reveal(t.conn, input)
	if err != nil {
		return nil, err
	}
	if refusal != nil {
		return refusal, nil
	}
	raw, err := json.Marshal(revealed)
	if err != nil {
		return nil, err
	}
	pc, err := t.conn.Proto()
	if err != nil {
		return nil, err
	}
	// The user's approval in the Client comes first, then the organisation's in InCentru Cloud.
	// The user's approval is used up only once the organisation's lets the change run. Nothing was
	// sent on a held call, so no value was carried.
	approvalID := ""
	filled, _ := revealed.(map[string]any)
	var needs []rules.Need
	if t.asks {
		needs = append(needs, t.need)
	}
	if (s.mustHold() || t.action.AlwaysApprove || t.asks) && !t.readOnly && !dryRun {
		var answer map[string]any
		// The user sees values the AI tool knows by a placeholder as that placeholder. When the
		// owner keeps no values (no_reveal), nothing is read.
		fill := func(c *approval.Change) {
			c.Title, _ = actionText(t)
			c.Own = t.action.Own
			c.Preview = s.preview(ctx, t, filled, !s.cfg.Locks.NoReveal, s.table.HideKnown)
			c.Why = whyText(args)
		}
		if answer, approvalID = s.hold(t.name, t.conn.Name, t.action.Key, waitsWhy(t.asks, alwaysWaits), needs, input, raw, fill); answer != nil {
			return answer, nil
		}
	}
	orgID := ""
	if t.orgHeld && !t.readOnly && !dryRun {
		var answer map[string]any
		if answer, orgID = s.orgHold(ctx, t, input, filled, raw); answer != nil {
			return answer, nil
		}
	}
	ctx, approvedNow := s.useApproval(ctx, s.callHash(t.name, t.conn.Name, t.action.Key, raw), approvalID)
	if !approvedNow {
		if orgID != "" {
			s.orgOutcome(ctx, orgID, false, "not_run")
		}
		return refuse(sessions.WhyApproval, "Not run: the user's approval in the app was already used or expired; "+
			"call again to ask anew. Nothing was changed."), nil
	}
	res := approved(withCarried(s.run(ctx, t.conn, &agentv2.Task{DryRun: dryRun, Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
		Connector: t.conn.Connector, Action: t.action.Key, InputJson: raw, Connection: pc}}}, v), carried), approvalID)
	if orgID != "" {
		ok := res["isError"] != true
		code := ""
		if !ok {
			code = "failed"
		}
		s.orgOutcome(ctx, orgID, ok, code)
		res = approved(res, orgID)
		res[approvalByKey] = activity.ApprovalByOrg
	}
	return res, nil
}

// checkBeside refuses a change that has a key its input needs beside `input` instead of inside it.
func checkBeside(t tool, input, args map[string]any) error {
	if t.readOnly || !slices.ContainsFunc(t.required, func(k string) bool { return input[k] == nil && args[k] != nil }) {
		return nil
	}
	if len(t.required) == 1 {
		return invalid("%s belongs inside `input`, not beside it", t.required[0])
	}
	return invalid("%s belong inside `input`, not beside it", inWords(t.required, "and"))
}

// checkInput checks input, given to t, before anything is asked or sent.
func checkInput(t tool, input map[string]any) error {
	if t.half != "" {
		switch reads := connector.IsReadOnly(t.c, t.action, input); {
		case t.half == halfRead && !reads && t.peer != "":
			return invalid("%s takes only calls that read; send this one with %s", t.shown, t.peer)
		case t.half == halfRead && !reads:
			return invalid("%s takes only calls that read, and the owner allows only reads on this machine", t.shown)
		case t.half == halfChange && reads:
			return invalid("%s takes only calls that change the target; send this one with %s", t.shown, t.peer)
		}
	}
	if !t.readOnly {
		for _, k := range t.required {
			if input[k] == nil {
				return invalid("the input of %s needs %s", t.action.Key, k)
			}
		}
	}
	return nil
}

// withCarried keeps carried on r for record.
func withCarried(r map[string]any, carried []activity.Carry) map[string]any {
	if len(carried) > 0 {
		r[carriedKey] = carried
	}
	return r
}

// execute runs t on this node.
func (s *server) execute(ctx context.Context, t *agentv2.Task) (r *agentv2.Result, detail string) {
	s.tasks++
	t.TaskId = fmt.Sprintf("mcp-%d", s.tasks)
	return s.cfg.Run(ctx, t)
}

// readFrom is what a call read from conn, before anything is counted.
func (s *server) readFrom(conn *local.Connection) readInfo {
	read := readInfo{conn: conn.Name}
	if c, ok := s.cfg.Registry.Get(conn.Connector); ok {
		read.outside = outsideContent(conn, c)
	}
	return read
}

// run runs t and returns its result as the client may see it, the lists in it as v asks.
func (s *server) run(ctx context.Context, conn *local.Connection, t *agentv2.Task, v view) map[string]any {
	r, detail := s.execute(ctx, t)
	s.sizes.addRead(t, r, detail)
	read := s.readFrom(conn)
	withRead := func(res map[string]any) map[string]any {
		if !t.GetDryRun() {
			res[readKey] = read
		}
		return res
	}
	if ok := r.GetSucceeded(); ok != nil {
		if t.GetDryRun() {
			text, _ := s.maskOutput(conn, ok.GetOutputJson(), outputDryRun)
			return textResult(text, false)
		}
		var empty bool
		v.empty = &empty
		text, rep, err := s.maskView(conn, ok.GetOutputJson(), v)
		if err != nil {
			return textResult(err.Error(), true)
		}
		read.rep = rep
		res := textResult(text, false)
		if empty {
			s.missed(res, conn, v)
		}
		s.hiddenNote(res, conn, v, rep)
		return withRead(res)
	}
	text, held, rep := s.failure(conn, t.GetTaskId(), r, detail)
	read.rep = rep
	res := textResult(text, true)
	switch r.GetFailed().GetError().GetCode() {
	case agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT:
		s.missed(res, conn, v)
	case agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY:
		res[whyKey] = sessions.WhyLock
	}
	if held {
		res[detailKey] = detail
	}
	return withRead(res)
}

// failure is what the AI tool reads of r, task id's result on conn when it did not succeed, with
// detail the target's own text about it. held says that the text leaves detail out.
func (s *server) failure(conn *local.Connection, id string, r *agentv2.Result, detail string) (text string, held bool, rep masking.Report) {
	f := r.GetFailed()
	if f == nil {
		return "the task gave no result", false, rep
	}
	msg := f.GetError().GetMessage()
	if msg == "" {
		msg = "the task failed"
	}
	s.cfg.Log.Warn("an MCP call failed", "task", id, "connection", conn.Name)
	msg, removed := masking.CleanText(msg)
	rep.Removed += removed
	text = s.table.HideKnown(msg)
	whole := false
	if detail != "" {
		shown, w, r := s.maskDetail(conn, detail)
		text += "\n" + shown
		whole = w
		addReport(&rep, r)
	}
	if out := f.GetOutputJson(); len(out) > 0 {
		shown, r := s.maskOutput(conn, out, outputDetail)
		text += "\n" + shown
		addReport(&rep, r)
	}
	return text, detail != "" && !whole, rep
}

// fieldCounts is what rep counts of each field, by name, at most reveal.MaxFields of them.
func fieldCounts(rep masking.Report) []reveal.FieldCount {
	names := make([]string, 0, len(rep.Fields))
	for name := range rep.Fields {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > reveal.MaxFields {
		names = names[:reveal.MaxFields]
	}
	out := make([]reveal.FieldCount, 0, len(names))
	for _, name := range names {
		ft := rep.Fields[name]
		out = append(out, reveal.FieldCount{Field: name, Shown: ft.Shown, Hidden: ft.Hidden,
			LeftOut: ft.LeftOut, NamesHidden: ft.NamesHidden, Summarised: ft.Summarised,
			HeldWhole: ft.HeldWhole, Looks: ft.Looks})
	}
	return out
}

// addReport adds what r counts to sum.
func addReport(sum *masking.Report, r masking.Report) {
	sum.Add(r)
}

// maskDetail is what the AI tool reads of the target's own text about a failure: a JSON object or
// list masked like an output, the text as it is when values go out in the clear, and otherwise a
// fixed sentence, since free text can hold any value the target holds. whole reports that the AI
// tool read the text as it is. rep says what masking sent of the target's free text; text
// read as it is counts as one text sent as written, without its invisible characters.
func (s *server) maskDetail(conn *local.Connection, detail string) (shown string, whole bool, rep masking.Report) {
	if t := strings.TrimSpace(detail); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		var v any
		if json.Unmarshal([]byte(t), &v) == nil {
			shown, rep := s.maskOutput(conn, []byte(t), outputDetail)
			return "The system answered (masked): " + shown, false, rep
		}
	}
	if s.cfg.Masking.Clear() {
		clean, removed := masking.CleanText(detail)
		rep.Removed = removed
		if strings.TrimSpace(clean) != "" {
			rep.Written = 1
		}
		return masking.HideSecrets(s.table.HideKnown(clean)), true, rep
	}
	return heldBack, false, rep
}

type outputKind int

const (
	outputDetail outputKind = iota // inputs, diagnostics and data omitted from the answer
	outputDryRun
	outputRecords // records sent to the client after masking
)

// maskOutput is mask for a task's output. The report of a dry run names the call's connector and
// action, which identify nobody: they are sent as they are. Hidden, they would become values the
// chat hides, and be hidden again wherever a later answer names them. Free text sent as written
// comes in its data block ({"untrusted_text": ...}); the report says what was sent of free text.
func (s *server) maskOutput(conn *local.Connection, raw []byte, kind outputKind) (string, masking.Report) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "{}", masking.Report{}
	}
	v, err := decode(raw)
	if err != nil {
		return unreadable, masking.Report{}
	}
	named := map[string]any{}
	if kind == outputDryRun {
		out, _ := v.(map[string]any)
		would, _ := out["would_invoke"].(map[string]any)
		for _, k := range []string{"connector", "action"} {
			if name, ok := would[k].(string); ok {
				named[k] = name
				delete(would, k)
			}
		}
	}
	masked, rep := masking.MaskReport(v, s.table, s.masking(), conn.ID, "", s.cfg.Rows)
	if len(named) > 0 {
		out, _ := masked.(map[string]any)
		if would, ok := out["would_invoke"].(map[string]any); ok {
			maps.Copy(would, named)
		}
	}
	if kind == outputRecords {
		s.rememberIDs(conn.ID, masked)
	}
	return compactJSON(masked), rep
}

// unreadable is what the AI tool reads of an output that is not JSON.
const unreadable = "the result could not be read"

// decode reads raw, keeping its numbers as they are written.
func decode(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	return v, err
}

// masking are the settings for masking one answer.
func (s *server) masking() masking.Settings {
	s.catchUp()
	ms := s.cfg.Masking
	ms.Summarizer = localmodel.ForAnswer(ms.Summarizer)
	ms.MarkText = true
	return ms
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
