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

// lookups are the maps the pages of people and things need. A search never needs them, so they
// are built at first use.
type lookups struct {
	once    sync.Once
	things  map[string]entry
	byID    map[string]*Person // conn + "\x00" + lower-case account id
	byEmail map[string]*Person
	byLogin map[string]*Person // conn + "\x00" + lower-case login
}

func (s *Searcher) lookup() *lookups {
	l := &s.lookups
	l.once.Do(func() {
		l.things = map[string]entry{}
		l.byID, l.byEmail, l.byLogin = map[string]*Person{}, map[string]*Person{}, map[string]*Person{}
		for _, e := range s.entries {
			switch {
			case e.group != nil:
				l.things[ThingRef(e.snap.Conn, KindGroup, e.group.ID)] = e
			case e.record != nil:
				l.things[ThingRef(e.snap.Conn, e.kind, e.record.ID)] = e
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
