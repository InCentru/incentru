// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"
)

// ReviewOps are the access reviews: who had access on a day, an answer for every account, and
// the accounts to take away.
type ReviewOps interface {
	Reviews(ctx context.Context) ([]ReviewSummary, error)
	// StartReview makes a review of the accounts the query finds now.
	StartReview(ctx context.Context, q PeopleAccessQuery) (ReviewSummary, error)
	Review(ctx context.Context, id string, q ReviewQuery) (ReviewView, error)
	// MarkReview sets "keep" or "remove" by account; "" takes a mark back.
	MarkReview(ctx context.Context, id string, marks map[string]string) error
	// FinishReview ends the review, once every account is marked. by is who reviewed, or "".
	FinishReview(ctx context.Context, id, by string) error
	// ReviewByHand notes that an account was removed by hand, or takes that back.
	ReviewByHand(ctx context.Context, id, account string, done bool) error
	DeleteReview(ctx context.Context, id string) error
}

// ReviewSummary is a review in the list.
type ReviewSummary struct {
	ID   string    `json:"id"`
	Made time.Time `json:"made"`
	// Filter is the filter of the table it was made with, "" for everyone, and Systems the
	// systems, none for all.
	Filter  string   `json:"filter,omitempty"`
	Systems []string `json:"systems"`
	Main    string   `json:"main,omitempty"`
	// Routine says a routine made it.
	Routine  bool `json:"routine,omitempty"`
	People   int  `json:"people"`
	Accounts int  `json:"accounts"`
	Keep     int  `json:"keep"`
	Remove   int  `json:"remove"`
	// Finished is when it was finished, and By who reviewed, when they said so.
	Finished time.Time `json:"finished,omitzero"`
	By       string    `json:"by,omitempty"`
}

// ReviewQuery picks people of a review.
type ReviewQuery struct {
	Text string `json:"text,omitempty"`
	// Only is "open", "keep" or "remove", or "" for all.
	Only   string `json:"only,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	// HandOffset is how many of the accounts to remove by hand to leave out.
	HandOffset int `json:"hand_offset,omitempty"`
}

// ReviewView is a page of a review.
type ReviewView struct {
	ReviewSummary
	// Whole says the main list of people was read to its end when the review was made.
	Whole   bool            `json:"whole"`
	NotSaid []AccessNotSaid `json:"not_said"`
	Rows    []ReviewRow     `json:"rows"`
	Total   int             `json:"total"`
	// Rounds are the people whose accounts a task can take away, in groups one task takes, and
	// ByHand the accounts no task can. Both are there once the review is finished: the first
	// rounds of RoundsTotal, and a page of the HandTotal accounts, of which HandLeft are not done.
	Rounds      [][]ReviewPerson `json:"rounds"`
	RoundsTotal int              `json:"rounds_total"`
	ByHand      []ReviewByHand   `json:"by_hand"`
	HandTotal   int              `json:"hand_total"`
	HandLeft    int              `json:"hand_left"`
	// Taken is how many accounts to remove are gone, turned off or were taken away by a task.
	Taken int `json:"taken"`
}

// ReviewRow is a person of a review.
type ReviewRow struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Email string       `json:"email,omitempty"`
	Words string       `json:"words,omitempty"`
	Cells []ReviewCell `json:"cells"`
}

// ReviewCell is an account of a review with its mark.
type ReviewCell struct {
	AccessCell
	Mark string `json:"mark,omitempty"`
}

// ReviewPerson is someone whose accounts in these systems are to be taken away.
type ReviewPerson struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Email   string   `json:"email,omitempty"`
	Systems []string `json:"systems"`
	// Accounts are the accounts to take away, one in each of the systems. Someone with two in one
	// system is there twice.
	Accounts []string `json:"accounts"`
}

// ReviewByHand is an account to remove in the system itself.
type ReviewByHand struct {
	Account string `json:"account"`
	System  string `json:"system"`
	Name    string `json:"name"`
	Login   string `json:"login,omitempty"`
	Done    bool   `json:"done"`
}

func (s *Server) reviewRoutes(mux *http.ServeMux) {
	nothing := func(w http.ResponseWriter, err error) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, err }))
	}
	mux.HandleFunc("GET /api/access/reviews", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]ReviewSummary, error) { return s.ops.Reviews(r.Context()) }))
	})
	mux.HandleFunc("POST /api/access/reviews", func(w http.ResponseWriter, r *http.Request) {
		var q PeopleAccessQuery
		if !decode(w, r, &q) {
			return
		}
		answer(w, s, call(func() (ReviewSummary, error) { return s.ops.StartReview(r.Context(), q) }))
	})
	mux.HandleFunc("POST /api/access/reviews/{id}", func(w http.ResponseWriter, r *http.Request) {
		var q ReviewQuery
		if !decode(w, r, &q) {
			return
		}
		answer(w, s, call(func() (ReviewView, error) { return s.ops.Review(r.Context(), r.PathValue("id"), q) }))
	})
	mux.HandleFunc("PUT /api/access/reviews/{id}/marks", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Marks map[string]string `json:"marks"`
		}
		if decode(w, r, &in) {
			nothing(w, s.ops.MarkReview(r.Context(), r.PathValue("id"), in.Marks))
		}
	})
	mux.HandleFunc("POST /api/access/reviews/{id}/finish", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			By string `json:"by"`
		}
		if decode(w, r, &in) {
			nothing(w, s.ops.FinishReview(r.Context(), r.PathValue("id"), in.By))
		}
	})
	mux.HandleFunc("PUT /api/access/reviews/{id}/hand", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Account string `json:"account"`
			Done    bool   `json:"done"`
		}
		if decode(w, r, &in) {
			nothing(w, s.ops.ReviewByHand(r.Context(), r.PathValue("id"), in.Account, in.Done))
		}
	})
	mux.HandleFunc("DELETE /api/access/reviews/{id}", func(w http.ResponseWriter, r *http.Request) {
		nothing(w, s.ops.DeleteReview(r.Context(), r.PathValue("id")))
	})
}
