// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/contract"
)

// TaskListOps are the list of what runs, and the check of what a routine would do.
type TaskListOps interface {
	// TaskList is every routine, and every task without one that a person made or that has run. What
	// waits for a person comes first.
	TaskList(ctx context.Context) ([]TaskRow, error)
	// CheckRoutine works out what the routine's task would change now, and changes nothing.
	CheckRoutine(ctx context.Context, id string) (TaskPlan, error)
}

// TaskRow is a line of the list: a routine, or a task that no routine starts.
type TaskRow struct {
	ID string `json:"id"`
	// Task and Routine are the ids of the task and of the routine; a routine can have no task.
	Task    string `json:"task,omitempty"`
	Routine string `json:"routine,omitempty"`
	Name    string `json:"name"`
	// Script is the file name of the script the task was made from, and Own says a person made the task.
	Script string `json:"script,omitempty"`
	Own    bool   `json:"own,omitempty"`
	Steps  int    `json:"steps"`
	// Starts is schedule, change, found or person, and When says it in words.
	Starts string    `json:"starts"`
	When   string    `json:"when"`
	Next   time.Time `json:"next,omitzero"`
	On     bool      `json:"on"`
	// Problem is why it cannot run.
	Problem string `json:"problem,omitempty"`
	// Runs are its last runs, the oldest first.
	Runs []TaskRowRun `json:"runs"`
	Last *TaskRowLast `json:"last,omitempty"`
	// Approval is the change that waits for a person's OK, and Stopped says why when the task stopped by
	// itself.
	Approval string          `json:"approval,omitempty"`
	Stopped  *TaskRowStopped `json:"stopped,omitempty"`
}

// TaskRowRun is one run: N is how much it changed or, without a task, how much it found. State is empty,
// "stopped" or "failed". Run and RoutineRun are there when the person may open them.
type TaskRowRun struct {
	At         time.Time `json:"at"`
	N          int       `json:"n"`
	State      string    `json:"state,omitempty"`
	Run        string    `json:"run,omitempty"`
	RoutineRun string    `json:"routine_run,omitempty"`
}

// TaskRowLast says what the last run did.
type TaskRowLast struct {
	At         time.Time `json:"at"`
	Words      string    `json:"words"`
	State      string    `json:"state,omitempty"`
	Run        string    `json:"run,omitempty"`
	RoutineRun string    `json:"routine_run,omitempty"`
}

// TaskRowStopped is what a stopped run would have changed: N things of the rule's kind. Most is the most
// in the Runs before it.
type TaskRowStopped struct {
	contract.OwnStop
	N    int `json:"n"`
	Most int `json:"most"`
	Runs int `json:"runs"`
}

func (s *Server) taskListRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/task-list", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]TaskRow, error) { return s.ops.TaskList(r.Context()) }))
	})
	mux.HandleFunc("POST /api/routines/{id}/check", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskPlan, error) { return s.ops.CheckRoutine(r.Context(), r.PathValue("id")) }))
	})
}
