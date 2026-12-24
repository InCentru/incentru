// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package access

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/InCentru/incentru/internal/secrets"
)

func TestAReviewKeepsItsPictureAndEndsWithEveryAccountMarked(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	s := &Reviews{State: t.TempDir(), Env: env}
	r, err := table(world2()).NewReview(Query{Filter: Admins, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	// Bo is an administrator of the website only, and Cy of the directory only.
	if r.People != 2 || r.Accounts != 2 || r.Rows[0].Accounts[0].System != "website" || r.Main != "directory" {
		t.Fatalf("review: %+v", r)
	}
	if err := s.Add(r); err != nil {
		t.Fatal(err)
	}
	bo, cy := r.Rows[0].Accounts[0].Key, r.Rows[1].Accounts[0].Key
	if err := s.Mark(r.ID, map[string]string{bo: Remove, "elsewhere/1": Remove, cy: "maybe"}); err != nil {
		t.Fatal(err)
	}
	var open *Unmarked
	if err := s.Finish(r.ID, "", now); !errors.As(err, &open) || open.N != 1 {
		t.Fatalf("finish with one account open: %v", err)
	}
	if err := errors.Join(s.Mark(r.ID, map[string]string{cy: Keep}), s.Finish(r.ID, " Dana Example ", now), s.ByHand(r.ID, bo, true)); err != nil {
		t.Fatal(err)
	}
	if err := s.Mark(r.ID, map[string]string{cy: Remove}); !errors.Is(err, ErrFinished) {
		t.Errorf("a finished review was marked: %v", err)
	}
	if err := s.ByHand(r.ID, cy, true); err == nil {
		t.Error("an account that stays was removed by hand")
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Count(Remove) != 1 || !list[0].Hand[bo] || list[0].By != "Dana Example" {
		t.Fatalf("list: %+v, %v", list, err)
	}
	files, _ := filepath.Glob(filepath.Join(s.dir(), "*"))
	for _, f := range files {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("example.org")) {
			t.Errorf("%s holds an address in plain text", f)
		}
	}
	if err := s.Delete(r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(r.ID); !errors.Is(err, ErrNoReview) {
		t.Errorf("after the delete: %v", err)
	}
	for _, id := range []string{"../../etc", "", "aaaaaaaa"} {
		if err := errors.Join(s.Mark(id, nil), s.Delete(id)); !errors.Is(err, ErrNoReview) {
			t.Errorf("review %q: %v", id, err)
		}
	}
}
