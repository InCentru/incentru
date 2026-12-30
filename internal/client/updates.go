// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
)

// UpdateOps is what the app needs to update every integration at once.
type UpdateOps interface {
	// IntegrationUpdates lists the integrations with a newer version, and the run that updates them.
	// It reads the marketplace index kept on this machine, and fetches a new one when that is old, or
	// when refresh asks for it.
	IntegrationUpdates(ctx context.Context, refresh bool) (UpdatesView, error)
	// UpdateIntegrations starts updating every integration with a newer version, or only key when it
	// is not "", and returns at once. While a run goes on it starts nothing and returns that one.
	UpdateIntegrations(ctx context.Context, key string) (UpdateRun, error)
	// UpdateRun is the run going on or the last one, with State "" when there is none.
	UpdateRun(ctx context.Context) (UpdateRun, error)
	// ForgetUpdateRun drops a run that is done, once the person has seen what came of it.
	ForgetUpdateRun(ctx context.Context) error
}

// UpdatesView is what can be updated on this machine.
type UpdatesView struct {
	Offers []UpdateOffer `json:"offers"`
	// Stays are the integrations with something newer that updating everything leaves as they are.
	Stays []UpdateStay `json:"stays"`
	// Problem says why the list of new versions could not be fetched, when it was asked for.
	Problem string    `json:"problem,omitempty"`
	Run     UpdateRun `json:"run"`
}

// UpdateOffer is an integration with a newer version.
type UpdateOffer struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
	// Systems are the names of the connected systems that use it.
	Systems []string `json:"systems,omitempty"`
}

// Why an integration stays as it is.
const (
	StaysNeedsNewer = "needs_newer" // its newer version needs a newer incentru
	StaysWithdrawn  = "withdrawn"   // its version was withdrawn, and there is no newer one
	StaysChosen     = "chosen"      // its version was asked for by its number
)

// UpdateStay is an integration that stays as it is.
type UpdateStay struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Why     string `json:"why"`
	// Newer is the newer version there is, if any, and Reason why the maker withdrew Version, if they did.
	Newer  string `json:"newer,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// The states of an UpdateRun.
const (
	UpdateRunning = "updating" // integrations are being updated
	UpdateTesting = "testing"  // the systems that use them are being tested
	UpdateDone    = "done"
)

// UpdateRun is one press of "Update everything".
type UpdateRun struct {
	State string `json:"state,omitempty"`
	// At is the number of the integration being updated, Of how many there are, and Name its name.
	At   int    `json:"at,omitempty"`
	Of   int    `json:"of,omitempty"`
	Name string `json:"name,omitempty"`
	// Done are those updated, and Failed those that could not be.
	Done   []UpdateOffer  `json:"done"`
	Failed []UpdateFailed `json:"failed"`
	// Broken are the connected systems that did not pass their test after the update.
	Broken []string `json:"broken"`
	// Problem says why nothing could be updated at all.
	Problem string `json:"problem,omitempty"`
}

// UpdateFailed is an integration that could not be updated, and why.
type UpdateFailed struct {
	UpdateOffer
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

func (s *Server) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/integrations/updates", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (UpdatesView, error) {
			return s.ops.IntegrationUpdates(r.Context(), r.URL.Query().Get("refresh") == "1")
		}))
	})
	mux.HandleFunc("POST /api/integrations/updates", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (UpdateRun, error) { return s.ops.UpdateIntegrations(r.Context(), in.Key) }))
		}
	})
	mux.HandleFunc("GET /api/integrations/updates/run", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (UpdateRun, error) { return s.ops.UpdateRun(r.Context()) }))
	})
	mux.HandleFunc("DELETE /api/integrations/updates/run", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.ForgetUpdateRun(r.Context()) }))
	})
}
