// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/internal/approval"
)

// maxListBody is the largest request that carries a spreadsheet: 10 MB, written as base64.
const maxListBody = 14 << 20

// ListOps are what the Client asks of a task run for every row of a spreadsheet.
type ListOps interface {
	// ReadList reads a spreadsheet for a task and guesses what its columns fill in. The file is
	// not kept.
	ReadList(ctx context.Context, file ListFile) (ListDraft, error)
	// CheckList works out every row in the background. Nothing changes.
	CheckList(ctx context.Context, req ListRequest) (ListView, error)
	List(ctx context.Context, id string) (ListView, error)
	// RunList runs the rows that are ready, without those with the numbers in without.
	RunList(ctx context.Context, id string, without []int) (ListView, error)
	// StopList stops a list being checked, run or undone after the rows in hand.
	StopList(ctx context.Context, id string) (ListView, error)
	// UndoList takes back what the rows changed: all of them, or those with the numbers in rows.
	UndoList(ctx context.Context, id string, rows []int) (ListView, error)
	// ListResult is the spreadsheet with what happened to each row, and with the passwords
	// incentru made, which only the first result has.
	ListResult(ctx context.Context, id, format string) (CopyFile, error)
}

// ListFile is a spreadsheet for a task: the bytes of a file as base64, or pasted rows.
type ListFile struct {
	Task string `json:"task"`
	Name string `json:"name,omitempty"`
	Data string `json:"data,omitempty"`
	Text string `json:"text,omitempty"`
	// Sheet is the sheet to read, or "" for the first with rows.
	Sheet string `json:"sheet,omitempty"`
}

// ListDraft is a spreadsheet as it was read.
type ListDraft struct {
	Draft   string     `json:"draft"`
	Sheets  []string   `json:"sheets"`
	Sheet   string     `json:"sheet"`
	Columns []string   `json:"columns"`
	First   [][]string `json:"first"`
	Count   int        `json:"count"`
	// Match is, for each column, the key of the input it fills in; "@name" or "@name_turns" for a
	// whole name, with the last name last or first; or "".
	Match map[string]string `json:"match"`
	// Names says the task takes a whole name.
	Names bool `json:"names,omitempty"`
}

// ListRequest is what the person chose for a list.
type ListRequest struct {
	Draft   string            `json:"draft"`
	Match   map[string]string `json:"match"`
	Inputs  map[string]any    `json:"inputs,omitempty"`
	Steps   map[string]bool   `json:"steps,omitempty"`
	Systems map[string]bool   `json:"systems,omitempty"`
}

// ListCounts are the numbers of a list.
type ListCounts struct {
	// Count is how many rows the spreadsheet has, and Checked how many were checked.
	Count   int `json:"count"`
	Checked int `json:"checked"`
	Ready   int `json:"ready"`
	Wrong   int `json:"wrong"`
	Nothing int `json:"nothing"`
	// Total is how many rows run, Ran how many did, and Done and Failed how those went.
	Total  int `json:"total"`
	Ran    int `json:"ran"`
	Done   int `json:"done"`
	Failed int `json:"failed"`
	Undone int `json:"undone"`
}

// ListView is a list as it stands.
type ListView struct {
	ID    string `json:"id"`
	Task  string `json:"task"`
	Title string `json:"title"`
	// State is "checking", "checked", "running", "done", "stopped", "undoing" or "undone".
	State    string    `json:"state"`
	Expires  time.Time `json:"expires,omitzero"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	// Problem says why it stopped by itself.
	Problem string `json:"problem,omitempty"`
	// Format is the spreadsheet's, "csv" or "xlsx", or "" once it is no longer in memory.
	Format string `json:"format,omitempty"`
	ListCounts
	// CanUndo is how many rows' changes can be taken back, and CannotUndo how many changed
	// something that cannot.
	CanUndo    int `json:"can_undo"`
	CannotUndo int `json:"cannot_undo"`
	// Passwords says the next result has the passwords incentru made.
	Passwords bool `json:"passwords,omitempty"`
	// Rows are left out when only the progress is asked for.
	Rows []ListRow `json:"rows,omitempty"`
}

// ListRow is one row of a list. Its state is "waiting", "ready", "wrong", "nothing", "out",
// "running", "done", "failed", "stopped", "not_run" or "undone".
type ListRow struct {
	N       int    `json:"n"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Problem string `json:"problem,omitempty"`
	// Detail is the technical text behind Problem, or "".
	Detail  string       `json:"detail,omitempty"`
	CanUndo bool         `json:"can_undo,omitempty"`
	Changes []ListChange `json:"changes,omitempty"`
}

// ListChange is one change a row makes.
type ListChange struct {
	System string `json:"system"`
	Title  string `json:"title"`
	// Values are what it sets, with the value now when it was read.
	Values []approval.PreviewRow `json:"values,omitempty"`
	// Names are what a change worked out when it runs goes through.
	Names []string `json:"names,omitempty"`
	Undo  string   `json:"undo,omitempty"`
}

func (s *Server) listRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/lists/read", func(w http.ResponseWriter, r *http.Request) {
		var in ListFile
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (ListDraft, error) { return s.ops.ReadList(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/lists", func(w http.ResponseWriter, r *http.Request) {
		var in ListRequest
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (ListView, error) { return s.ops.CheckList(r.Context(), in) }))
	})
	mux.HandleFunc("GET /api/lists/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.ops.List(r.Context(), r.PathValue("id"))
		if r.URL.Query().Get("rows") == "no" {
			v.Rows = nil
		}
		answer(w, s, call(func() (ListView, error) { return v, err }))
	})
	mux.HandleFunc("POST /api/lists/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Without []int `json:"without"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (ListView, error) { return s.ops.RunList(r.Context(), r.PathValue("id"), in.Without) }))
	})
	mux.HandleFunc("POST /api/lists/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (ListView, error) { return s.ops.StopList(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/lists/{id}/undo", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Rows []int `json:"rows"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (ListView, error) { return s.ops.UndoList(r.Context(), r.PathValue("id"), in.Rows) }))
	})
	mux.HandleFunc("POST /api/lists/{id}/result", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Format string `json:"format"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (CopyFile, error) { return s.ops.ListResult(r.Context(), r.PathValue("id"), in.Format) }))
	})
}
