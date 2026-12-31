// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"
)

// CheckUpOps are the check-ups: what to fix on a website or in another system.
type CheckUpOps interface {
	// CheckUps gives the latest check-up of each website and system.
	CheckUps(ctx context.Context) ([]CheckUpSummary, error)
	// StartCheckUp starts checking a system, by its name, or a website, by its address, and
	// gives the id of the check-up at once.
	StartCheckUp(ctx context.Context, ask CheckUpAsk) (CheckUpStarted, error)
	// CheckUp is a check-up, as far as it has come.
	CheckUp(ctx context.Context, id string) (CheckUpView, error)
	DeleteCheckUp(ctx context.Context, id string) error
}

// CheckUpAsk names what to check: one of the two.
type CheckUpAsk struct {
	System  string `json:"system,omitempty"`
	Address string `json:"address,omitempty"`
}

// CheckUpStarted is a check-up that is being made.
type CheckUpStarted struct {
	ID string `json:"id"`
}

// The states of a check-up.
const (
	CheckUpRunning = "running"
	CheckUpDone    = "done"
	CheckUpFailed  = "failed"
)

// CheckUpSummary is a check-up in a list.
type CheckUpSummary struct {
	ID string `json:"id"`
	// System is the name of the system checked, or Address that of a website that is not one.
	System  string `json:"system,omitempty"`
	Address string `json:"address,omitempty"`
	// Website says a website was checked.
	Website bool      `json:"website"`
	Made    time.Time `json:"made"`
	Routine bool      `json:"routine,omitempty"`
	// FixNow, Worth and Fine count the findings of each group, and Words says the first two.
	FixNow int    `json:"fix_now"`
	Worth  int    `json:"worth_doing"`
	Fine   int    `json:"fine"`
	Words  string `json:"words"`
	// Change says what changed since the check-up before, such as "2 fixed, 1 new"; "" for the
	// first one.
	Change string `json:"change,omitempty"`
}

// CheckUpItem is a page, a link, an account or a file a finding is about.
type CheckUpItem struct {
	Title   string `json:"title"`
	URL     string `json:"url,omitempty"`
	FoundOn string `json:"found_on,omitempty"`
	Status  int    `json:"status,omitempty"`
}

// CheckUpFinding is a finding in plain words.
type CheckUpFinding struct {
	Key string `json:"key"`
	// Site is the website it is about, when the check-up has more than one.
	Site  string `json:"site,omitempty"`
	Title string `json:"title"`
	Means string `json:"means,omitempty"`
	Do    string `json:"do,omitempty"`
	// Who can usually do it.
	Who   string        `json:"who,omitempty"`
	Items []CheckUpItem `json:"items"`
	// Count is how many items there are; Items holds the first ones.
	Count int `json:"count"`
	// New says it was not there in the check-up before.
	New bool `json:"new,omitempty"`
}

// CheckUpGroup is one of the three groups: "fix_now", "worth_doing" and "fine".
type CheckUpGroup struct {
	Key      string           `json:"key"`
	Title    string           `json:"title"`
	Findings []CheckUpFinding `json:"findings"`
}

// CheckUpView is a check-up's page.
type CheckUpView struct {
	CheckUpSummary
	State string `json:"state"`
	// Problem is why it could not be made, for a failed one.
	Problem string `json:"problem,omitempty"`
	// Detail is the technical text behind Problem, or "".
	Detail string         `json:"detail,omitempty"`
	Groups []CheckUpGroup `json:"groups"`
	// Fixed names what was fixed since the check-up before.
	Fixed []string `json:"fixed"`
	// Skipped says what could not be checked, and why.
	Skipped []string `json:"skipped"`
	// Pages is how many pages of the website were read.
	Pages int `json:"pages,omitempty"`
	// Earlier are the other check-ups of the same website or system, newest first.
	Earlier []CheckUpSummary `json:"earlier"`
}

func (s *Server) checkUpRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/check-ups", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]CheckUpSummary, error) { return s.ops.CheckUps(r.Context()) }))
	})
	mux.HandleFunc("POST /api/check-ups", func(w http.ResponseWriter, r *http.Request) {
		var ask CheckUpAsk
		if decode(w, r, &ask) {
			answer(w, s, call(func() (CheckUpStarted, error) { return s.ops.StartCheckUp(r.Context(), ask) }))
		}
	})
	mux.HandleFunc("GET /api/check-ups/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (CheckUpView, error) { return s.ops.CheckUp(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("DELETE /api/check-ups/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.DeleteCheckUp(r.Context(), r.PathValue("id")) }))
	})
}
