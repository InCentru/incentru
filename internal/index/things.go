// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
)

// ThingRef names a group or record of the connection conn without saying anything about it: ids
// can hold names, such as a file's path, and a ref may stand in an address.
func ThingRef(conn, kind, id string) string {
	sum := sha256.Sum256([]byte(conn + "\x00" + kind + "\x00" + id))
	return hex.EncodeToString(sum[:])[:16]
}

// EntryRef is the ThingRef of a record of the index entry entry: the record's Entry.
func EntryRef(conn, kind, entry, id string) string {
	if entry == "" {
		return ThingRef(conn, kind, id)
	}
	sum := sha256.Sum256([]byte(conn + "\x00" + kind + "\x00" + entry + "\x00" + id))
	return hex.EncodeToString(sum[:])[:16]
}

// lookups are the maps the pages of people and things need. A search never needs them, so they
// are built at first use.
type lookups struct {
	once   sync.Once
	things map[string]entry
	// byThing is a record's ref by conn + "\x00" + kind + "\x00" + id, for links, which name a
	// kind only: the first entry of the kind wins.
	byThing map[string]string
	byID    map[string]*Person // conn + "\x00" + lower-case account id
	byEmail map[string]*Person
	byLogin map[string]*Person // conn + "\x00" + lower-case login
}

func (s *Searcher) lookup() *lookups {
	l := &s.lookups
	l.once.Do(func() {
		l.things, l.byThing = map[string]entry{}, map[string]string{}
		l.byID, l.byEmail, l.byLogin = map[string]*Person{}, map[string]*Person{}, map[string]*Person{}
		for _, e := range s.entries {
			switch {
			case e.group != nil:
				l.things[ThingRef(e.snap.Conn, KindGroup, e.group.ID)] = e
			case e.record != nil:
				ref := EntryRef(e.snap.Conn, e.kind, e.record.Entry, e.record.ID)
				l.things[ref] = e
				k := e.snap.Conn + "\x00" + e.kind + "\x00" + e.record.ID
				if old, ok := l.byThing[k]; !ok || (e.record.Entry == "" && l.things[old].record.Entry != "") {
					l.byThing[k] = ref
				}
			case e.person != nil:
				for _, r := range e.person.Accounts {
					l.byID[r.Snap.Conn+"\x00"+strings.ToLower(r.Account.ID)] = e.person
					for _, m := range r.Account.AllEmails() {
						l.byEmail[m] = e.person
					}
					if login := strings.ToLower(strings.TrimSpace(r.Account.Login)); login != "" {
						l.byLogin[r.Snap.Conn+"\x00"+login] = e.person
					}
				}
			}
		}
	})
	return l
}

// Thing is the group or record with the ThingRef ref, and its snapshot; all are nil when there
// is none.
func (s *Searcher) Thing(ref string) (*Snapshot, *Group, *Record) {
	e := s.lookup().things[ref]
	return e.snap, e.group, e.record
}

// ThingByID is the ref of the record of kind with id in the connection conn, as a link names it,
// or "" when the index has none.
func (s *Searcher) ThingByID(conn, kind, id string) string {
	return s.lookup().byThing[conn+"\x00"+kind+"\x00"+id]
}

// PersonFor is the person a value in snap points at: the id of an account in the same system, an
// email address in any system, or a login in the same system. It is nil when nobody fits.
func (s *Searcher) PersonFor(snap *Snapshot, value string) *Person {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" {
		return nil
	}
	l := s.lookup()
	if p := l.byID[snap.Conn+"\x00"+v]; p != nil {
		return p
	}
	if p := l.byEmail[v]; p != nil {
		return p
	}
	return l.byLogin[snap.Conn+"\x00"+v]
}
