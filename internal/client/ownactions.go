// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/extras"
)

// OwnActionOps are what the Client asks of the actions people add to integrations. The browser sends
// a form, or names what an AI tool proposed; the action itself is always made and checked here.
type OwnActionOps interface {
	// OwnActions are the actions added to the integration of a system, with what waits and what was
	// missing.
	OwnActions(ctx context.Context, system string) (OwnActions, error)
	// CheckOwnAction says what the form's action does, or what to put right. It keeps nothing.
	CheckOwnAction(ctx context.Context, system string, f extras.Form) (OwnActionCheck, error)
	// KeepOwnAction adds the form's action. missing is the id of the note it answers, or "".
	KeepOwnAction(ctx context.Context, system string, f extras.Form, missing string) (OwnActionKept, error)
	RemoveOwnAction(ctx context.Context, integration, key string) error
	// SaveOwnActions makes an integration called name of the system's added actions with the keys
	// chosen, as a .zip to save. It holds no value of the system except the API key header's name.
	SaveOwnActions(ctx context.Context, system, name string, chosen []string) (CopyFile, error)
	// ForgetMissing drops a note of what an AI tool was missing.
	ForgetMissing(ctx context.Context, id string) error
	// TryOwnAction gets an action ready to run without keeping it: the form's, or the one the change
	// approval asks to add. It takes the place of the one tried before.
	TryOwnAction(ctx context.Context, system string, f *extras.Form, approval string) (OwnActionTrial, error)
	// PreviewTrial and RunTrial are PreviewTask and RunTask for the action being tried.
	PreviewTrial(ctx context.Context, id string, req TaskRequest) (TaskPlan, error)
	RunTrial(ctx context.Context, id, plan string, overBrake bool) (TaskRun, error)
}

// OwnActions is what the page of a system shows of the actions added to its integration.
type OwnActions struct {
	// Can says the person can add an action to this system.
	Can bool `json:"can"`
	// CanSave says the added actions can be saved as an integration of their own, which then holds
	// the name of the header the system's API key goes in when it has one (KeyHeader).
	CanSave     bool   `json:"can_save,omitempty"`
	KeyHeader   bool   `json:"key_header,omitempty"`
	Integration string `json:"integration"`
	// Base is the address the requests start from.
	Base string `json:"base,omitempty"`
	// Also are the other systems of the integration, which get its added actions too.
	Also    []string        `json:"also,omitempty"`
	Actions []OwnAction     `json:"actions"`
	Broken  []OwnBroken     `json:"broken,omitempty"`
	Missing []OwnMissing    `json:"missing,omitempty"`
	Drafts  []OwnDraft      `json:"drafts,omitempty"`
	Undo    []OwnUndoChoice `json:"undo_with"`
}

// OwnAction is an added action. Key is the one it is kept under, without the "own_" it goes by.
type OwnAction struct {
	Key   string          `json:"key"`
	Plain connector.Plain `json:"plain"`
	// Same is the title of the integration's own action that does this now, or "".
	Same string `json:"same,omitempty"`
	// UsedBy are the names of the tasks, the routines and the added actions that use it.
	UsedBy []string `json:"used_by,omitempty"`
}

// OwnBroken is an added action that is left out, and why.
type OwnBroken struct {
	Key string `json:"key"`
	Why string `json:"why"`
}

// OwnMissing is something an AI tool had no action for.
type OwnMissing struct {
	ID    string    `json:"id"`
	Need  string    `json:"need"`
	Why   string    `json:"why,omitempty"`
	Times int       `json:"times"`
	Last  time.Time `json:"last"`
	Tool  string    `json:"tool,omitempty"`
}

// OwnDraft is an action an AI tool proposed that waits for the person, as the change Approval.
type OwnDraft struct {
	Approval string          `json:"approval"`
	Plain    connector.Plain `json:"plain"`
	Need     string          `json:"need,omitempty"`
	Tool     string          `json:"tool,omitempty"`
	Expires  time.Time       `json:"expires"`
}

// OwnUndoChoice is an action that can take a change back, and the inputs it cannot run without.
type OwnUndoChoice struct {
	Key   string   `json:"key"`
	Title string   `json:"title"`
	Needs []string `json:"needs"`
}

// OwnActionCheck is what the action of a form does, or its problems.
type OwnActionCheck struct {
	Key      string           `json:"key"`
	Plain    *connector.Plain `json:"plain,omitempty"`
	Problems []OwnProblem     `json:"problems,omitempty"`
}

// OwnProblem is something to put right at a field of the form, such as "asks.0.name", or in the form
// as a whole when Field is "".
type OwnProblem struct {
	Field string `json:"field"`
	Text  string `json:"text"`
}

// OwnActionKept is an action that was just added: Key as it goes by, and its task id on the system.
type OwnActionKept struct {
	Key string `json:"key"`
	ID  string `json:"id"`
}

// OwnActionTrial is an action ready to be tried, for PreviewTrial and RunTrial.
type OwnActionTrial struct {
	ID   string   `json:"id"`
	Form TaskForm `json:"form"`
}

func (s *Server) ownActionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/own-actions", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OwnActions, error) { return s.ops.OwnActions(r.Context(), r.URL.Query().Get("system")) }))
	})
	mux.HandleFunc("POST /api/own-actions/check", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			System string      `json:"system"`
			Form   extras.Form `json:"form"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (OwnActionCheck, error) { return s.ops.CheckOwnAction(r.Context(), in.System, in.Form) }))
		}
	})
	mux.HandleFunc("POST /api/own-actions", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			System  string      `json:"system"`
			Form    extras.Form `json:"form"`
			Missing string      `json:"missing"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (OwnActionKept, error) { return s.ops.KeepOwnAction(r.Context(), in.System, in.Form, in.Missing) }))
		}
	})
	mux.HandleFunc("POST /api/own-actions/save", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			System  string   `json:"system"`
			Name    string   `json:"name"`
			Actions []string `json:"actions"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (CopyFile, error) { return s.ops.SaveOwnActions(r.Context(), in.System, in.Name, in.Actions) }))
		}
	})
	mux.HandleFunc("DELETE /api/own-actions/{integration}/{key}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) {
			return struct{}{}, s.ops.RemoveOwnAction(r.Context(), r.PathValue("integration"), r.PathValue("key"))
		}))
	})
	mux.HandleFunc("DELETE /api/own-actions/missing/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.ForgetMissing(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/own-actions/try", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			System   string       `json:"system"`
			Form     *extras.Form `json:"form"`
			Approval string       `json:"approval"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (OwnActionTrial, error) {
				return s.ops.TryOwnAction(r.Context(), in.System, in.Form, in.Approval)
			}))
		}
	})
	mux.HandleFunc("POST /api/own-actions/try/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
		var req TaskRequest
		if decode(w, r, &req) {
			answer(w, s, call(func() (TaskPlan, error) { return s.ops.PreviewTrial(r.Context(), r.PathValue("id"), req) }))
		}
	})
	mux.HandleFunc("POST /api/own-actions/try/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Plan      string `json:"plan"`
			OverBrake bool   `json:"over_brake"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (TaskRun, error) { return s.ops.RunTrial(r.Context(), r.PathValue("id"), in.Plan, in.OverBrake) }))
		}
	})
}
