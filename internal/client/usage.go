// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
)

// UsageOps are what the Client asks about the AI usage that jobs done without AI spared.
type UsageOps interface {
	// AIUsage is nil when no AI tool is used here, or no job was done without AI.
	AIUsage(ctx context.Context) (*AIUsage, error)
}

// AIUsage is the jobs incentru did without AI, and an estimate of the tokens an AI tool would have
// used for them.
type AIUsage struct {
	// Days is the period, up to now.
	Days int `json:"days"`
	// Tasks are the task runs a person started, Routines the routines' runs, each routine at
	// most once a day.
	Tasks    int `json:"tasks"`
	Routines int `json:"routines"`
	// Tokens is the estimate, rounded down, and PerJob the one for a single job.
	Tokens int `json:"tokens"`
	PerJob int `json:"per_job"`
}

func (s *Server) usageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ai-usage", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (*AIUsage, error) { return s.ops.AIUsage(r.Context()) }))
	})
}
