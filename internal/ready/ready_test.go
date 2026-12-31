// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package ready

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/contract"
)

func TestTheFilesIncentruShips(t *testing.T) {
	s := Bundled()
	if want := []string{"update_website", "refund_order", "someone_leaving", "someone_joining", "changing_team", "up_to_date", "administrators",
		"announcement", "report", "helpdesk_report", "website_report", "morning_check", "weekly_tidy_up", "site_down", "new_admin"}; !slices.Equal(s.Keys(), want) {
		t.Fatalf("keys: %v", s.Keys())
	}
	for _, k := range s.Keys() {
		x := s.Task(k)
		if x == nil {
			if !contract.BuiltIn(k) || s.Title(k) == "" {
				t.Errorf("%s: no file", k)
			}
			continue
		}
		if topics := x.Watches(); len(topics) > 0 {
			r := s.Routine(k)
			if r == nil || !slices.Equal(r.Needs, topics) || r.Routine.Do[len(r.Routine.Do)-1].Tell == nil {
				t.Errorf("%s: check without a matching routine", k)
			}
			continue
		}
		word, _, ok := x.Word()
		w := s.Words.Task(word)
		if !ok || w == nil || x.File.Name == "" || x.File.Description == "" {
			t.Errorf("%s: %q %v", k, word, ok)
			continue
		}
		// The file asks for all the word takes, and its texts are those of the word where it has them.
		if len(x.File.Inputs) != len(w.Inputs) {
			t.Errorf("%s asks for %d things, and the word takes %d", k, len(x.File.Inputs), len(w.Inputs))
		}
	}
	if !s.IsReport("helpdesk_report") || !s.IsReport("report") || s.IsReport("announcement") || s.IsReport("administrators") {
		t.Error("the reports are those whose files run the word report")
	}
	if !s.Covers("announcement", []string{"messages"}) || s.Covers("unlock", nil) {
		t.Error("covers")
	}
	keys := []string{}
	for _, r := range s.Routines() {
		keys = append(keys, r.Key)
		for _, n := range r.Needs {
			if n != "accounts" && n != "systems" && s.Words.WatchTitle(n) == "" && s.Title(n) == "" {
				t.Errorf("%s needs %q, neither a topic nor a task", r.Key, n)
			}
		}
	}
	if !slices.Equal(keys, routineOrder) {
		t.Errorf("routines: %v", keys)
	}
	if r := s.Routine("big_orders"); r.Routine.Do[0].Task.ID != "recipe:announcement" || r.Needs[0] != "paid_order" || len(r.Inputs) != 2 {
		t.Errorf("big_orders: %+v", r)
	}
	if r := s.Routine("weekly_helpdesk_report"); r.Needs[0] != "helpdesk_report" || len(r.Routine.Do) != 2 {
		t.Errorf("weekly_helpdesk_report: %+v", r)
	}
}

func TestLoadSaysWhichFileIsWrong(t *testing.T) {
	const about = `{"version":"1","family":"rooms"}`
	const file = `{"version":2,"name":"Book","steps":[{"key":"book","every":"book_room"}]}`
	folder := func(key, task, about string) fstest.MapFS {
		return fstest.MapFS{"tasks/" + key + "/task.json": {Data: []byte(task)}, "tasks/" + key + "/about.json": {Data: []byte(about)}}
	}
	s, err := Load(folder("book_room", file, about))
	if err != nil || s.Task("book_room").Family != "rooms" || !slices.Equal(s.Keys(), []string{"someone_joining", "up_to_date", "administrators", "book_room"}) {
		t.Fatalf("%v %v", s, err)
	}
	if s.Task("announcement") != nil || s.Words.Task("announcement") == nil {
		t.Fatal("a folder brings its own tasks, and the words are always there")
	}
	if s, err := Load(folder("close-old-tickets", file, about)); err != nil || s.Task("close-old-tickets") == nil {
		t.Fatalf("a folder with hyphens: %v", err)
	}
	if s, err := Load(folder("rooms_only", strings.Replace(file, `"book_room"`, `"book_room","work":["rooms"]`, 1), about)); err != nil || !s.Covers("book_room", []string{"rooms"}) || s.Covers("book_room", []string{"rooms", "shop"}) {
		t.Fatalf("a task for one kind of work covers just that one: %v", err)
	}
	for want, fsys := range map[string]fstest.MapFS{
		`the task "book_room": the file cannot`: folder("book_room", `{"version":2,"name":"Book","rooms":1}`, about),
		"give a version, and a family":          folder("book_room", file, `{"version":"1"}`),
		"about.json: ":                          folder("book_room", file, `{`),
		"a folder's name":                       folder("Book", file, about),
		"a task of its own with this name":      folder("someone_joining", file, about),
		"another routine with the key":          folder("book_room", strings.Replace(file, `"steps"`, `"when":[{"key":"access_review","name":"A","on":{"change":{"watch":"book_room"}}}],"steps"`, 1), about),
	} {
		if _, err := Load(fsys); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
