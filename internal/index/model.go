// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package index keeps, on this machine, a list of the people, groups and records in each
// connection's system, so they can be found and compared without asking every system each time.
// Everything it keeps is encrypted with the node's key and never leaves the machine.
package index

import (
	"strings"
	"time"
)

// Account is one person's account in one system.
type Account struct {
	ID     string   `json:"id"`
	Name   string   `json:"name,omitempty"`
	Email  string   `json:"email,omitempty"`
	Emails []string `json:"emails,omitempty"`
	Login  string   `json:"login,omitempty"`
	// Off is true when the system says the account is turned off.
	Off    bool     `json:"off,omitempty"`
	Admin  bool     `json:"admin,omitempty"`
	Groups []string `json:"groups,omitempty"`
	Roles  []string `json:"roles,omitempty"`
	// TwoStep is whether the account signs in with a second step, nil when the system does not say.
	TwoStep    *bool     `json:"two_step,omitempty"`
	LastSignIn time.Time `json:"last_sign_in,omitzero"`
	URL        string    `json:"url,omitempty"`
	Facts      []Fact    `json:"facts,omitempty"`
}

// AllEmails are the account's addresses, lower-case, without repeats.
func (a *Account) AllEmails() []string {
	var out []string
	for _, e := range append([]string{a.Email}, a.Emails...) {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" && strings.Contains(e, "@") && !contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// Group is a group in one system, with its members' emails, logins or ids as the system gives
// them.
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Email   string   `json:"email,omitempty"`
	Members []string `json:"members,omitempty"`
	// Admin says the system tells that the group gives administrator rights.
	Admin bool   `json:"admin,omitempty"`
	URL   string `json:"url,omitempty"`
	Facts []Fact `json:"facts,omitempty"`
}

// Record is a thing of any other kind in one system: a page, an order, a ticket, a file, a
// device and the like.
type Record struct {
	// Kind is one of contract.IndexKinds.
	Kind string `json:"kind"`
	// Entry is the label of the index entry the record came from when the module lists its kind
	// more than once and that entry is not the first of its kind; it is "" otherwise. A record is
	// known by its kind, entry and id.
	Entry string `json:"entry,omitempty"`
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	State string `json:"state,omitempty"`
	// Open is whether the thing still needs something, nil when the system does not say.
	Open    *bool     `json:"open,omitempty"`
	Created time.Time `json:"created,omitzero"`
	Updated time.Time `json:"updated,omitzero"`
	URL     string    `json:"url,omitempty"`
	Facts   []Fact    `json:"facts,omitempty"`
	Links   []Link    `json:"links,omitempty"`
}

// Fact is a labelled key fact, as text.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Link points at things of another kind: their ids in the same system, or for people their
// email addresses or logins.
type Link struct {
	Label  string   `json:"label"`
	Kind   string   `json:"kind"`
	Values []string `json:"values"`
}

// FactValue is the value of the fact labelled label, or "".
func FactValue(facts []Fact, label string) string {
	for _, f := range facts {
		if f.Label == label {
			return f.Value
		}
	}
	return ""
}

// Snapshot is what one refresh found in one connection's system.
type Snapshot struct {
	Conn      string `json:"conn"`
	ConnName  string `json:"conn_name"`
	Connector string `json:"connector"`
	// At is when the refresh started; LastFull when the last refresh that read everything did.
	At       time.Time `json:"at"`
	LastFull time.Time `json:"last_full,omitzero"`
	// Partial is set when the refresh stopped at the connection's size limit.
	Partial  bool      `json:"partial,omitempty"`
	Accounts []Account `json:"accounts,omitempty"`
	Groups   []Group   `json:"groups,omitempty"`
	Records  []Record  `json:"records,omitempty"`
	// Labels name each kind as the connector does, such as "Tickets": the label of its first
	// entry when the module lists a kind more than once.
	Labels map[string]string `json:"labels,omitempty"`
	// Entries are the module's index entries, in order, with whether this refresh could read them.
	Entries []SnapshotEntry `json:"entries,omitempty"`
}

// SnapshotEntry is one entry of the module's index section.
type SnapshotEntry struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Unread is the error code, permission_denied or not_found, with which the system refused
	// this entry's list. The entry then keeps what the previous snapshot had of it.
	Unread string `json:"unread,omitempty"`
}

// EntryLabel is the label of the entry a record of kind came from: entry itself, or the kind's
// label for the first entry of a kind.
func (s *Snapshot) EntryLabel(kind, entry string) string {
	if entry != "" {
		return entry
	}
	return s.Labels[kind]
}

// lists says whether the snapshot listed the entry (kind, entry).
func (s *Snapshot) lists(kind, entry string) bool {
	if len(s.Entries) == 0 {
		_, ok := s.Labels[kind]
		return ok && entry == ""
	}
	return s.entry(kind, entry) != nil
}

// entry is the snapshot's entry (kind, entry), or nil.
func (s *Snapshot) entry(kind, entry string) *SnapshotEntry {
	first := true
	for i := range s.Entries {
		e := &s.Entries[i]
		if e.Kind != kind {
			continue
		}
		if (first && entry == "") || (!first && e.Label == entry) {
			return e
		}
		first = false
	}
	return nil
}

// Size is how many entries the snapshot holds.
func (s *Snapshot) Size() int { return len(s.Accounts) + len(s.Groups) + len(s.Records) }

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
