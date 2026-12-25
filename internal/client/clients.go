// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
)

// ClientOps are who the person looks after systems for, and adding many websites at once.
type ClientOps interface {
	Clients(ctx context.Context) ([]CustomerView, error)
	AddClient(ctx context.Context, edit CustomerEdit) (CustomerView, error)
	SetClient(ctx context.Context, id string, edit CustomerEdit) (CustomerView, error)
	// RemoveClient removes a client. Its systems stay, under no client.
	RemoveClient(ctx context.Context, id string) error
	// SetClientSystems puts exactly the systems with these names under the client.
	SetClientSystems(ctx context.Context, id string, systems []string) (CustomerView, error)
	// ReadSites reads a list of websites and says what adding each would do. Nothing is saved, and
	// no website is asked.
	ReadSites(ctx context.Context, file SitesFile) (SitesDraft, error)
	// AddSites adds the websites in the rows that are ready, all at once.
	AddSites(ctx context.Context, req SitesRequest) (SitesAdded, error)
}

// CustomerView is a client the person looks after systems for.
type CustomerView struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Emails []string `json:"emails"`
	// Systems are the names of the systems under the client.
	Systems []string `json:"systems"`
}

// CustomerEdit is a client's name and the addresses its reports go to.
type CustomerEdit struct {
	Name   string   `json:"name"`
	Emails []string `json:"emails"`
}

// SitesFile is a list of websites: the bytes of a spreadsheet as base64, or pasted text.
type SitesFile struct {
	Name string `json:"name,omitempty"`
	Data string `json:"data,omitempty"`
	Text string `json:"text,omitempty"`
	// Sheet is the sheet to read, or "" for the first with rows.
	Sheet string `json:"sheet,omitempty"`
}

// The states of a row of a list of websites.
const (
	SiteReady  = "ready"
	SiteExists = "exists" // a system watches the address already
	SiteTwice  = "twice"  // the address is in the list before
	SiteWrong  = "wrong"
)

// SiteRow is one website of a list.
type SiteRow struct {
	N       int    `json:"n"`
	Address string `json:"address"`
	// Name is the name the system gets.
	Name string `json:"name"`
	// Client is the name of the client it goes under, or "".
	Client string `json:"client"`
	Email  string `json:"email,omitempty"`
	State  string `json:"state"`
	// Why says what is wrong, or which system watches the address already.
	Why string `json:"why,omitempty"`
}

// SitesDraft is a list of websites as it was read.
type SitesDraft struct {
	Sheets []string  `json:"sheets"`
	Sheet  string    `json:"sheet"`
	Rows   []SiteRow `json:"rows"`
}

// SitesRequest is what the person chose to add.
type SitesRequest struct {
	Rows []SiteRow `json:"rows"`
	// Client is the name of the client for the rows that name none, or "".
	Client string `json:"client,omitempty"`
}

// SitesAdded is what was added.
type SitesAdded struct {
	// Added are the names of the systems added, and Clients those of the clients created for them.
	Added   []string `json:"added"`
	Clients []string `json:"clients"`
	// Left are the rows that were not added, each with why.
	Left []SiteRow `json:"left"`
}

func (s *Server) clientRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/clients", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]CustomerView, error) { return s.ops.Clients(r.Context()) }))
	})
	mux.HandleFunc("POST /api/clients", func(w http.ResponseWriter, r *http.Request) {
		var in CustomerEdit
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (CustomerView, error) { return s.ops.AddClient(r.Context(), in) }))
	})
	mux.HandleFunc("PUT /api/clients/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in CustomerEdit
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (CustomerView, error) { return s.ops.SetClient(r.Context(), r.PathValue("id"), in) }))
	})
	mux.HandleFunc("DELETE /api/clients/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (map[string]bool, error) {
			return map[string]bool{"removed": true}, s.ops.RemoveClient(r.Context(), r.PathValue("id"))
		}))
	})
	mux.HandleFunc("PUT /api/clients/{id}/systems", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Systems []string `json:"systems"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (CustomerView, error) {
			return s.ops.SetClientSystems(r.Context(), r.PathValue("id"), in.Systems)
		}))
	})
	mux.HandleFunc("POST /api/sites/read", func(w http.ResponseWriter, r *http.Request) {
		var in SitesFile
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (SitesDraft, error) { return s.ops.ReadSites(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/sites", func(w http.ResponseWriter, r *http.Request) {
		var in SitesRequest
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (SitesAdded, error) { return s.ops.AddSites(r.Context(), in) }))
	})
}
