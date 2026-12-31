// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/contract"
)

// TableOps gives a task's tables their rows, and leaves things out of a checked task.
type TableOps interface {
	// ReadTable reads the rows a person gives for a table, or the lists a system gives. The rows stay
	// in memory for half an hour and are never written down.
	ReadTable(ctx context.Context, file TableFile) (TableDraft, error)
	// LeaveOut leaves things out of a plan, or takes them back, and gives the plan again.
	LeaveOut(ctx context.Context, what TaskLeaveOut) (TaskPlan, error)
	// TaskBrake is when the task stops because it would change too much.
	TaskBrake(ctx context.Context, id string) (TaskBrake, error)
}

// TaskTable is a table of a task. Given says the person gives its rows each time; otherwise From says
// where it is read.
type TaskTable struct {
	Key     string            `json:"key"`
	Label   string            `json:"label"`
	Given   bool              `json:"given"`
	From    string            `json:"from,omitempty"`
	Columns []TaskTableColumn `json:"columns"`
}

// TaskTableColumn is a column of a table. Type is one of contract.OwnColumnTypes.
type TaskTableColumn struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
}

// TableFile is what to read for a table: a spreadsheet as base64 in Data, with its Name, or rows a person
// pasted in Text. With System it is an action there that only reads, and its input.
type TableFile struct {
	Task  string `json:"task,omitempty"`
	Table string `json:"table,omitempty"`
	Name  string `json:"name,omitempty"`
	Data  string `json:"data,omitempty"`
	Text  string `json:"text,omitempty"`
	Sheet string `json:"sheet,omitempty"`

	System string         `json:"system,omitempty"`
	Action string         `json:"action,omitempty"`
	Input  map[string]any `json:"input,omitempty"`
}

// TableDraft is what was read. Match is, for each column, the key of the table's column it is, or "";
// Alone is the key of the only column, when the rows have no names. For a system Lists has the lists
// it gave, and the rest is empty.
type TableDraft struct {
	Draft   string            `json:"draft,omitempty"`
	Sheets  []string          `json:"sheets,omitempty"`
	Sheet   string            `json:"sheet,omitempty"`
	Columns []string          `json:"columns"`
	First   [][]string        `json:"first"`
	Count   int               `json:"count"`
	Match   map[string]string `json:"match"`
	Alone   string            `json:"alone,omitempty"`
	Lists   []TableSource     `json:"lists,omitempty"`
}

// TableSource is a list a system gave: where it stands, what its things have, the first ones, how many
// came, and whether there are more.
type TableSource struct {
	List    string     `json:"list"`
	Columns []string   `json:"columns"`
	First   [][]string `json:"first"`
	Count   int        `json:"count"`
	More    bool       `json:"more,omitempty"`
}

// TaskLeaveOut leaves the things with these numbers out of a list of a plan, or takes them back when Out is
// false. Without numbers it is about all of them.
type TaskLeaveOut struct {
	Plan   string `json:"plan"`
	List   string `json:"list"`
	Things []int  `json:"things"`
	Out    bool   `json:"out"`
}

// TaskBrake is when a task stops before it changes anything. TakesAway are the kinds of changes it makes
// that take something away, Rules what the task says itself, and Suggested what its last runs suggest.
type TaskBrake struct {
	TakesAway []string           `json:"takes_away"`
	Rules     []BrakeRule        `json:"rules"`
	Suggested []contract.OwnStop `json:"suggested"`
	Runs      []BrakeRun         `json:"runs"`
	// AsksModel says what the task changes depends on what a model answers.
	AsksModel bool `json:"asks_model,omitempty"`
}

// BrakeRule is a rule with its words.
type BrakeRule struct {
	contract.OwnStop
	Words string `json:"words"`
}

// BrakeRun is how much one run was to change. Released says it was over the rules and a person let it go
// on.
type BrakeRun struct {
	At        time.Time `json:"at"`
	Made      int       `json:"made"`
	Changed   int       `json:"changed"`
	TurnedOff int       `json:"turned_off"`
	Removed   int       `json:"removed"`
	Read      int       `json:"read"`
	Released  bool      `json:"released,omitempty"`
	// Picked says a person chose some of its things, so it says little about a usual run.
	Picked bool `json:"picked,omitempty"`
	// Stopped is why it stopped before it changed anything, when it did.
	Stopped *BrakeOver `json:"stopped,omitempty"`
}

// BrakeOver is the rule a run or a plan was over: N things of the rule's kind.
type BrakeOver struct {
	contract.OwnStop
	N int `json:"n"`
}

func (s *Server) tableRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/tables/read", func(w http.ResponseWriter, r *http.Request) {
		var in TableFile
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (TableDraft, error) { return s.ops.ReadTable(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/tasks/leave-out", func(w http.ResponseWriter, r *http.Request) {
		var in TaskLeaveOut
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (TaskPlan, error) { return s.ops.LeaveOut(r.Context(), in) }))
	})
	mux.HandleFunc("GET /api/tasks/{id}/brake", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskBrake, error) { return s.ops.TaskBrake(r.Context(), r.PathValue("id")) }))
	})
}
