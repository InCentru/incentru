// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package client is the InCentru Client: an optional local dashboard, served on 127.0.0.1 only,
// to set up a node's connections and masking, the MCP configuration for AI tools, and joining an
// organisation. It is not a control plane. It shows real data only to the person at this machine,
// and only what AI tools worked on as placeholders: their sessions, with the values filled in.
// It runs for one user, started by `incentru`, `incentru client` or that user's service manager;
// `incentru up` never starts it.
package client

import (
	"context"
	"fmt"
	"time"

	"github.com/InCentru/incentru/internal/activity"
)

// Ops are what the Client can do on the node. Every call reads the node's state afresh.
type Ops interface {
	Overview(ctx context.Context) (Overview, error)
	Connectors(ctx context.Context) ([]ConnectorInfo, error)
	Connections(ctx context.Context) ([]ConnectionView, error)
	SaveConnection(ctx context.Context, edit ConnectionEdit) (ConnectionView, error)
	RemoveConnection(ctx context.Context, name string) error
	TestConnection(ctx context.Context, name string) (TestResult, error)
	// Connection is one connection in full: its fields, its actions and its last test.
	Connection(ctx context.Context, name string) (ConnectionDetail, error)
	// TestDraft tests a connection that is not saved, and saves nothing.
	TestDraft(ctx context.Context, edit ConnectionEdit) (TestResult, error)
	// MaskingPreview masks ExampleRecord with the edit's settings, and saves nothing.
	MaskingPreview(ctx context.Context, edit MaskingEdit) (Preview, error)
	// Activity is what AI tools asked of this machine today.
	Activity(ctx context.Context) (ActivityView, error)
	Masking(ctx context.Context) (MaskingView, error)
	SetMasking(ctx context.Context, edit MaskingEdit) (MaskingView, error)
	MCPConfig(ctx context.Context) (MCPConfig, error)
	Join(ctx context.Context, setupKey, name string) (JoinResult, error)
	// Recover hands the recovery kit to the running node, which restores the org key from it,
	// and returns the key id. The kit is never stored; the caller wipes it.
	Recover(ctx context.Context, kit []byte) (string, error)
	// ChooseImports records the owner's choice, per connection, to bring it into the node's
	// organisation; `up` sends the chosen ones.
	ChooseImports(ctx context.Context, choices []ImportChoice) ([]ConnectionView, error)
	// Sessions lists the AI sessions kept for reading with the real values, and the keep time.
	Sessions(ctx context.Context) (SessionsView, error)
	// Session is one AI session's calls with the real values filled in. Each call is recorded
	// in the activity log as a reveal, with the number of values shown.
	Session(ctx context.Context, id string) (SessionDetail, error)
	// RevealText fills a text from the AI tool in with a session's values, and records that in
	// the activity log.
	RevealText(ctx context.Context, id, text string) (RevealedText, error)
	// ClearSessions deletes one kept session, or all of them when id is "".
	ClearSessions(ctx context.Context, id string) error
	// SetReveal sets how many hours AI sessions are kept; 0 keeps none and deletes what is kept.
	SetReveal(ctx context.Context, keepHours int) (SessionsView, error)

	// Demo is the sample systems: whether they run, where, and the last requests they received.
	Demo(ctx context.Context) (DemoView, error)
	// StartDemo starts the sample systems and points the demo connections at them; they run
	// while the Client runs, and again each time it starts, until StopDemo.
	StartDemo(ctx context.Context) (DemoView, error)
	// StopDemo stops the sample systems; the demo connections stay.
	StopDemo(ctx context.Context) (DemoView, error)
	// RemoveDemo stops the sample systems and removes the demo connections.
	RemoveDemo(ctx context.Context) (DemoView, error)

	// SetUpTool adds incentru to an AI tool, for every project or for one, and the guide to the
	// tool's rules file when asked; or only the guide.
	SetUpTool(ctx context.Context, setup ToolSetup) (ToolSetupResult, error)
}

// ToolSetup is what to set up for one AI tool. Project is an absolute path to a project's
// directory, or "" for every project. Rules adds the guide to the tool's rules file too;
// RulesOnly adds only the guide.
type ToolSetup struct {
	ID        string `json:"id"`
	Project   string `json:"project,omitempty"`
	Rules     bool   `json:"rules"`
	RulesOnly bool   `json:"rules_only"`
}

// ToolSetupResult is what setting up an AI tool did: the files written, the command run, and
// what to tell the user.
type ToolSetupResult struct {
	Files    []string `json:"files"`
	Ran      string   `json:"ran,omitempty"`
	Messages []string `json:"messages"`
}

// DemoView is the sample systems of the demo. Lines are the requests they received, oldest
// first: what each system really receives, which the model never sees.
type DemoView struct {
	Running          bool       `json:"running"`
	DirectoryAddress string     `json:"directory_address,omitempty"`
	APIAddress       string     `json:"api_address,omitempty"`
	DirectoryName    string     `json:"directory_name"`
	APIName          string     `json:"api_name"`
	Connections      bool       `json:"connections"`
	Problem          string     `json:"problem,omitempty"`
	Lines            []DemoLine `json:"lines"`
}

// DemoLine is one request a sample system received.
type DemoLine struct {
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}

// SessionsView is the AI sessions screen: what is kept and for how long. Locked is set when the
// owner of the machine switched reveals off, and then nothing else is.
type SessionsView struct {
	Locked    bool             `json:"locked"`
	KeepHours int              `json:"keep_hours"`
	Sessions  []SessionSummary `json:"sessions"`
}

// SessionSummary is one kept AI session.
type SessionSummary struct {
	ID      string    `json:"id"`
	AITool  string    `json:"ai_tool"`
	Started time.Time `json:"started"`
	Last    time.Time `json:"last"`
	Calls   int       `json:"calls"`
}

// SessionDetail is one AI session with the real values filled in.
type SessionDetail struct {
	SessionSummary
	// Values is how many distinct values the calls show.
	Values int            `json:"values"`
	Lines  []RevealedCall `json:"lines"`
}

// RevealedCall is a call, or a text the AI tool asked to show, with the real values filled in.
type RevealedCall struct {
	N          int       `json:"n"`
	Time       time.Time `json:"time"`
	Kind       string    `json:"kind"`
	Tool       string    `json:"tool"`
	Connection string    `json:"connection,omitempty"`
	Action     string    `json:"action,omitempty"`
	Change     bool      `json:"change"`
	DryRun     bool      `json:"dry_run"`
	OK         bool      `json:"ok"`
	Title      string    `json:"title,omitempty"`
	Input      string    `json:"input,omitempty"`
	Output     string    `json:"output,omitempty"`
}

// RevealedText is a text from the AI tool with a session's values filled in.
type RevealedText struct {
	Text    string   `json:"text"`
	Filled  int      `json:"filled"`
	Unknown []string `json:"unknown"`
}

// Overview is the node at a glance.
type Overview struct {
	Version      string `json:"version"`
	StateDir     string `json:"state_dir"`
	Enrolled     bool   `json:"enrolled"`
	OrgID        string `json:"org_id,omitempty"`
	AgentID      string `json:"agent_id,omitempty"`
	AgentName    string `json:"agent_name,omitempty"`
	ControlPlane string `json:"control_plane,omitempty"`
	Connections  int    `json:"connections"`
	Masking      string `json:"masking"`
	MaskingFloor string `json:"masking_floor,omitempty"`
	Locks        string `json:"locks"`
	// ImportDefault is whether the import prompt preselects connections, from the setup key.
	ImportDefault bool `json:"import_default"`
	// ImportsUndecided counts the local connections the owner has not chosen about yet.
	ImportsUndecided int `json:"imports_undecided"`
	// ImportBlocked says why this node cannot import, or is "".
	ImportBlocked string `json:"import_blocked,omitempty"`
	// MaskingChosen says the masking was saved here, rather than left at its default.
	MaskingChosen bool `json:"masking_chosen"`
	// Chip says in a few words how this machine runs: on its own, or as a node of a control plane.
	Chip string `json:"chip"`
}

// Field is a connection field a connector reads.
type Field struct {
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
}

// ConnectorInfo is a connector this node may use.
type ConnectorInfo struct {
	Key     string  `json:"key"`
	Version string  `json:"version"`
	Fields  []Field `json:"fields"`
}

// ConnectionView is a local connection; a secret field's value is "(secret)".
type ConnectionView struct {
	Name      string         `json:"name"`
	Connector string         `json:"connector"`
	ID        string         `json:"id"`
	Config    map[string]any `json:"config"`
	Created   time.Time      `json:"created"`
	Updated   time.Time      `json:"updated"`
	// Import is where the connection stands with the organisation (local.ImportStatus), or ""
	// when the node is not enrolled.
	Import        string `json:"import,omitempty"`
	ImportedAs    string `json:"imported_as,omitempty"`
	ImportProblem string `json:"import_problem,omitempty"`
	Personal      bool   `json:"personal,omitempty"`
}

// ImportChoice is the owner's choice for one connection.
type ImportChoice struct {
	Name     string `json:"name"`
	Import   bool   `json:"import"`
	Personal bool   `json:"personal"`
}

// ConnectionEdit adds a connection (New) or changes one. A plain value is a string or a JSON
// value; secrets are sealed on the node; Unset removes fields.
type ConnectionEdit struct {
	Name      string            `json:"name"`
	Connector string            `json:"connector,omitempty"`
	New       bool              `json:"new,omitempty"`
	Set       map[string]any    `json:"set,omitempty"`
	Secrets   map[string]string `json:"secrets,omitempty"`
	Unset     []string          `json:"unset,omitempty"`
}

// TestResult is the outcome of a connection's test. It carries counts from the target's
// description, never records or values.
type TestResult struct {
	Works   bool      `json:"works"`
	Message string    `json:"message,omitempty"`
	Counts  []Count   `json:"counts"`
	Tested  time.Time `json:"tested"`
}

// Count is a number of things a test found, such as "entities 3".
type Count struct {
	Label string `json:"label"`
	N     int    `json:"n"`
}

// FieldState is a connection field and whether it holds a value. A secret's value never leaves
// the node.
type FieldState struct {
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
	Set    bool   `json:"set"`
}

// ActionView is an action a connection offers: a read, or a change that asks first. Locked says
// the owner's read-only lock keeps a change out.
type ActionView struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Locked bool   `json:"locked,omitempty"`
}

// ConnectionDetail is one connection in full.
type ConnectionDetail struct {
	ConnectionView
	Fields   []FieldState `json:"fields"`
	Actions  []ActionView `json:"actions"`
	LastTest *TestResult  `json:"last_test,omitempty"`
}

// Preview is ExampleRecord and what the model would see of it.
type Preview struct {
	Example map[string]any `json:"example"`
	Masked  map[string]any `json:"masked"`
	// Texts are the example's free-text fields, each with what the model would see under each
	// rule a free text can have.
	Texts []TextChoice `json:"texts"`
}

// TextChoice is one free-text field of the preview: the rule in force on it and what the model
// would see under standin, record and real. A choice the floor forbids is nil.
type TextChoice struct {
	Field   string         `json:"field"`
	InForce string         `json:"in_force"`
	Choices map[string]any `json:"choices"`
}

// ExampleText is the free-text field of ExampleRecord.
const ExampleText = "notes"

// ExampleRecord is an invented record the masking preview runs on, so that no real value is
// ever shown.
func ExampleRecord() map[string]any {
	return map[string]any{
		"name":        "Ada Example",
		"email":       "ada@example.org",
		"phone":       "+1 555 0100",
		"department":  "Finance",
		"title":       "Analyst",
		"employee_id": "E-1042",
		"company":     "Example Org",
		"password":    "example-password",
		ExampleText: "Ada Example asked for access to the Finance reports. Call Ada on +1 555 0100. " +
			"Sam Doe approved it.",
	}
}

// ActivityView is today's activity and where the log is.
type ActivityView struct {
	Today   activity.Summary `json:"today"`
	LogPath string           `json:"log_path"`
}

// Exception is a masking rule for one field, on one connection or (Connection empty) on all.
type Exception struct {
	Field      string `json:"field"`
	Rule       string `json:"rule"`
	Connection string `json:"connection,omitempty"`
}

// MaskingView is the node's own masking settings and the owner's floor.
type MaskingView struct {
	Level      string      `json:"level"`
	Plain      []string    `json:"plain"`
	Exceptions []Exception `json:"exceptions"`
	Floor      string      `json:"floor,omitempty"`
	// Enrolled says the control plane's masking takes the place of these while the node runs.
	Enrolled bool `json:"enrolled"`
	// Flows are the flows between connections, every kind listed; Kinds are the kinds a flow may
	// name.
	Flows []Flow   `json:"flows"`
	Kinds []string `json:"kinds"`
}

// MaskingEdit replaces the node's masking settings.
type MaskingEdit struct {
	Level      string      `json:"level"`
	Plain      []string    `json:"plain"`
	Exceptions []Exception `json:"exceptions"`
	// Flows, when given, replace every flow between connections.
	Flows *[]Flow `json:"flows,omitempty"`
}

// Flow lets values of Kinds read from the connection called From be filled in on the one called
// To. No kinds means every kind.
type Flow struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Kinds []string `json:"kinds"`
}

// MCPConfig is how to add this node to each AI tool, side by side, and the guide for a tool's
// rules file.
type MCPConfig struct {
	Tools        []AITool `json:"tools"`
	Instructions string   `json:"instructions"`
}

// AITool is one AI tool: what to do, the file it reads, what to paste there, and the command
// that adds it, when the tool has one.
type AITool struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	How     string `json:"how"`
	File    string `json:"file,omitempty"`
	Snippet string `json:"snippet"`
	Command string `json:"command,omitempty"`
	// CanWrite says the Client can add incentru for every project, by writing File or running
	// Command.
	CanWrite bool `json:"can_write"`
	// ProjectFile is the file in a project's directory that gives that project incentru, or "".
	ProjectFile string `json:"project_file,omitempty"`
	// RulesFile is the rules file the tool reads in every project, or ""; ProjectRules is the
	// one it reads in a project's directory.
	RulesFile    string `json:"rules_file,omitempty"`
	ProjectRules string `json:"project_rules"`
}

// JoinResult is a node enrolled in an organisation.
type JoinResult struct {
	AgentID      string `json:"agent_id"`
	OrgID        string `json:"org_id"`
	ControlPlane string `json:"control_plane"`
	AdminsCode   string `json:"admins_code,omitempty"`
	Next         string `json:"next"`
}

// Problem is a failure to show the user as it is, with its HTTP status: 400 for bad input, 403
// for what the owner's locks forbid, 404 for no such connection, 409 for a conflict.
type Problem struct {
	Status  int
	Message string
}

func (p *Problem) Error() string { return p.Message }

// Problemf makes a Problem.
func Problemf(status int, format string, a ...any) *Problem {
	return &Problem{Status: status, Message: fmt.Sprintf(format, a...)}
}
