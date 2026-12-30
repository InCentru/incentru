// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// BesideOps compare a task with the script it replaces. They only read: neither the task nor the
// comparison changes anything in a system.
type BesideOps interface {
	// Besides is what there is about the task and its script, with the newest comparison.
	Besides(ctx context.Context, task string) (BesideListView, error)
	// SetBesideNight sets the nightly comparison, or turns it off with nil.
	SetBesideNight(ctx context.Context, task string, night *BesideNight) (BesideListView, error)
	// ReadBesideFile reads the file the script wrote, to choose its columns.
	ReadBesideFile(ctx context.Context, task string, file BesideFile) (BesideView, error)
	// CompareBeside compares a file that was read with the table the task gives now, in the background.
	CompareBeside(ctx context.Context, task string, ask BesideCompare) (BesideView, error)
	// BesideBefore reads what the task would change, before the script runs, and BesideAfter compares
	// it with what the script changed. Both work in the background.
	BesideBefore(ctx context.Context, task string, given BesideGiven) (BesideView, error)
	BesideAfter(ctx context.Context, id string) (BesideView, error)
	// BesideAgain compares the same file with the task as it is now.
	BesideAgain(ctx context.Context, id string) (BesideView, error)
	// StopBeside ends the work on a comparison.
	StopBeside(ctx context.Context, id string) error
	Beside(ctx context.Context, id string) (BesideView, error)
	// BesideRows are the differences of a group from the one at from on.
	BesideRows(ctx context.Context, id string, group, from int) (BesideRows, error)
	// ChooseBeside says what the person makes of the differences of a group: "fine", "fix" or "".
	ChooseBeside(ctx context.Context, id string, group int, choice string) (BesideView, error)
	// SaveBeside is a spreadsheet with every difference, in format "csv" or "xlsx".
	SaveBeside(ctx context.Context, id, format string) (CopyFile, error)
	// DeleteBeside deletes what a comparison read. How it ended stays.
	DeleteBeside(ctx context.Context, id string) error
}

// BesideFile is the file the script wrote: Data in base64 with its Name, or pasted Text.
type BesideFile struct {
	Name string `json:"name,omitempty"`
	Data string `json:"data,omitempty"`
	Text string `json:"text,omitempty"`
	// Sheet is the sheet to read, or "" for the first with rows.
	Sheet string `json:"sheet,omitempty"`
}

// BesideGiven is what the person gives the task for a comparison, as for a run of it.
type BesideGiven struct {
	Inputs map[string]any            `json:"inputs,omitempty"`
	Tables map[string]TaskTableGiven `json:"tables,omitempty"`
	// List is what ReadList read, with the input each column fills in: the task is worked out once for
	// every row.
	List *TaskTableGiven `json:"list,omitempty"`
}

// BesideCompare says which column names a row, and which of the task's columns goes with each of the
// script's.
type BesideCompare struct {
	ID      string            `json:"id"`
	By      string            `json:"by"`
	Columns map[string]string `json:"columns,omitempty"`
	BesideGiven
}

// BesideCounts say how many things there are of each sort.
type BesideCounts struct {
	Of         int `json:"of"`
	Same       int `json:"same"`
	Different  int `json:"different"`
	OnlyScript int `json:"only_script"`
	OnlyTask   int `json:"only_task"`
	Unseen     int `json:"unseen"`
	// Apart have no name of their own, or share it with another one; Idle are changed by neither.
	Apart int `json:"apart"`
	Idle  int `json:"idle"`
	// Fine are those among Same that differ only in ways the person said are fine.
	Fine int `json:"fine"`
	// UnseenValues are the values nobody could read, also those of things counted elsewhere.
	UnseenValues int `json:"unseen_values"`
}

// BesideKinds count changes by their kind. Open are the kinds nobody can count before the task runs.
type BesideKinds struct {
	Made      int      `json:"made"`
	Changed   int      `json:"changed"`
	TurnedOff int      `json:"turned_off"`
	Removed   int      `json:"removed"`
	Any       int      `json:"any"`
	Open      []string `json:"open,omitempty"`
}

// BesideRow is a difference: a value of a thing before the script ran, what the script made of it,
// and what the task would.
type BesideRow struct {
	Key    string `json:"key"`
	System string `json:"system,omitempty"`
	Field  string `json:"field,omitempty"`
	What   string `json:"what,omitempty"`
	Start  string `json:"start,omitempty"`
	Script string `json:"script,omitempty"`
	Task   string `json:"task,omitempty"`
}

// BesideGroup are the differences that look alike.
type BesideGroup struct {
	N      int    `json:"n"`
	System string `json:"system,omitempty"`
	Field  string `json:"field,omitempty"`
	What   string `json:"what,omitempty"`
	// State is "different", "only_script", "only_task" or "unseen".
	State string `json:"state"`
	// Say is what all of them have in common, when something was found.
	Say    string      `json:"say,omitempty"`
	Choice string      `json:"choice,omitempty"`
	Count  int         `json:"count"`
	First  []BesideRow `json:"first"`
}

// BesideRows is a page of the differences of a group.
type BesideRows struct {
	Rows []BesideRow `json:"rows"`
	Of   int         `json:"of"`
}

// BesideView is a comparison.
type BesideView struct {
	ID   string `json:"id"`
	Task string `json:"task"`
	// Kind is "file" for a file the script wrote, and "change" for what it changed.
	Kind string `json:"kind"`
	// State is "reading", "waiting" for the person, "checking", "done" or "failed".
	State   string `json:"state"`
	Problem string `json:"problem,omitempty"`
	// Checked of Count things were checked so far. Count grows while more lists are found.
	Checked int `json:"checked,omitempty"`
	Count   int `json:"count,omitempty"`

	File  string `json:"file,omitempty"`
	Sheet string `json:"sheet,omitempty"`
	// Sheets are all those of the file, right after it was read.
	Sheets        []string          `json:"sheets,omitempty"`
	By            string            `json:"by,omitempty"`
	Columns       map[string]string `json:"columns,omitempty"`
	ScriptColumns []string          `json:"script_columns,omitempty"`
	TaskColumns   []string          `json:"task_columns,omitempty"`
	ScriptOnly    []string          `json:"script_only,omitempty"`
	TaskOnly      []string          `json:"task_only,omitempty"`

	ScriptAt   time.Time `json:"script_at,omitzero"`
	Started    time.Time `json:"started"`
	BeforeDone time.Time `json:"before_done,omitzero"`
	AfterStart time.Time `json:"after_start,omitzero"`
	Finished   time.Time `json:"finished,omitzero"`
	// Kept is when what was read goes.
	Kept time.Time `json:"kept"`

	// Verdict is "same", "different", "unsure" or "nothing". Why says what got in the way, and Notes
	// what else there is to know.
	Verdict string   `json:"verdict,omitempty"`
	Why     []string `json:"why,omitempty"`
	Notes   []string `json:"notes,omitempty"`
	BesideCounts
	ByScript BesideKinds   `json:"by_script"`
	ByTask   BesideKinds   `json:"by_task"`
	Groups   []BesideGroup `json:"groups"`
	// Marks has a letter for each thing, in their order, followed by a number where several in a row
	// have the same one.
	Marks string `json:"marks,omitempty"`
	// Current says the task is still as it was compared.
	Current bool `json:"current"`
}

// BesidePast is how a comparison ended. Kept says what it read is still here.
type BesidePast struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	At       time.Time `json:"at"`
	ScriptAt time.Time `json:"script_at,omitzero"`
	Missed   string    `json:"missed,omitempty"`
	Verdict  string    `json:"verdict"`
	Kept     bool      `json:"kept,omitempty"`
	BesideCounts
}

// BesideRoutine is a routine that runs the task.
type BesideRoutine struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// BesideNight is the daily start time and usual length of the script.
type BesideNight struct {
	At      string `json:"at"`
	Minutes int    `json:"minutes"`
}

// BesideListView is what there is about a task and the script it replaces.
type BesideListView struct {
	Task  string `json:"task"`
	Title string `json:"title"`
	// Script is the name of the script, when the task says which one it replaces.
	Script string `json:"script,omitempty"`
	// Changes says the task changes something, so what the script changes can be compared too.
	Changes      bool         `json:"changes"`
	Night        *BesideNight `json:"night,omitempty"`
	NightProblem string       `json:"night_problem,omitempty"`
	// Now is the newest comparison whose values are still here.
	Now  *BesideView  `json:"now,omitempty"`
	Past []BesidePast `json:"past"`
	// InARow is how many of the latest agreed with the task as it is now.
	InARow int `json:"in_a_row"`
	// By and Columns are what the person chose the last time for a file.
	By      string            `json:"by,omitempty"`
	Columns map[string]string `json:"columns,omitempty"`
	// Routines run the task.
	Routines []BesideRoutine `json:"routines"`
	// Rewritten is a newer version of the task that an AI tool wrote and nobody saved, and
	// RewrittenBy that tool.
	Rewritten   string `json:"rewritten,omitempty"`
	RewrittenBy string `json:"rewritten_by,omitempty"`
}

func (s *Server) besideRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tasks/{id}/beside", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (BesideListView, error) { return s.ops.Besides(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("PUT /api/tasks/{id}/beside/night", func(w http.ResponseWriter, r *http.Request) {
		var in BesideNight
		if decode(w, r, &in) {
			answer(w, s, call(func() (BesideListView, error) { return s.ops.SetBesideNight(r.Context(), r.PathValue("id"), &in) }))
		}
	})
	mux.HandleFunc("DELETE /api/tasks/{id}/beside/night", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (BesideListView, error) { return s.ops.SetBesideNight(r.Context(), r.PathValue("id"), nil) }))
	})
	mux.HandleFunc("POST /api/tasks/{id}/beside/read", func(w http.ResponseWriter, r *http.Request) {
		var in BesideFile
		if decode(w, r, &in) {
			answer(w, s, call(func() (BesideView, error) { return s.ops.ReadBesideFile(r.Context(), r.PathValue("id"), in) }))
		}
	})
	mux.HandleFunc("POST /api/tasks/{id}/beside/file", func(w http.ResponseWriter, r *http.Request) {
		var in BesideCompare
		if decode(w, r, &in) {
			answer(w, s, call(func() (BesideView, error) { return s.ops.CompareBeside(r.Context(), r.PathValue("id"), in) }))
		}
	})
	mux.HandleFunc("POST /api/tasks/{id}/beside/before", func(w http.ResponseWriter, r *http.Request) {
		var in BesideGiven
		if decode(w, r, &in) {
			answer(w, s, call(func() (BesideView, error) { return s.ops.BesideBefore(r.Context(), r.PathValue("id"), in) }))
		}
	})
	one := func(do func(BesideOps, context.Context, string) (BesideView, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			answer(w, s, call(func() (BesideView, error) { return do(s.ops, r.Context(), r.PathValue("id")) }))
		}
	}
	mux.HandleFunc("GET /api/beside/{id}", one(BesideOps.Beside))
	mux.HandleFunc("POST /api/beside/{id}/after", one(BesideOps.BesideAfter))
	mux.HandleFunc("POST /api/beside/{id}/again", one(BesideOps.BesideAgain))
	mux.HandleFunc("GET /api/beside/{id}/rows", func(w http.ResponseWriter, r *http.Request) {
		group, err := strconv.Atoi(r.FormValue("group"))
		from, err2 := strconv.Atoi(r.FormValue("from"))
		if err != nil || err2 != nil || group < 0 || from < 0 {
			fail(w, http.StatusBadRequest, "group and from are numbers")
			return
		}
		answer(w, s, call(func() (BesideRows, error) { return s.ops.BesideRows(r.Context(), r.PathValue("id"), group, from) }))
	})
	mux.HandleFunc("POST /api/beside/{id}/choice", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Group  int    `json:"group"`
			Choice string `json:"choice"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (BesideView, error) {
				return s.ops.ChooseBeside(r.Context(), r.PathValue("id"), in.Group, in.Choice)
			}))
		}
	})
	mux.HandleFunc("POST /api/beside/{id}/save", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Format string `json:"format"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (CopyFile, error) { return s.ops.SaveBeside(r.Context(), r.PathValue("id"), in.Format) }))
		}
	})
	mux.HandleFunc("POST /api/beside/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.StopBeside(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("DELETE /api/beside/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.DeleteBeside(r.Context(), r.PathValue("id")) }))
	})
}
