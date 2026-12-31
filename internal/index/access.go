// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

const (
	accessFile   = "access"
	accessSecret = "incentru-index-access"
	// maxGone is how many people gone from the main list are remembered, the newest.
	maxGone = 10_000
)

// Access is what incentru remembers beside the systems' lists to tell who left and still has
// access. It is sealed, as the lists are.
type Access struct {
	// Main is the id of the connection the person chose as the main list of people, or "".
	Main string `json:"main,omitempty"`
	// Fine are the accounts the person said are fine as they are.
	Fine []FineAccount `json:"fine,omitempty"`
	// Gone are the people who were in a list that is, or may become, the main one, and are not
	// any more.
	Gone []GonePerson `json:"gone,omitempty"`
}

// FineAccount is an account that may stay as it is, for the reason it was found for.
type FineAccount struct {
	// Account is an AccountKey.
	Account string    `json:"account"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

// GonePerson is an account that is no longer in its system's list.
type GonePerson struct {
	Conn   string    `json:"conn"`
	ID     string    `json:"id"`
	Name   string    `json:"name,omitempty"`
	Emails []string  `json:"emails,omitempty"`
	Login  string    `json:"login,omitempty"`
	At     time.Time `json:"at"`
}

// Access reads what is remembered; it is empty when nothing is.
func (s *Store) Access() (*Access, error) {
	a := &Access{}
	b, err := os.ReadFile(filepath.Join(s.dir(), accessFile))
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.open(accessSecret, b, a); err != nil {
		return nil, err
	}
	return a, nil
}

// AccessStamp is when what is remembered last changed, or the zero time.
func (s *Store) AccessStamp() time.Time {
	info, err := os.Stat(filepath.Join(s.dir(), accessFile))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// updateAccess changes what is remembered. f says whether it changed anything.
func (s *Store) updateAccess(f func(*Access) bool) error {
	if err := s.ensure(); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir(), accessFile+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	a, err := s.Access()
	if err != nil {
		return err
	}
	if !f(a) {
		return nil
	}
	b, err := s.seal(accessSecret, a)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), accessFile, b, 0o600)
}

// SetMain makes the connection conn the main list of people; "" leaves the choice open. People
// the noticed changes saw leave conn before are remembered as gone from it.
func (s *Store) SetMain(conn string) error {
	var earlier []GonePerson
	if conn != "" {
		for _, e := range s.AllEvents(time.Time{}, time.Time{}) {
			if e.Conn == conn && e.Kind == Removed && e.Item.Kind == KindPerson {
				earlier = append(earlier, goneItem(e))
			}
		}
	}
	return s.updateAccess(func(a *Access) bool {
		changed := a.Main != conn
		a.Main = conn
		return a.addGone(earlier) || changed
	})
}

// SetFine says the account is fine as it is, for the reason given; with fine false it takes
// that back.
func (s *Store) SetFine(account, reason string, fine bool, now time.Time) error {
	return s.updateAccess(func(a *Access) bool {
		n := len(a.Fine)
		a.Fine = slices.DeleteFunc(a.Fine, func(f FineAccount) bool { return f.Account == account })
		if fine {
			a.Fine = append(a.Fine, FineAccount{Account: account, Reason: reason, At: now})
		}
		return fine || len(a.Fine) != n
	})
}

func goneItem(e Event) GonePerson {
	g := GonePerson{Conn: e.Conn, ID: e.Item.ID, Name: e.Item.Title, Login: e.Item.Login, At: e.Time}
	if e.Item.Email != "" {
		g.Emails = []string{strings.ToLower(e.Item.Email)}
	}
	return g
}

// addGone remembers the people of gone that are not there yet.
func (a *Access) addGone(gone []GonePerson) bool {
	type key struct{ conn, id string }
	have := make(map[key]bool, len(a.Gone))
	for _, g := range a.Gone {
		have[key{g.Conn, g.ID}] = true
	}
	n := len(a.Gone)
	for _, g := range gone {
		if k := (key{g.Conn, g.ID}); !have[k] {
			have[k] = true
			a.Gone = append(a.Gone, g)
		}
	}
	if len(a.Gone) == n {
		return false
	}
	slices.SortStableFunc(a.Gone, func(x, y GonePerson) int { return x.At.Compare(y.At) })
	a.Gone = a.Gone[max(0, len(a.Gone)-maxGone):]
	return true
}

// keepGone remembers the people of prev that next, c's newer list, no longer has, whoever
// removed them, and forgets those it has again. whole says next's people were read to the end:
// otherwise nobody is known to be gone. Customers and contacts are left out.
func (s *Store) keepGone(c Conn, prev, next *Snapshot, whole bool, now time.Time) error {
	if prev == nil || len(next.Accounts) == 0 {
		return nil
	}
	a, err := s.Access()
	if err != nil {
		return err
	}
	if !c.Directory && a.Main != c.ID {
		return nil
	}
	here := make(map[string]bool, len(next.Accounts))
	for i := range next.Accounts {
		here[next.Accounts[i].ID] = true
	}
	var gone []GonePerson
	for i := range prev.Accounts {
		if x := &prev.Accounts[i]; whole && !here[x.ID] && !prev.IsOutside(x, "") {
			gone = append(gone, GonePerson{Conn: c.ID, ID: x.ID, Name: x.Name, Emails: x.AllEmails(), Login: x.Login, At: now})
		}
	}
	back := func(g GonePerson) bool { return g.Conn == c.ID && here[g.ID] }
	if len(gone) == 0 && !slices.ContainsFunc(a.Gone, back) {
		return nil
	}
	return s.updateAccess(func(a *Access) bool {
		n := len(a.Gone)
		a.Gone = slices.DeleteFunc(a.Gone, back)
		cleared := len(a.Gone) != n
		return a.addGone(gone) || cleared
	})
}

// forgetAccess drops what is remembered of the connection conn.
func (s *Store) forgetAccess(conn string) error {
	return s.dropAccess(func(id string) bool { return id == conn })
}

// keepAccess drops what is remembered of every connection not in ids.
func (s *Store) keepAccess(ids map[string]bool) error {
	return s.dropAccess(func(id string) bool { return !ids[id] })
}

func (s *Store) dropAccess(gone func(conn string) bool) error {
	if err := s.dropPairs(gone); err != nil {
		return err
	}
	if s.AccessStamp().IsZero() {
		return nil
	}
	return s.updateAccess(func(a *Access) bool {
		changed := false
		if a.Main != "" && gone(a.Main) {
			a.Main, changed = "", true
		}
		n := len(a.Fine) + len(a.Gone)
		a.Fine = slices.DeleteFunc(a.Fine, func(f FineAccount) bool {
			conn, _, _ := strings.Cut(f.Account, "/")
			return gone(conn)
		})
		a.Gone = slices.DeleteFunc(a.Gone, func(g GonePerson) bool { return gone(g.Conn) })
		return changed || len(a.Fine)+len(a.Gone) != n
	})
}

// webmail are the domains anyone can have an address at, which say nothing about an
// organisation.
var webmail = []string{"gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com", "msn.com", "yahoo.com",
	"icloud.com", "me.com", "mac.com", "aol.com", "gmx.com", "gmx.net", "gmx.de", "web.de", "mail.com", "mail.ru",
	"yandex.ru", "yandex.com", "proton.me", "protonmail.com", "zoho.com", "qq.com", "163.com"}

// OwnDomain is the domain of the address, or "" when anyone can have an address there.
func OwnDomain(email string) string {
	_, d, ok := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	if !ok || slices.Contains(webmail, d) {
		return ""
	}
	return d
}

// outsideRoles are the roles systems give the people they serve, outsideLists what a module
// calls a list that holds only them.
var (
	outsideRoles = []string{"customer", "subscriber", "end-user"}
	outsideLists = []string{"customers", "contacts", "subscribers"}
)

// IsOutside says the account is a customer's, a subscriber's or a contact's rather than one of
// the organisation's own people. An administrator never is one. For anyone else the system's own
// answer counts; when it gives none, the account is one if it has no other role, or if it is in a
// shop or in a list of nothing else. category is the module's.
func (s *Snapshot) IsOutside(a *Account, category string) bool {
	if a.Admin {
		return false
	}
	if a.Outside != nil {
		return *a.Outside
	}
	if strings.EqualFold(category, "shop") || slices.Contains(outsideLists, strings.ToLower(s.Labels[KindPerson])) {
		return true
	}
	return len(a.Roles) > 0 && !slices.ContainsFunc(a.Roles, func(r string) bool {
		return !slices.Contains(outsideRoles, strings.ToLower(strings.TrimSpace(r)))
	})
}
