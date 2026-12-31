// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/contract"
)

// RoutineOps are what the Client asks of routines: checks on a schedule, and "when this
// happens, do that".
type RoutineOps interface {
	Routines(ctx context.Context) ([]RoutineSummary, error)
	Routine(ctx context.Context, id string) (RoutineDetail, error)
	// SaveRoutine keeps a routine made in the app, or turns a ready-made one on.
	SaveRoutine(ctx context.Context, in RoutineSave) (RoutineSummary, error)
	SetRoutineOn(ctx context.Context, id string, on bool) (RoutineSummary, error)
	// RunRoutine runs a routine now, whatever starts it otherwise.
	RunRoutine(ctx context.Context, id string) (RoutineRun, error)
	DeleteRoutine(ctx context.Context, id string) error
	// SystemWatches are what incentru can watch for on the connection, and SetSystemWatch turns
	// one of them on or off there.
	SystemWatches(ctx context.Context, name string) ([]SystemWatch, error)
	SetSystemWatch(ctx context.Context, name, key string, on bool) ([]SystemWatch, error)
	// RoutineRuns are the kept runs of a routine, or of all when id is "", newest first.
	RoutineRuns(ctx context.Context, id string) ([]RoutineRun, error)
	RoutineRun(ctx context.Context, id string) (RoutineRun, error)
	// UnseenRoutineRuns are the runs whose findings the person was told of here and hasn't
	// marked as seen, one per routine, newest first.
	UnseenRoutineRuns(ctx context.Context) ([]RoutineRun, error)
	// SendRoutineReport sends one client's report of a run again.
	SendRoutineReport(ctx context.Context, run, client string) (RoutineRun, error)
	// SeeRoutineRun marks a run's findings as seen.
	SeeRoutineRun(ctx context.Context, id string) error
	ReadyRoutines(ctx context.Context) ([]ReadyRoutine, error)
	// Watches are what the person's systems can be watched for.
	Watches(ctx context.Context) ([]WatchInfo, error)
	// RoutineList is the path of a list a routine saved.
	RoutineList(ctx context.Context, name string) (string, error)
}

// RoutineSummary is one routine in the list, its sentences in the person's language.
type RoutineSummary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Ready string `json:"ready,omitempty"`
	On    bool   `json:"on"`
	// Ask says a change it makes waits for the person's OK.
	Ask bool `json:"ask"`
	// Starts is how it starts: schedule, change or found.
	Starts string `json:"starts"`
	// When says when it runs: "Every day at 08:00".
	When string `json:"when"`
	// Last says when it last ran and what came of it; LastState is that run's state.
	Last      string    `json:"last"`
	LastState string    `json:"last_state,omitempty"`
	Next      time.Time `json:"next,omitzero"`
	// NextWords says when it runs next, such as "tomorrow at 08:00"; "" when it is not on a
	// schedule.
	NextWords string `json:"next_words,omitempty"`
	// File is the file it is written in, when it is; such a routine changes in its file.
	File    string `json:"file,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Unseen is the run whose findings the person was told of here and hasn't marked as seen.
	Unseen string `json:"unseen,omitempty"`
}

// nextRoutine is the routine of rs that runs next on its schedule, or nil when none does.
func nextRoutine(rs []RoutineSummary) *RoutineSummary {
	var next *RoutineSummary
	for i, r := range rs {
		if r.On && r.NextWords != "" && (next == nil || r.Next.Before(next.Next)) {
			next = &rs[i]
		}
	}
	return next
}

// RoutineDetail is a routine as it is written, and its recent runs.
type RoutineDetail struct {
	RoutineSummary
	Routine contract.Routine `json:"routine"`
	// Answers are what the person filled in when they turned a ready-made routine on.
	Answers []RoutineAnswer `json:"answers,omitempty"`
	Runs    []RoutineRun    `json:"runs"`
}

// RoutineAnswer is a question of a ready-made routine and the person's answer to it.
type RoutineAnswer struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// RoutineSave is a routine to keep, or Ready with Inputs: a ready-made routine to turn on.
type RoutineSave struct {
	Routine *contract.Routine `json:"routine,omitempty"`
	Ready   string            `json:"ready,omitempty"`
	Inputs  map[string]any    `json:"inputs,omitempty"`
	// AskFirst, with Ready, turns asking first on or off.
	AskFirst *bool `json:"ask_first,omitempty"`
}

// RoutineRun is one run of a routine, in words.
type RoutineRun struct {
	ID       string    `json:"id"`
	Routine  string    `json:"routine"`
	Name     string    `json:"name"`
	Trigger  string    `json:"trigger"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
	Late     bool      `json:"late,omitempty"`
	Note     string    `json:"note,omitempty"`
	// Headline is the run's result in one sentence.
	Headline   string           `json:"headline"`
	State      string           `json:"state"`
	StateWords string           `json:"state_words"`
	Found      []RoutineFinding `json:"found,omitempty"`
	// Quiet says what each check looked at without finding anything, when the headline doesn't.
	Quiet      []string `json:"quiet,omitempty"`
	Did        []string `json:"did,omitempty"`
	TaskRun    string   `json:"task_run,omitempty"`
	ApprovalID string   `json:"approval_id,omitempty"`
	List       string   `json:"list,omitempty"`
	// ListCopy is the copy of the list, which can save it in other formats and put the names back.
	ListCopy string `json:"list_copy,omitempty"`
	// Page is the report the run made, with people's details replaced; ReportCopy its copy, a
	// PDF that can be saved in other formats and put the names back.
	Page       *ReportPage `json:"page,omitempty"`
	ReportCopy string      `json:"report_copy,omitempty"`
	// Reports are the reports the run made, one for each client.
	Reports []RoutineReport `json:"reports,omitempty"`
}

// RoutineReport is one client's report in a run.
type RoutineReport struct {
	Client string `json:"client"`
	Name   string `json:"name"`
	// Page has people's details replaced; Copy is its copy, a PDF that can be saved in other
	// formats and put the names back.
	Page *ReportPage `json:"page,omitempty"`
	Copy string      `json:"copy,omitempty"`
	To   []string    `json:"to"`
	Sent time.Time   `json:"sent,omitzero"`
	// Problem says why it was not made or not sent.
	Problem string `json:"problem,omitempty"`
}

// RoutineFinding is what one watch found on one system: a sentence, and a few of the items'
// titles with people's details replaced.
type RoutineFinding struct {
	System string   `json:"system"`
	Topic  string   `json:"topic,omitempty"`
	Says   string   `json:"says"`
	Count  int      `json:"count"`
	Items  []string `json:"items,omitempty"`
	Fix    string   `json:"fix,omitempty"`
	// Review is the access review that is ready to go through.
	Review string `json:"review,omitempty"`
	// CheckUp is the check-up that found something changed.
	CheckUp string `json:"check_up,omitempty"`
}

// ReadyRoutine is a ready-made routine, turned on with one switch.
type ReadyRoutine struct {
	// Coverage counts each system the routine watches or runs a task on once.
	Coverage int `json:"coverage,omitempty"`
	// Suggested is a routine from a saved task, with the task's own id.
	Suggested   *contract.Routine `json:"suggested,omitempty"`
	Details     []TaskDetail      `json:"details,omitempty"`
	Checks      []string          `json:"checks,omitempty"`
	Key         string            `json:"key"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	// When says when it starts, such as "every day at 08:00".
	When   string                  `json:"when"`
	Inputs []contract.RoutineInput `json:"inputs,omitempty"`
	// Available says the person's systems offer what it needs; Needs says what is missing.
	Available bool   `json:"available"`
	Needs     string `json:"needs,omitempty"`
	// On says it is turned on, as the routine ID.
	On bool   `json:"on"`
	ID string `json:"id,omitempty"`
	// Task is the task it runs, when it runs one, such as "recipe:someone_leaving".
	Task string `json:"task,omitempty"`
}

// WatchInfo is something a system can be watched for.
type WatchInfo struct {
	Ref    string `json:"ref"`
	System string `json:"system,omitempty"`
	Title  string `json:"title"`
	Topic  string `json:"topic,omitempty"`
	Change bool   `json:"change,omitempty"`
	// Lasts says a routine can also tell when what it finds is over.
	Lasts bool `json:"lasts,omitempty"`
}

// SystemWatch is something incentru can watch for on one system.
type SystemWatch struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	// On says a routine that is on looks for it here.
	On bool `json:"on"`
	// Last is when it last looked, and Routine the id of a routine that does.
	Last    time.Time `json:"last,omitzero"`
	Routine string    `json:"routine,omitempty"`
}

func (s *Server) routineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connections/{name}/watches", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]SystemWatch, error) { return s.ops.SystemWatches(r.Context(), r.PathValue("name")) }))
	})
	mux.HandleFunc("PUT /api/connections/{name}/watches/{key}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() ([]SystemWatch, error) {
			return s.ops.SetSystemWatch(r.Context(), r.PathValue("name"), r.PathValue("key"), in.On)
		}))
	})
	s.taskListRoutes(mux)
	mux.HandleFunc("GET /api/routines", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]RoutineSummary, error) { return s.ops.Routines(r.Context()) }))
	})
	mux.HandleFunc("GET /api/routines/ready", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]ReadyRoutine, error) { return s.ops.ReadyRoutines(r.Context()) }))
	})
	mux.HandleFunc("GET /api/routine-runs", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]RoutineRun, error) { return s.ops.RoutineRuns(r.Context(), "") }))
	})
	mux.HandleFunc("GET /api/routine-findings", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]RoutineRun, error) {
			runs, err := s.ops.UnseenRoutineRuns(r.Context())
			if runs == nil {
				runs = []RoutineRun{}
			}
			return runs, err
		}))
	})
	mux.HandleFunc("POST /api/routine-runs/{run}/seen", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.SeeRoutineRun(r.Context(), r.PathValue("run")) }))
	})
	mux.HandleFunc("GET /api/routine-runs/{run}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (RoutineRun, error) { return s.ops.RoutineRun(r.Context(), r.PathValue("run")) }))
	})
	mux.HandleFunc("POST /api/routine-runs/{run}/reports/{client}/send", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (RoutineRun, error) {
			return s.ops.SendRoutineReport(r.Context(), r.PathValue("run"), r.PathValue("client"))
		}))
	})
	mux.HandleFunc("GET /api/routine-lists/{name}", func(w http.ResponseWriter, r *http.Request) {
		path, err := s.ops.RoutineList(r.Context(), r.PathValue("name"))
		if err != nil {
			answer(w, s, result{err: err})
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+r.PathValue("name")+`"`)
		http.ServeFile(w, r, path)
	})
	mux.HandleFunc("GET /api/routines/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (RoutineDetail, error) { return s.ops.Routine(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/routines", func(w http.ResponseWriter, r *http.Request) {
		var in RoutineSave
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (RoutineSummary, error) { return s.ops.SaveRoutine(r.Context(), in) }))
	})
	mux.HandleFunc("PUT /api/routines/{id}/on", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (RoutineSummary, error) { return s.ops.SetRoutineOn(r.Context(), r.PathValue("id"), in.On) }))
	})
	mux.HandleFunc("POST /api/routines/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (RoutineRun, error) { return s.ops.RunRoutine(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("GET /api/routines/{id}/runs", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]RoutineRun, error) { return s.ops.RoutineRuns(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("DELETE /api/routines/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.DeleteRoutine(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("GET /api/watches", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]WatchInfo, error) { return s.ops.Watches(r.Context()) }))
	})
	s.reachRoutes(mux)
}
