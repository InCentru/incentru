// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"slices"
	"strings"
	"testing"
)

func TestATaskSaysWhatItIsForWithAnyWord(t *testing.T) {
	module := func(language, task string) string {
		return `{"key":"x","language":` + language + `,` + taskActions + `,"tasks":[` + task + `]}`
	}
	const step = `"steps":[{"key":"s","title":"S","action":"enable"}]`
	const room = `{"key":"book","title":"Book a room","family":"rooms","for":["book_room"],"inputs":[{"key":"room","label":"Room","type":"text"}],` + step + `}`
	m, err := Parse([]byte(module("28", room)))
	if err != nil {
		t.Fatal(err)
	}
	if got := WordsOf(m.Tasks[0]); !slices.Equal(got, []string{"book_room"}) {
		t.Fatalf("words: %v", got)
	}
	if _, err := Parse([]byte(module("27", room))); err == nil || !strings.Contains(err.Error(), `a task's for needs "language": 28`) {
		t.Fatalf("language 27: %v", err)
	}
	const people = `{"key":"p","label":"P","type":"person","required":true},{"key":"c","label":"C","type":"person","required":true,"like":"p"}`
	for want, task := range map[string]string{
		"give one of them":            `{"key":"a","title":"t","for":["unlock"],"job":"unlock","inputs":[{"key":"person","label":"P","type":"person","required":true}],` + step + `}`,
		"at most 4 words":             `{"key":"a","title":"t","for":["aa","bb","cc","dd","ee"],` + step + `}`,
		`"Book" is not a word`:        `{"key":"a","title":"t","for":["Book"],` + step + `}`,
		"has \"aa\" twice":            `{"key":"a","title":"t","for":["aa","aa"],` + step + `}`,
		"not something a task":        `{"key":"a","title":"t","for":["someone_joining"],` + step + `}`,
		"has no steps":                `{"key":"a","title":"t","for":["aa"],"request":"Do it"}`,
		`"announcement" needs an`:     `{"key":"a","title":"t","for":["announcement"],` + step + `}`,
		"fill in the required":        `{"key":"a","title":"t","for":["announcement"],"inputs":[{"key":"message","label":"M","type":"long_text"},{"key":"channel","label":"C","type":"text","required":true}],` + step + `}`,
		`with "like": "person"`:       `{"key":"a","title":"t","for":["changing_team"],"inputs":[{"key":"person","label":"P","type":"person","required":true},{"key":"colleague","label":"C","type":"person"}],` + step + `}`,
		"a report only reads":         `{"key":"a","title":"t","for":["report"],"inputs":[{"key":"period","label":"P","type":"period"}],` + step + `}`,
		"names another required":      `{"key":"a","title":"t","inputs":[{"key":"c","label":"C","type":"person","required":true,"like":"p"}],` + step + `}`,
		"the family is a word":        `{"key":"a","title":"t","family":"The rooms",` + step + `}`,
		"the step gives admin":        `{"key":"a","title":"t","inputs":[` + people + `],"steps":[{"key":"s","title":"S","action":"enable","each":"input.p.new_admin_groups"}]}`,
		"reads the colleague's admin": `{"key":"a","title":"t","inputs":[` + people + `],"steps":[{"key":"s","title":"S","action":"enable","each":"input.c.admin_groups"}]}`,
	} {
		if _, err := Parse([]byte(module("28", task))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestASystemHasOneTaskForAWord(t *testing.T) {
	const step = `"steps":[{"key":"s","title":"S","action":"find"}]`
	const named = `{"key":"a","title":"t","for":["report"],"inputs":[{"key":"period","label":"P","type":"period"}],` + step + `}`
	const joins = `{"key":"b","title":"t","recipe":"report",` + step + `}`
	for tasks, ok := range map[string]bool{
		named + "," + joins: false,
		joins + "," + named: false,
		joins + "," + strings.Replace(joins, `"key":"b"`, `"key":"c"`, 1): true,
	} {
		_, err := Parse([]byte(`{"key":"x","language":28,` + taskActions + `,"tasks":[` + tasks + `]}`))
		if ok && err != nil || !ok && (err == nil || !strings.Contains(err.Error(), "one task for a word")) {
			t.Errorf("%s: %v", tasks, err)
		}
	}
	if got := JobOf(Task{Key: "off", For: []string{"book_room", JobTurnOff}}); got != JobTurnOff {
		t.Errorf("the job of a task that names it with for: %q", got)
	}
}

func TestAnOpenFamilyTopicOrLikeNeedsLanguage28(t *testing.T) {
	const step = `"steps":[{"key":"s","title":"S","action":"enable"}]`
	for what, parts := range map[string]string{
		"the family rooms":    `"tasks":[{"key":"a","title":"t","family":"rooms",` + step + `}]`,
		"an input's like":     `"tasks":[{"key":"a","title":"t","inputs":[{"key":"p","label":"P","type":"person","required":true},{"key":"c","label":"C","type":"person","required":true,"like":"p"}],` + step + `}]`,
		"the topic book_room": `"watches":[{"key":"w","title":"W","topic":"book_room","read":{"action":"find"},"says":"{count}"}]`,
	} {
		raw := `{"key":"x","language":28,` + taskActions + `,` + parts + `}`
		m, err := Parse([]byte(raw))
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n, got := m.LanguageNeeded(); n != WordsLanguage || got != what {
			t.Errorf("%s: language %d for %q", what, n, got)
		}
	}
}

func TestWords(t *testing.T) {
	w, err := ParseWords([]byte(`{"tasks":[{"key":"book_room","title":"Book a room"},{"key":"unlock","title":"Another title"}],"work":[{"key":"rooms","title":"Rooms"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	all := BundledWords().With(w)
	if all.Task("book_room") == nil || all.Task("unlock").Title != "Unlock an account" || all.WorkTitle("rooms") != "Rooms" || all.WatchTitle("paid_order") != "When an order is paid" {
		t.Fatalf("%+v", all)
	}
	if BundledWords().Task("book_room") != nil {
		t.Fatal("the words incentru ships changed")
	}
	for want, raw := range map[string]string{
		"there twice":    `{"tasks":[{"key":"aa","title":"A"},{"key":"aa","title":"B"}]}`,
		"has no title":   `{"tasks":[{"key":"aa"}]}`,
		"a word is":      `{"tasks":[{"key":"A","title":"A"}]}`,
		"unknown type":   `{"tasks":[{"key":"aa","title":"A","inputs":[{"key":"p","label":"P","type":"colour"}]}]}`,
		"needs a title":  `{"work":[{"key":"rooms"}]}`,
		"cannot unmarsh": `{"tasks":3}`,
	} {
		if _, err := ParseWords([]byte(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	for _, x := range BundledWords().Tasks {
		if x.Description == "" || !slices.Contains(TaskFamilies, x.Family) || x.PartOf != "" && Recipe(x.PartOf) == nil {
			t.Errorf("%s: %+v", x.Key, x)
		}
	}
}
