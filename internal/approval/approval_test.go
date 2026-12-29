// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newStore(t *testing.T) (*Store, *clock, string) {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	c := &clock{t: time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)}
	s, err := New(dir, env, c.now)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, dir
}

func sample(session string) Change {
	return Change{Session: session, AITool: "Example AI", Tool: "modify_directory", Connection: "directory",
		Action: "modify", Input: `{"dn":"[person 1]"}`, Values: map[string]any{"[person 1]": "uid=ada,dc=example,dc=org"}}
}

func TestAddGet(t *testing.T) {
	s, _, _ := newStore(t)
	session := NewID()
	c, err := s.Add(sample(session))
	if err != nil {
		t.Fatal(err)
	}
	if !ValidID(c.ID) || c.State != Pending || !c.Expires.Equal(c.Requested.Add(Expiry)) {
		t.Fatalf("added %+v", c)
	}
	got, err := s.Get(session, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Input != c.Input || got.Values["[person 1]"] != "uid=ada,dc=example,dc=org" {
		t.Fatalf("got %+v", got)
	}
	if found, err := s.Find(c.ID); err != nil || found.Session != session {
		t.Fatalf("find: %+v %v", found, err)
	}
	if _, err := s.Get(NewID(), c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other session: %v", err)
	}
}

func TestMovedFileFails(t *testing.T) {
	s, _, dir := newStore(t)
	a, b := NewID(), NewID()
	c, err := s.Add(sample(a))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, Dir, b), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, Dir, a, c.ID+".json"), filepath.Join(dir, Dir, b, c.ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(b, c.ID); err == nil {
		t.Fatal("a change moved to another session was read")
	}
}

func TestDecideOnceThenUseOnce(t *testing.T) {
	s, clk, _ := newStore(t)
	session := NewID()
	c, _ := s.Add(sample(session))
	if _, err := s.Use(session, c.ID); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("use before approval: %v", err)
	}
	clk.t = clk.t.Add(time.Minute)
	d, err := s.Decide(c.ID, true, "")
	if err != nil || d.State != Approved || !d.Expires.Equal(clk.t.Add(Expiry)) {
		t.Fatalf("decide: %+v %v", d, err)
	}
	if _, err := s.Decide(c.ID, false, ""); !errors.Is(err, ErrDecided) {
		t.Fatalf("second decision: %v", err)
	}
	if u, err := s.Use(session, c.ID); err != nil || u.State != Used {
		t.Fatalf("use: %+v %v", u, err)
	}
	if _, err := s.Use(session, c.ID); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("second use: %v", err)
	}
}

func TestRejected(t *testing.T) {
	s, _, _ := newStore(t)
	session := NewID()
	c, _ := s.Add(sample(session))
	if d, err := s.Decide(c.ID, false, ""); err != nil || d.State != Rejected {
		t.Fatalf("reject: %+v %v", d, err)
	}
	if _, err := s.Use(session, c.ID); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("use after reject: %v", err)
	}
}

func TestExpiry(t *testing.T) {
	s, clk, _ := newStore(t)
	session := NewID()
	c, _ := s.Add(sample(session))
	clk.t = clk.t.Add(Expiry)
	if _, err := s.Decide(c.ID, true, ""); !errors.Is(err, ErrExpired) {
		t.Fatalf("decide after expiry: %v", err)
	}
	gone, err := s.Sweep()
	if err != nil || len(gone) != 1 || gone[0].ID != c.ID {
		t.Fatalf("sweep: %+v %v", gone, err)
	}
	if gone, _ := s.Sweep(); len(gone) != 0 {
		t.Fatalf("expired twice: %+v", gone)
	}
	if _, err := s.Get(session, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after sweep: %v", err)
	}

	// An approval not used in time expires too.
	c, _ = s.Add(sample(session))
	if _, err := s.Decide(c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(Expiry)
	if _, err := s.Use(session, c.ID); !errors.Is(err, ErrExpired) {
		t.Fatalf("use after expiry: %v", err)
	}
}

func TestSweepKeepsRecentDecisions(t *testing.T) {
	s, clk, _ := newStore(t)
	session := NewID()
	c, _ := s.Add(sample(session))
	if _, err := s.Decide(c.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(time.Hour)
	if gone, _ := s.Sweep(); len(gone) != 0 {
		t.Fatalf("a decided change expired: %+v", gone)
	}
	if list, _ := s.List(); len(list) != 1 {
		t.Fatalf("list: %+v", list)
	}
	clk.t = clk.t.Add(keepDecided)
	if gone, _ := s.Sweep(); len(gone) != 0 {
		t.Fatalf("an old decided change was logged as expired: %+v", gone)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Fatalf("old change kept: %+v", list)
	}
}

func TestRejectionKeepsReasonAndPreview(t *testing.T) {
	s, _, _ := newStore(t)
	session := NewID()
	in := sample(session)
	in.Preview = &Preview{Summary: "Unlock an account", Target: "<person_1>", Undo: "yes",
		Rows: []PreviewRow{{Field: "Account", Before: "locked", After: "unlocked", HasBefore: true}}}
	c, err := s.Add(in)
	if err != nil {
		t.Fatal(err)
	}
	long := "  " + strings.Repeat("x", MaxReason+20) + "  "
	if _, err := s.Decide(c.ID, false, long); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(session, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Reason) != MaxReason || got.State != Rejected {
		t.Fatalf("reason: %d %q", len(got.Reason), got.State)
	}
	if got.Preview == nil || got.Preview.Rows[0].Before != "locked" || got.Preview.Target != "<person_1>" {
		t.Fatalf("preview: %+v", got.Preview)
	}
}

func TestWithdrawnGetsNoYes(t *testing.T) {
	s, _, _ := newStore(t)
	session := NewID()
	c, err := s.Add(sample(session))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Withdraw(session, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(c.ID, true, ""); err == nil {
		t.Error("it still got a yes")
	}
	if c, err = s.Add(sample(session)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Withdraw(session, c.ID); !errors.Is(err, ErrDecided) {
		t.Errorf("one with an answer was withdrawn: %v", err)
	}
}
