// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"strconv"
)

// ThingsPage is how many things of a list one answer has.
const ThingsPage = 200

// ThingOps are the calls about a task that runs several steps for each thing in a list.
type ThingOps interface {
	// TaskCheck waits a moment for a check that takes long, and gives its plan once it is there.
	TaskCheck(ctx context.Context, key string) (TaskPlan, error)
	// ListThings are the things of the list with the id, those to look at first. With approval set,
	// they are those the waiting change with that id is about.
	ListThings(ctx context.Context, approval, id string, q ThingQuery) (ThingsView, error)
	// ListThing is one thing with its steps.
	ListThing(ctx context.Context, approval, id string, n int) (ThingDetail, error)
	// ThingsResult is a spreadsheet of what happened to each thing.
	ThingsResult(ctx context.Context, id, format string) (CopyFile, error)
	// StopTaskRun stops a run after the things in hand; GoOnTaskRun goes on with the others.
	StopTaskRun(ctx context.Context, id string) (TaskRun, error)
	GoOnTaskRun(ctx context.Context, id string) (TaskRun, error)
	// UndoThings starts to take back what a run did, and does not wait for it.
	UndoThings(ctx context.Context, id string, what UndoThings) (TaskRun, error)
}

// TaskChecking is how far a check is.
type TaskChecking struct {
	Key     string `json:"key"`
	Checked int    `json:"checked"`
	Of      int    `json:"of"`
}

// ThingsSum is a list a task goes through: how many things it has and how many are in each state.
type ThingsSum struct {
	ID     string       `json:"id"`
	Of     int          `json:"of"`
	Counts []ThingCount `json:"counts"`
	// Systems are those with a change.
	Systems []string `json:"systems,omitempty"`
	// Undo says whether the changes can be undone: "yes", "part", "no", or "" when there are none.
	Undo string `json:"undo,omitempty"`
	// LeftOut is how many of them the person left out after the check.
	LeftOut int `json:"left_out,omitempty"`
}

// ThingCount is how many things are in a state, with its words.
type ThingCount struct {
	State string `json:"state"`
	Words string `json:"words"`
	N     int    `json:"n"`
}

// ThingQuery picks things of a list.
type ThingQuery struct {
	State, Search string
	// Page counts from 0.
	Page int
}

// ThingsView is a page of the things of a list. Found is how many the query finds.
type ThingsView struct {
	Things []Thing `json:"things"`
	Found  int     `json:"found"`
	Page   int     `json:"page"`
	Size   int     `json:"size"`
}

// Thing is one thing of a list.
type Thing struct {
	N       int    `json:"n"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Words   string `json:"words"`
	Problem string `json:"problem,omitempty"`
	// Detail is the technical text behind Problem, or "".
	Detail  string `json:"detail,omitempty"`
	CanUndo bool   `json:"can_undo,omitempty"`
	// Out says the person left it out after the check.
	Out bool `json:"out,omitempty"`
}

// ThingDetail is a thing with the steps that run for it.
type ThingDetail struct {
	Systems []TaskSystemView `json:"systems"`
	Cut     []string         `json:"cut,omitempty"`
}

// UndoThings says what to take back of a run that goes through lists. Of is "all" for everything
// it changed, or the key of the step with the list; Outcome is only the things that ended so, and
// Things only those with these numbers.
type UndoThings struct {
	Of      string `json:"of"`
	Outcome string `json:"outcome"`
	Things  []int  `json:"things"`
}

func (s *Server) thingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/checks/{key}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskPlan, error) { return s.ops.TaskCheck(r.Context(), r.PathValue("key")) }))
	})
	things := func(w http.ResponseWriter, r *http.Request, approval, id string) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		answer(w, s, call(func() (ThingsView, error) {
			return s.ops.ListThings(r.Context(), approval, id, ThingQuery{State: q.Get("outcome"), Search: q.Get("search"), Page: max(0, page)})
		}))
	}
	thing := func(w http.ResponseWriter, r *http.Request, approval, id string) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 1 {
			fail(w, http.StatusNotFound, "There is no such row.")
			return
		}
		answer(w, s, call(func() (ThingDetail, error) { return s.ops.ListThing(r.Context(), approval, id, n) }))
	}
	mux.HandleFunc("GET /api/run-things/{id}", func(w http.ResponseWriter, r *http.Request) { things(w, r, "", r.PathValue("id")) })
	mux.HandleFunc("GET /api/run-things/{id}/{n}", func(w http.ResponseWriter, r *http.Request) { thing(w, r, "", r.PathValue("id")) })
	// The same for the list of a change that waits, for a session that may only approve.
	mux.HandleFunc("GET /api/approvals/{id}/things/{list}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := approvalID(w, r); ok {
			things(w, r, id, r.PathValue("list"))
		}
	})
	mux.HandleFunc("GET /api/approvals/{id}/things/{list}/{n}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := approvalID(w, r); ok {
			thing(w, r, id, r.PathValue("list"))
		}
	})
	mux.HandleFunc("POST /api/run-things/{id}/result", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Format string `json:"format"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (CopyFile, error) { return s.ops.ThingsResult(r.Context(), r.PathValue("id"), in.Format) }))
	})
	mux.HandleFunc("POST /api/runs/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskRun, error) { return s.ops.StopTaskRun(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/runs/{id}/go-on", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskRun, error) { return s.ops.GoOnTaskRun(r.Context(), r.PathValue("id")) }))
	})
}
