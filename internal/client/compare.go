// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"
)

// CompareOps say where one person or thing differs between the systems.
type CompareOps interface {
	// Compare compares what the systems say of the person or thing about names.
	Compare(ctx context.Context, about ComparedOf) (CompareView, error)
	// SetPair saves a person's answer about what is the same, or takes one back, and compares again.
	SetPair(ctx context.Context, edit PairEdit) (CompareView, error)
}

// ComparedOf names one person by their id, or one group or thing by its ref.
type ComparedOf struct {
	Person string `json:"person,omitempty"`
	Thing  string `json:"thing,omitempty"`
}

// CompareView is what each system says of one person or thing.
type CompareView struct {
	Kind string `json:"kind"`
	// Several is set when it is in more than one system; only then are there lines.
	Several bool             `json:"several"`
	Systems []ComparedSystem `json:"systems"`
	Lines   []ComparedLine   `json:"lines"`
	// Alone are the details only one of the systems has.
	Alone []ComparedValue `json:"alone"`
	// Said are the answers somebody gave that count here.
	Said []SaidPair `json:"said"`
	// Task is the id of the task that makes the systems agree, or "" when none can be changed here.
	Task string `json:"task,omitempty"`
}

// ComparedSystem is how one system stands with it.
type ComparedSystem struct {
	// Side names the account or thing in the system; it is empty unless it was found.
	Side      string `json:"side,omitempty"`
	System    string `json:"system"`
	Connector string `json:"connector"`
	// Title is what the system calls it.
	Title string `json:"title,omitempty"`
	// Found is found, not_found or not_known.
	Found string `json:"found"`
	// On is whether an account is turned on, null when the system does not say.
	On      *bool     `json:"on"`
	Updated time.Time `json:"updated,omitzero"`
	// ReadAt is when incentru read the system's list.
	ReadAt time.Time `json:"read_at,omitzero"`
	// SyncedFrom names what keeps the details in this system by a sync of its own.
	SyncedFrom string `json:"synced_from,omitempty"`
	URL        string `json:"url,omitempty"`
	// Reading says the system was changed since and is being read again.
	Reading bool `json:"reading,omitempty"`
}

// ComparedLine is one detail that two systems or more have.
type ComparedLine struct {
	// Detail names the line.
	Detail string `json:"detail"`
	// Label is what people call it, or the name of the group.
	Label string `json:"label"`
	// Group says the line is about being in a group.
	Group bool `json:"group,omitempty"`
	// State is same, different, only_in or not_known.
	State  string          `json:"state"`
	Values []ComparedValue `json:"values"`
}

// ComparedValue is what one system says of a detail.
type ComparedValue struct {
	Side   string `json:"side"`
	System string `json:"system"`
	// State is known, empty or not_known; of a group in, out, no_group or not_known.
	State string `json:"state"`
	Text  string `json:"text,omitempty"`
	// Label is what the system calls the detail, Fact how PairEdit names it.
	Label string `json:"label,omitempty"`
	Fact  string `json:"fact,omitempty"`
	// Can says incentru can change it here. Writers say which scheduled tasks set it too.
	Can     bool     `json:"can,omitempty"`
	Writers []string `json:"writers,omitempty"`
}

// SaidPair is an answer somebody gave about what is the same.
type SaidPair struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// PairEdit is an answer about what is the same, given on the page of a person or thing.
type PairEdit struct {
	ComparedOf
	// What is value: the values on the line Line mean the same. apart: what the side Side has on
	// that line is something else. detail: the facts A and B are the same detail. thing: this
	// thing and the one with the ref Other are the same. forget: take back the answer ID.
	What  string    `json:"what"`
	Line  string    `json:"line,omitempty"`
	Side  string    `json:"side,omitempty"`
	A     *PairFact `json:"a,omitempty"`
	B     *PairFact `json:"b,omitempty"`
	Other string    `json:"other,omitempty"`
	ID    string    `json:"id,omitempty"`
}

// PairFact is a fact of one side.
type PairFact struct {
	Side string `json:"side"`
	Fact string `json:"fact"`
}

func (s *Server) compareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/compare/person/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (CompareView, error) { return s.ops.Compare(r.Context(), ComparedOf{Person: r.PathValue("id")}) }))
	})
	mux.HandleFunc("GET /api/compare/thing/{ref}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (CompareView, error) { return s.ops.Compare(r.Context(), ComparedOf{Thing: r.PathValue("ref")}) }))
	})
	mux.HandleFunc("POST /api/compare/pairs", func(w http.ResponseWriter, r *http.Request) {
		var in PairEdit
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (CompareView, error) { return s.ops.SetPair(r.Context(), in) }))
	})
}
