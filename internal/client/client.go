// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package client is the InCentru Client: an optional local dashboard, served on 127.0.0.1 only,
// to set up a node's connections and masking, the MCP configuration for AI tools, and joining an
// organisation. It is not a data viewer and not a control plane. Nothing starts it but
// `incentru client`, so a server never runs it.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Ops are what the Client can do on the node. Every call reads the node's state afresh.
type Ops interface {
	Overview(ctx context.Context) (Overview, error)
	Connectors(ctx context.Context) ([]ConnectorInfo, error)
	Connections(ctx context.Context) ([]ConnectionView, error)
	SaveConnection(ctx context.Context, edit ConnectionEdit) (ConnectionView, error)
	RemoveConnection(ctx context.Context, name string) error
	TestConnection(ctx context.Context, name string) (TestResult, error)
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

// TestResult is the outcome of a connection's test.
type TestResult struct {
	Works   bool            `json:"works"`
	Message string          `json:"message,omitempty"`
	Output  json.RawMessage `json:"output,omitempty"`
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
}

// MaskingEdit replaces the node's masking settings.
type MaskingEdit struct {
	Level      string      `json:"level"`
	Plain      []string    `json:"plain"`
	Exceptions []Exception `json:"exceptions"`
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
