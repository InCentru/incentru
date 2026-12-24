// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package access

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/secrets"
)

// ReviewDir is the directory of the access reviews in the state directory.
const ReviewDir = "access-reviews"

// The marks an account gets in a review.
const (
	Keep   = "keep"
	Remove = "remove"
)

// Errors of the reviews.
var (
	ErrNoReview = errors.New("no such access review")
	ErrFinished = errors.New("the access review is finished")
	ErrNobody   = errors.New("nobody to review")
)

// Unmarked is the error of finishing a review while N accounts have no mark.
type Unmarked struct{ N int }

func (e *Unmarked) Error() string { return fmt.Sprintf("%d accounts have no mark", e.N) }

// Review is who had access when it was made. It never changes.
type Review struct {
	Head
	// NotSaid are the systems that did not say, of some accounts, what the filter asks.
	NotSaid []NotSaid   `json:"not_said,omitempty"`
	Rows    []ReviewRow `json:"rows"`
}

// Head says what a review is about.
type Head struct {
	ID   string    `json:"id"`
	Made time.Time `json:"made"`
	// Filter is one of Filters, or "" for everyone; Systems are the names of the systems
	// looked at, none for all.
	Filter  string   `json:"filter,omitempty"`
	Systems []string `json:"systems,omitempty"`
	// Main is the name of the main list of people, and Whole says it was read to its end.
	Main  string `json:"main,omitempty"`
	Whole bool   `json:"whole,omitempty"`
	// Routine says a routine made it.
	Routine  bool `json:"routine,omitempty"`
	People   int  `json:"people"`
	Accounts int  `json:"accounts"`
}

// ReviewRow is one person of a review.
type ReviewRow struct {
	Person   string          `json:"person"`
	Name     string          `json:"name"`
	Email    string          `json:"email,omitempty"`
	Left     string          `json:"left,omitempty"`
	LeftAt   time.Time       `json:"left_at,omitzero"`
	Domain   string          `json:"domain,omitempty"`
	Accounts []ReviewAccount `json:"accounts"`
}

// ReviewAccount is an account to keep or to take away. On, Admin and TwoStep are nil when the
// system did not say.
type ReviewAccount struct {
	Key        string    `json:"key"`
	Conn       string    `json:"conn"`
	System     string    `json:"system"`
	Login      string    `json:"login,omitempty"`
	On         *bool     `json:"on,omitempty"`
	Admin      *bool     `json:"admin,omitempty"`
	AdminBy    string    `json:"admin_by,omitempty"`
	TwoStep    *bool     `json:"two_step,omitempty"`
	LastSignIn time.Time `json:"last_sign_in,omitzero"`
	Outside    bool      `json:"outside,omitempty"`
}

// Marks are what the person said of the accounts of a review.
type Marks struct {
	Head Head `json:"head"`
	// Marks are Keep or Remove by account key.
	Marks map[string]string `json:"marks,omitempty"`
	// Hand are the accounts to remove that the person ticked as removed by hand.
	Hand map[string]bool `json:"hand,omitempty"`
	// Finished is when every account was marked and the person said so; By is their name, when
	// they gave it.
	Finished time.Time `json:"finished,omitzero"`
	By       string    `json:"by,omitempty"`
}

// Count is how many accounts have the mark.
func (m *Marks) Count(mark string) int {
	n := 0
	for _, x := range m.Marks {
		if x == mark {
			n++
		}
	}
	return n
}

// NewReview is a review of the accounts q finds: those the filter looks for, of the people it
// picks. An account that is turned off is not among them.
func (t *Table) NewReview(q Query) (*Review, error) {
	q.Text = ""
	return t.picture(q, false)
}

// List is the table as q picks it, in the form of a review: the people with all their accounts,
// those turned off too.
func (t *Table) List(q Query) (*Review, error) { return t.picture(q, true) }

func (t *Table) picture(q Query, all bool) (*Review, error) {
	q.Offset, q.Limit = 0, 0
	p := t.Find(q)
	r := &Review{Head: Head{ID: copies.NewID(), Made: q.Now.UTC(), Filter: q.Filter, Whole: t.Whole}, NotSaid: p.NotSaid}
	if t.Main != nil {
		r.Main = t.Main.Name
	}
	for _, s := range t.Systems {
		if slices.Contains(q.Systems, s.ID) {
			r.Systems = append(r.Systems, s.Name)
		}
	}
	for _, x := range p.Rows {
		row := ReviewRow{Person: x.Person.ID, Name: x.Person.Name, Email: x.Person.Email, Left: x.Left, LeftAt: x.LeftAt, Domain: x.Domain}
		off := x.offSomewhere()
		for i := range x.Cells {
			c := &x.Cells[i]
			if c.Outside && !q.Outside || len(q.Systems) > 0 && !slices.Contains(q.Systems, c.Snap.Conn) {
				continue
			}
			if !all && (!c.usable() || !t.hit(q.Filter, x, c, off, q.Now.Add(-UnusedAfter))) {
				continue
			}
			login := c.Account.Login
			if login == "" {
				login = c.Account.Email
			}
			row.Accounts = append(row.Accounts, ReviewAccount{Key: c.Key(), Conn: c.Snap.Conn, System: c.Snap.ConnName, Login: login,
				On: c.On, Admin: c.Admin, AdminBy: c.AdminBy, TwoStep: c.Account.TwoStep, LastSignIn: c.Account.LastSignIn, Outside: c.Outside})
		}
		if len(row.Accounts) > 0 {
			r.Rows = append(r.Rows, row)
			r.Accounts += len(row.Accounts)
		}
	}
	r.People = len(r.Rows)
	if r.People == 0 {
		return nil, ErrNobody
	}
	return r, nil
}

// Matches says the person's name, address or a login holds every word of the text.
func (r *ReviewRow) Matches(text string) bool {
	var b strings.Builder
	b.WriteString(r.Name + "\n" + r.Email)
	for i := range r.Accounts {
		b.WriteString("\n" + r.Accounts[i].Login)
	}
	all := index.Fold(b.String())
	for _, w := range strings.Fields(index.Fold(text)) {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return true
}

// Reviews keeps the access reviews of this computer. Each has two files encrypted under the
// node key: the accounts, written once, and the marks.
type Reviews struct {
	// State is the node's state directory.
	State string
	Env   *secrets.Envelope
}

func (s *Reviews) dir() string { return filepath.Join(s.State, ReviewDir) }

const marksExt = ".marks"

func (s *Reviews) write(name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	ref, err := s.Env.Put("incentru-access-review:"+name, buf.String())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), name, []byte(ref), 0o600)
}

func (s *Reviews) read(id, ext string, v any) error {
	if !copies.ValidID(id) {
		return ErrNoReview
	}
	b, err := os.ReadFile(filepath.Join(s.dir(), id+ext))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNoReview
	}
	if err != nil {
		return err
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	if name != "incentru-access-review:"+id+ext {
		return errors.New("the access review's file belongs elsewhere")
	}
	zr, err := gzip.NewReader(strings.NewReader(plain))
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// Add keeps a new review.
func (s *Reviews) Add(r *Review) error {
	if err := s.write(r.ID, r); err != nil {
		return err
	}
	return s.write(r.ID+marksExt, &Marks{Head: r.Head})
}

// Load reads a review.
func (s *Reviews) Load(id string) (*Review, error) {
	r := &Review{}
	return r, s.read(id, "", r)
}

// Marks reads the marks of a review.
func (s *Reviews) Marks(id string) (*Marks, error) {
	m := &Marks{}
	return m, s.read(id, marksExt, m)
}

// List gives the marks of every review, newest first. One that cannot be read is skipped.
func (s *Reviews) List() ([]*Marks, error) {
	entries, err := os.ReadDir(s.dir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Marks
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), marksExt); ok {
			if m, err := s.Marks(id); err == nil {
				out = append(out, m)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *Marks) int { return b.Head.Made.Compare(a.Head.Made) })
	return out, nil
}

func (s *Reviews) update(id string, f func(*Marks) error) error {
	if !copies.ValidID(id) {
		return ErrNoReview
	}
	if _, err := os.Stat(filepath.Join(s.dir(), id+marksExt)); err != nil {
		return ErrNoReview
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir(), "lock"))
	if err != nil {
		return err
	}
	defer unlock()
	m, err := s.Marks(id)
	if err != nil {
		return err
	}
	if err := f(m); err != nil {
		return err
	}
	return s.write(id+marksExt, m)
}

// keys are the accounts of the review.
func (r *Review) keys() map[string]bool {
	out := make(map[string]bool, r.Accounts)
	for i := range r.Rows {
		for j := range r.Rows[i].Accounts {
			out[r.Rows[i].Accounts[j].Key] = true
		}
	}
	return out
}

// Mark sets marks by account key; "" takes one away. A key that is not in the review is left out.
func (s *Reviews) Mark(id string, marks map[string]string) error {
	r, err := s.Load(id)
	if err != nil {
		return err
	}
	in := r.keys()
	return s.update(id, func(m *Marks) error {
		if !m.Finished.IsZero() {
			return ErrFinished
		}
		if m.Marks == nil {
			m.Marks = map[string]string{}
		}
		for k, x := range marks {
			switch {
			case !in[k]:
			case x == Keep || x == Remove:
				m.Marks[k] = x
			case x == "":
				delete(m.Marks, k)
			}
		}
		return nil
	})
}

// Finish ends the review, once every account has a mark. The marks stay as they are then.
func (s *Reviews) Finish(id, by string, now time.Time) error {
	return s.update(id, func(m *Marks) error {
		if !m.Finished.IsZero() {
			return ErrFinished
		}
		if n := m.Head.Accounts - len(m.Marks); n > 0 {
			return &Unmarked{n}
		}
		m.Finished, m.By = now.UTC(), strings.TrimSpace(by)
		return nil
	})
}

// ByHand notes that the person removed an account by hand, or takes the note back.
func (s *Reviews) ByHand(id, key string, done bool) error {
	return s.update(id, func(m *Marks) error {
		if m.Marks[key] != Remove {
			return ErrNoReview
		}
		if m.Hand == nil {
			m.Hand = map[string]bool{}
		}
		if done {
			m.Hand[key] = true
		} else {
			delete(m.Hand, key)
		}
		return nil
	})
}

// Delete forgets a review.
func (s *Reviews) Delete(id string) error {
	if !copies.ValidID(id) {
		return ErrNoReview
	}
	err := os.Remove(filepath.Join(s.dir(), id+marksExt))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNoReview
	}
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(s.dir(), id))
}
