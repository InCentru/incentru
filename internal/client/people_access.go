// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"
)

// PeopleAccessOps are what the Client asks about who has access to what.
type PeopleAccessOps interface {
	// PeopleAccess is a page of the table of people and their accounts.
	PeopleAccess(ctx context.Context, q PeopleAccessQuery) (PeopleAccessView, error)
	// SetMainList makes a system the main list of people; "" leaves the choice to incentru.
	SetMainList(ctx context.Context, system string) error
	// SetAccessFine says that an account of someone who left may stay as it is, or takes that
	// back.
	SetAccessFine(ctx context.Context, edit AccessFineEdit) error
}

// PeopleAccessQuery picks rows of the table. It travels in a request's body, never in its
// address, which logs and histories keep.
type PeopleAccessQuery struct {
	// Filter is one of the filters' keys, or "" for everyone.
	Filter string `json:"filter,omitempty"`
	Text   string `json:"text,omitempty"`
	// Systems are the names of the systems looked at; none means all.
	Systems []string `json:"systems,omitempty"`
	// Outside takes in customers, subscribers and contacts too.
	Outside bool `json:"outside,omitempty"`
	Offset  int  `json:"offset,omitempty"`
	// Limit is the most rows given; 0 means 100.
	Limit int `json:"limit,omitempty"`
}

// PeopleAccessView is a page of the table.
type PeopleAccessView struct {
	// Main is the main list of people, or null when the person has to choose one.
	Main *MainList `json:"main"`
	// Systems are the table's columns, the main list first.
	Systems []PeopleSystem `json:"systems"`
	Filters []AccessFilter `json:"filters"`
	Rows    []AccessRow    `json:"rows"`
	// Total is how many rows match, and Everyone how many people there are.
	Total    int `json:"total"`
	Everyone int `json:"everyone"`
	// NotSaid are the systems that do not say, of some accounts, what the filter asks.
	NotSaid []AccessNotSaid `json:"not_said"`
	// Fine are the accounts of people who left that someone said may stay.
	Fine []AccessFine `json:"fine"`
	// Filling is set while a system is listed for the first time.
	Filling bool `json:"filling"`
}

// MainList is the main list of people.
type MainList struct {
	System string `json:"system"`
	// Chosen says the person chose it; otherwise it is the only system that can be it.
	Chosen bool `json:"chosen"`
	// Whole says it was read to its end. Until then nobody is said to be missing from it.
	Whole bool `json:"whole"`
}

// PeopleSystem is a system with people.
type PeopleSystem struct {
	System    string `json:"system"`
	Connector string `json:"connector"`
	People    int    `json:"people"`
	// Own is how many of them are not a customer's, a subscriber's or a contact's.
	Own int `json:"own"`
	// Unsaid is what the system says of none of its accounts: on, admin, two_step or
	// last_sign_in; other_admins when only a group or a role tells who is an administrator.
	Unsaid []string `json:"unsaid,omitempty"`
}

// AccessFilter is a filter and how many people it finds. Ready is false when it needs a main
// list of people that is not there, or not whole. Known is false when no system says what it
// asks, so its count means nothing.
type AccessFilter struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
	Ready bool   `json:"ready"`
	Known bool   `json:"known"`
}

// AccessRow is one person.
type AccessRow struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	// Left is why the person is taken to have left (off, removed or missing), or "", and Words
	// say it in a sentence.
	Left  string       `json:"left,omitempty"`
	Words string       `json:"words,omitempty"`
	Cells []AccessCell `json:"cells"`
	// Maybe are people in the main list with the same name, who may be the same person.
	Maybe []FindItem `json:"maybe,omitempty"`
}

// AccessCell is one of a person's accounts. On, Admin and TwoStep are null, and LastSignIn is
// left out, when the system does not say.
type AccessCell struct {
	System string `json:"system"`
	// Account names the account for SetAccessFine.
	Account string `json:"account"`
	Login   string `json:"login,omitempty"`
	On      *bool  `json:"on"`
	Admin   *bool  `json:"admin"`
	// AdminBy is the group or role that makes the person an administrator.
	AdminBy    string    `json:"admin_by,omitempty"`
	TwoStep    *bool     `json:"two_step"`
	LastSignIn time.Time `json:"last_sign_in,omitzero"`
	Outside    bool      `json:"outside,omitempty"`
	Left       bool      `json:"left,omitempty"`
	Fine       bool      `json:"fine,omitempty"`
	// Found says the account is why the filter shows the person.
	Found bool `json:"found,omitempty"`
}

// AccessNotSaid is a system that does not say something of Count of its Of accounts.
type AccessNotSaid struct {
	System string `json:"system"`
	Count  int    `json:"count"`
	Of     int    `json:"of"`
}

// AccessFine is an account that may stay though its owner left.
type AccessFine struct {
	Account string `json:"account"`
	System  string `json:"system"`
	Person  string `json:"person"`
	Name    string `json:"name"`
	Words   string `json:"words"`
}

// AccessFineEdit says an account may stay, for the reason it was found for.
type AccessFineEdit struct {
	Account string `json:"account"`
	Reason  string `json:"reason"`
	Fine    bool   `json:"fine"`
}

func (s *Server) peopleAccessRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/access", func(w http.ResponseWriter, r *http.Request) {
		var q PeopleAccessQuery
		if r.ContentLength != 0 && !decode(w, r, &q) {
			return
		}
		answer(w, s, call(func() (PeopleAccessView, error) { return s.ops.PeopleAccess(r.Context(), q) }))
	})
	mux.HandleFunc("PUT /api/access/main", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			System string `json:"system"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.SetMainList(r.Context(), in.System) }))
	})
	mux.HandleFunc("POST /api/access/fine", func(w http.ResponseWriter, r *http.Request) {
		var in AccessFineEdit
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.SetAccessFine(r.Context(), in) }))
	})
}
