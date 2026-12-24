// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"

	"github.com/InCentru/incentru/contract"
)

// JobOps are what the Client asks about jobs AI tools did several times that this computer can do
// without AI.
type JobOps interface {
	// JobOffer is the one job to offer now, or nil.
	JobOffer(ctx context.Context) (*JobOffer, error)
	// AnswerJobOffer notes what the person did with the offer key: it was shown, they opened it,
	// or they said no.
	AnswerJobOffer(ctx context.Context, key, answer string) error
}

// JobOffer is a job AI tools did several times that a task or a routine does without AI.
type JobOffer struct {
	Key string `json:"key"`
	// Times is how many times it was done in the last 30 days.
	Times int `json:"times"`
	// Title is the task's, or what the watches look for, in the person's language.
	Title   string   `json:"title"`
	Systems []string `json:"systems"`
	// Task is the id of the task that does the job, empty when watches do.
	Task string `json:"task,omitempty"`
	// Written is the id of the task an AI tool wrote and sent each time, to save with its details.
	Written string `json:"written,omitempty"`
	// Steps are the forms of what the job did when no task does it, to make one of, and Request
	// what to ask an AI tool so that it writes that task.
	Steps   []string `json:"steps,omitempty"`
	Request string   `json:"request,omitempty"`
	// Routine, when set, does the job by itself at the usual time. It is a draft for the
	// routine's editor: nothing runs until the person turns it on.
	Routine *contract.Routine `json:"routine,omitempty"`
}

func (s *Server) jobRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ai-job-offer", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (*JobOffer, error) { return s.ops.JobOffer(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/ai-job-offer", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key    string `json:"key"`
			Answer string `json:"answer"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.AnswerJobOffer(r.Context(), in.Key, in.Answer) }))
	})
}
