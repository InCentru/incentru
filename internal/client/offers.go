// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"

	"github.com/InCentru/incentru/internal/connector"
)

// The kinds of things that can be offered to everybody.
const (
	OfferAction = "action"
	OfferTask   = "task"
)

// OfferOps makes the files in which a person offers an action or a task to everybody.
type OfferOps interface {
	// Offer is what would leave this computer. It sends and keeps nothing.
	Offer(ctx context.Context, ask OfferAsk) (Offer, error)
}

// OfferAsk is what to offer: a task the person made by its id, or an action they added as
// "<system>:<action>".
type OfferAsk struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// Texts are the person's own wording of texts of the offer, by OfferText.Path.
	Texts map[string]string `json:"texts"`
}

// Offer is what would leave the computer, and what still keeps it from leaving.
type Offer struct {
	Title string `json:"title"`
	// Action or Look says in words what is offered.
	Action *connector.Plain `json:"action,omitempty"`
	Look   *OwnTaskLook     `json:"look,omitempty"`
	Texts  []OfferText      `json:"texts"`
	Values []OfferValue     `json:"values"`
	// LeftOut are suggested values that held a detail and are not in the file.
	LeftOut []string `json:"left_out"`
	// Asked is what whoever adds the task is asked for, because its value is the person's own.
	Asked []string `json:"asked"`
	// Tested and Untested are the titles of the actions with and without a test in the file.
	Tested   []string `json:"tested"`
	Untested []string `json:"untested"`
	Problems []string `json:"problems"`
	// Path is where the file goes in the repository, and Name what it is called once saved. File
	// and Address, the page of the repository to send it from, are empty while anything keeps the
	// offer from leaving. Paste says the address does not hold the file.
	Path    string `json:"path"`
	Name    string `json:"name"`
	File    string `json:"file,omitempty"`
	Address string `json:"address,omitempty"`
	Paste   bool   `json:"paste,omitempty"`
}

// OfferText is a text of the offer the person can word otherwise.
type OfferText struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	// Of is the title of the action it is of, when that is not the one offered.
	Of       string   `json:"of,omitempty"`
	Value    string   `json:"value"`
	Most     int      `json:"most"`
	Problems []string `json:"problems"`
	// Look are the words in it that are also the name of somebody or something here.
	Look []string `json:"look"`
}

// OfferValue is a fixed value in the offer, which only the person can tell about.
type OfferValue struct {
	Path  string `json:"path"`
	Value string `json:"value"`
	Look  bool   `json:"look,omitempty"`
}

func (s *Server) offerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/offers", func(w http.ResponseWriter, r *http.Request) {
		var in OfferAsk
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (Offer, error) { return s.ops.Offer(r.Context(), in) }))
	})
}
