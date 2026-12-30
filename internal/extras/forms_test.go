// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package extras

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
)

func ran(items int) connector.RunForm {
	list := connector.Form{Kind: connector.FormList}
	for range items {
		list.Items = append(list.Items, connector.Form{Kind: connector.FormInt})
	}
	return connector.RunForm{Answers: map[string][]connector.AnswerForm{"q": {{Status: 200, Body: list}}}}
}

func TestTheFormOfARunIsKeptWithItsAction(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	entry := func() *Entry {
		t.Helper()
		e, err := s.Get("http", "list_articles")
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	items := func() int {
		if f := s.Form(entry()); f != nil {
			return len(f.Answers["q"][0].Body.Items)
		}
		return -1
	}
	s.saw("http", "own_list_articles", ran(1)) // it is not kept, so neither is this
	save(t, s, "http", "list_articles", reading("'/articles'"))
	if items() != -1 {
		t.Fatal("an action that never ran has a form")
	}
	before := s.Signature()
	s.saw("http", "own_list_articles", ran(2))
	s.saw("http", "own_list_articles", ran(0)) // a run that found nothing says less
	if items() != 2 {
		t.Fatalf("kept %d items", items())
	}
	if s.Signature() != before {
		t.Error("a run changes the actions' signature")
	}
	file := filepath.Join(s.Dir, FormsDir, "http", "list_articles.json")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", info, err)
	}

	save(t, s, "http", "list_articles", reading("'/articles/all'"))
	if items() != -1 {
		t.Error("a changed action has the form of the one before")
	}
	s.saw("http", "own_list_articles", ran(1))
	if items() != 1 {
		t.Error("the changed action's run is not kept")
	}
	if err := s.Remove("http", "list_articles"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Errorf("the form stays after the action: %v", err)
	}
	s.saw("http", "../x", ran(1))
}
