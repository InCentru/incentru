// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package index keeps, on this machine, a list of the people, groups and records in each
// connection's system, so they can be found and compared without asking every system each time.
// Everything it keeps is encrypted with the node's key and never leaves the machine.
package index

import (
	"slices"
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
	// Off is true when the system says the account is turned off, and Admin when it says the
	// account has administrator rights. NotKnown names those of the two ("off", "admin") the
	// system says nothing about, whose false means nothing.
	Off      bool     `json:"off,omitempty"`
	Admin    bool     `json:"admin,omitempty"`
	NotKnown []string `json:"not_known,omitempty"`
	// Outside is whether the account is a customer's, a subscriber's or a contact's rather than
	// one of the organisation's own people, nil when the system does not say.
	Outside *bool `json:"outside,omitempty"`

	Groups []string `json:"groups,omitempty"`
	Roles  []string `json:"roles,omitempty"`
	// TwoStep is whether the account signs in with a second step, nil when the system does not say.
	TwoStep    *bool     `json:"two_step,omitempty"`
	LastSignIn time.Time `json:"last_sign_in,omitzero"`
	// Updated is when the account was last changed.
	Updated time.Time `json:"updated,omitzero"`
	URL     string    `json:"url,omitempty"`
	Facts   []Fact    `json:"facts,omitempty"`
	Kept
}

// Kept is what a snapshot keeps of a thing beside what it shows. A change of it is not noticed.
type Kept struct {
	// SyncedFrom names the system that keeps the thing's details by a sync of its own, "" when
	// nothing does. It is nil when the system does not say.
	SyncedFrom *string `json:"synced_from,omitempty"`
	// Empty are the labels of the facts the system says are empty. A fact that is neither there
	// nor among them is not known.
	Empty []string `json:"empty,omitempty"`
}

// On is whether the account is turned on, nil when the system does not say.
func (a *Account) On() *bool {
	if contains(a.NotKnown, "off") {
		return nil
	}
	on := !a.Off
	return &on
}

// AdminFlag is whether the system says the account has administrator rights, nil when it does
// not say.
func (a *Account) AdminFlag() *bool {
	if contains(a.NotKnown, "admin") {
		return nil
	}
	admin := a.Admin
	return &admin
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
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// Ref and Within are as in Record.
	Ref     string   `json:"ref,omitempty"`
	Within  string   `json:"within,omitempty"`
	Email   string   `json:"email,omitempty"`
	Members []string `json:"members,omitempty"`
	// Admin says the system tells that the group gives administrator rights.
	Admin bool `json:"admin,omitempty"`
	// Updated is when the group was last changed.
	Updated time.Time `json:"updated,omitzero"`
	URL     string    `json:"url,omitempty"`
	Facts   []Fact    `json:"facts,omitempty"`
	Kept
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
	// Ref is what the system's other calls name the thing by when that is neither its id nor its
	// title, such as an issue's number. It is not shown, and a change of it is not noticed.
	Ref string `json:"ref,omitempty"`
	// Within is what the thing is inside, such as an issue's repository: the value an action is sent
	// for that other thing. Like Ref, it is not shown, and a change of it is not noticed.
	Within string `json:"within,omitempty"`
	State  string `json:"state,omitempty"`
	// Open is whether the thing still needs something, nil when the system does not say.
	Open    *bool     `json:"open,omitempty"`
	Created time.Time `json:"created,omitzero"`
	Updated time.Time `json:"updated,omitzero"`
	URL     string    `json:"url,omitempty"`
	Facts   []Fact    `json:"facts,omitempty"`
	Links   []Link    `json:"links,omitempty"`
	// Key is what names the same thing in other systems, such as a serial number.
	Key string `json:"key,omitempty"`
	Kept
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

// snapFormat is the version of what a snapshot keeps of each thing. A snapshot of an older one
// is read in full again at the next refresh. Version 1 added NotKnown and Outside,
// version 2 an Outside that is false, version 3 Kept, Key and the Updated of people and groups.
const snapFormat = 3

// Snapshot is what one refresh found in one connection's system.
type Snapshot struct {
	Format    int    `json:"format,omitempty"`
	Conn      string `json:"conn"`
	ConnName  string `json:"conn_name"`
	Connector string `json:"connector"`
	// At is when the refresh started; LastFull when the last one did that left every list as whole
	// as the system gives it.
	At       time.Time `json:"at"`
	LastFull time.Time `json:"last_full,omitzero"`
	// Partial is set when the refresh stopped at the connection's size limit.
	Partial bool `json:"partial,omitempty"`
	// MembersUnread is set when the members of some groups are not known, or only as an earlier
	// refresh found them: the system refused them, or it has more groups than are asked about.
	MembersUnread bool      `json:"members_unread,omitempty"`
	Accounts      []Account `json:"accounts,omitempty"`
	Groups        []Group   `json:"groups,omitempty"`
	Records       []Record  `json:"records,omitempty"`
	// Labels name each kind as the connector does, such as "Tickets": the label of its first
	// entry when the module lists a kind more than once.
	Labels map[string]string `json:"labels,omitempty"`
	// Entries are the module's index entries, in order, with whether this refresh could read them.
	Entries []SnapshotEntry `json:"entries,omitempty"`

	// shows is set when only some of the kinds were kept, and tells which.
	shows func(kind, entry string, members bool) bool
	// found are the things laid over the list because the system named them when it was asked, by
	// thingKey, with when each was made.
	found map[string]time.Time
}

// SnapshotEntry is one entry of the module's index section.
type SnapshotEntry struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Unread is the error code, permission_denied or not_found, with which the system refused
	// this entry's list. The entry then keeps what the previous snapshot had of it. It is notRead
	// for an entry that was never read.
	Unread string `json:"unread,omitempty"`
	// Short says that the system gave only a part of the list and has more.
	Short bool `json:"short,omitempty"`
}

// notRead is the Unread of an entry no refresh has read yet, because another list or this one
// failed first.
const notRead = "not_read"

// EntryLabel is the label of the entry a record of kind came from: entry itself, or the kind's
// label for the first entry of a kind.
func (s *Snapshot) EntryLabel(kind, entry string) string {
	if entry != "" {
		return entry
	}
	return s.Labels[kind]
}

// upgrade makes a snapshot from before NotKnown say no more than it knows: a "no" it kept may
// have been no answer at all.
func (s *Snapshot) upgrade() {
	if s.Format >= 1 {
		return
	}
	for i := range s.Accounts {
		a := &s.Accounts[i]
		a.NotKnown = nil
		if !a.Off {
			a.NotKnown = append(a.NotKnown, "off")
		}
		if !a.Admin {
			a.NotKnown = append(a.NotKnown, "admin")
		}
	}
}

// PeopleWhole says the snapshot holds every person of the system: the list was read to its end
// at least once, was not cut at the size limit or by the system itself, and was not refused in the
// last refresh.
func (s *Snapshot) PeopleWhole() bool {
	e := s.entry(KindPerson, "")
	return !s.LastFull.IsZero() && !s.Partial && len(s.Accounts) > 0 && (e == nil || e.Unread == "") && !s.short(KindPerson)
}

// PeopleRead says whether the system's list of people was read, and whether the system refused it
// in the last refresh. A nil snapshot is one of a system that was never read.
func (s *Snapshot) PeopleRead() (read, refused bool) {
	if s == nil {
		return false, false
	}
	if len(s.Entries) == 0 {
		return s.lists(KindPerson, "") || len(s.Accounts) > 0, false
	}
	for _, e := range s.Entries {
		if e.Kind != KindPerson {
			continue
		}
		switch e.Unread {
		case "":
			read = true
		case notRead:
			return false, false
		default:
			return false, true
		}
	}
	return read, false
}

// GroupsWhole says the snapshot holds every person and every group of the system, and so all the
// groups someone is in: PeopleWhole holds, no list of groups was refused in the last refresh or
// cut by the system, and it read the members of each.
func (s *Snapshot) GroupsWhole() bool {
	return s.PeopleWhole() && !s.MembersUnread && !s.short(KindGroup) && !slices.ContainsFunc(s.Entries, func(e SnapshotEntry) bool {
		return e.Kind == KindGroup && e.Unread != ""
	})
}

// short says that the system gave only a part of a list of the kind.
func (s *Snapshot) short(kind string) bool {
	return slices.ContainsFunc(s.Entries, func(e SnapshotEntry) bool { return e.Kind == kind && e.Short })
}

// lists says whether the snapshot listed the entry (kind, entry), or was refused it.
func (s *Snapshot) lists(kind, entry string) bool {
	if len(s.Entries) == 0 {
		_, ok := s.Labels[kind]
		return ok && entry == ""
	}
	e := s.entry(kind, entry)
	return e != nil && e.Unread != notRead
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
