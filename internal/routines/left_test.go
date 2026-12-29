// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
)

// leaversWorld is a directory and a website, each with people.
func leaversWorld(t *testing.T) (*world, func(conn string, whole bool, accounts ...index.Account)) {
	t.Helper()
	w := newWorld(t, time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local))
	module := func(category string) fakeConn {
		m, err := contract.Parse([]byte(strings.Replace(siteModule, `"kind":"builtin"`, `"kind":"builtin","category":"`+category+`"`, 1)))
		if err != nil {
			t.Fatal(err)
		}
		return fakeConn{m}
	}
	conns := []tasks.Conn{
		{Connection: local.Connection{ID: "dir", Name: "Example Directory", Connector: "site"}, C: module("directory")},
		{Connection: local.Connection{ID: "web", Name: "Website", Connector: "site"}, C: module("website")}}
	w.e.cfg.Tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Run: w.run,
		Store: tasks.NewStore(w.dir, w.e.cfg.Env), Now: w.clock})
	return w, func(conn string, whole bool, accounts ...index.Account) {
		t.Helper()
		snap := &index.Snapshot{Format: 1, Conn: conn, ConnName: map[string]string{"dir": "Example Directory", "web": "Website"}[conn],
			At: w.clock(), LastFull: w.clock(), Partial: !whole, Labels: map[string]string{index.KindPerson: "People"}, Accounts: accounts}
		if err := w.idx.Save(snap); err != nil {
			t.Fatal(err)
		}
		if err := w.idx.SetStatus(index.Status{Conn: conn, Name: snap.ConnName, State: index.StateIdle, People: len(accounts)}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPeopleWhoLeftAndStillHaveAccessAreFound(t *testing.T) {
	w, list := leaversWorld(t)
	ref := []string{"left_with_access"}
	ada := index.Account{ID: "1", Name: "Ada Example", Email: "ada@example.org"}
	mei := index.Account{ID: "2", Name: "Mei Chen", Email: "mei@example.org"}
	webAda, webMei := ada, mei
	webAda.ID, webMei.ID, webMei.NotKnown = "10", "11", []string{"off"}

	list("web", true, webAda, webMei)
	if got := w.e.resolve(t.Context(), ref); len(got) != 0 {
		t.Fatalf("offered with no main list of people: %+v", got)
	}
	list("dir", true, ada)

	r := contract.Routine{ID: "left"}
	at := w.clock()
	look := func() string {
		t.Helper()
		fs, ok := w.e.check(context.Background(), ref, w.e.view(t.Context(), at), &Run{})
		fresh, over := w.e.openAndOver(t.Context(), r, fs, ok, nil, at)
		at = at.Add(time.Hour)
		var out []string
		for _, f := range fresh {
			raw, _ := json.Marshal(f.Finding)
			if strings.Contains(string(raw), "Mei Chen") || strings.Contains(string(raw), "mei@example.org") {
				t.Errorf("a finding holds a name: %s", raw)
			}
			out = append(out, fmt.Sprintf("new: %s %v", w.e.Says(t.Context(), "en", f.Finding), f.Items))
		}
		for _, f := range over {
			out = append(out, w.e.Says(t.Context(), "en", f.Finding))
		}
		return strings.Join(out, " | ")
	}
	if got := look(); got != "new: People who left and still have an account in Website: 1 [[Person 1]]" {
		t.Errorf("first: %s", got)
	}
	if got := look(); got != "" {
		t.Errorf("told twice: %s", got)
	}
	// While the main list is cut short nobody can be said to be missing, and nothing is over.
	list("dir", false, ada)
	if got := look(); got != "" {
		t.Errorf("a list that is not whole: %s", got)
	}
	off := ada
	off.Off = true
	list("dir", false, off)
	if got := look(); got != "new: People who left and still have an account in Website: 1 [Ada Example]" {
		t.Errorf("turned off in a list that is not whole: %s", got)
	}
	list("dir", true, ada, mei)
	if got := look(); !strings.HasPrefix(got, "Over after about ") || strings.Count(got, "Over") != 2 {
		t.Errorf("both are in the list again: %s", got)
	}
	list("dir", true, ada)
	if err := w.idx.SetFine("web/11", "missing", true, at); err != nil {
		t.Fatal(err)
	}
	if got := look(); got != "" {
		t.Errorf("an account that is fine: %s", got)
	}
}
