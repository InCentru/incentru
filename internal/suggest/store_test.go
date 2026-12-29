// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package suggest

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/secrets"
)

func TestConcurrentSuggestionsKeepExamplesSealed(t *testing.T) {
	key, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	db := Store{Dir: t.TempDir(), Key: key}
	e := Entry{Connection: "helpdesk", Field: "status", Moment: "asked", Details: Details{Examples: []string{"closed", "open", "new", "waiting"}, Why: strings.Repeat("reason ", 40)}}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if err := db.Record(e); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	raw, err := os.ReadFile(filepath.Join(db.Dir, File))
	if err != nil || strings.Contains(string(raw), "closed") || strings.Contains(string(raw), "reason") {
		t.Fatal(string(raw), err)
	}
	keep := func(conn, field string) bool { return true }
	all, err := db.Open(keep)
	if err != nil || len(all["helpdesk"]) != 1 {
		t.Fatal(all, err)
	}
	got := all["helpdesk"][0]
	if got.Times != 8 || len(got.Examples) != 3 || len(got.Why) != 200 {
		t.Fatal(got)
	}
	db.Key = nil
	if err := db.Record(e); err != nil {
		t.Fatal(err)
	}
	all, err = db.Open(keep)
	if err != nil || all["helpdesk"][0].Why != "" || len(all["helpdesk"][0].Examples) != 0 {
		t.Fatal(all, err)
	}
	all, err = db.Open(func(conn, field string) bool { return false })
	if err != nil || len(all) != 0 {
		t.Fatal(all, err)
	}
}
