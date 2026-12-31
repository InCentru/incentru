// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package ready holds the ready-made tasks: task files like those people save and share, one in a
// folder of its own, tasks/<key>/task.json, with an about.json beside it that says its version and
// its kind of work. The routines a file suggests are ready-made routines.
package ready

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"sync"

	"github.com/InCentru/incentru/contract"
)

//go:embed tasks
var bundled embed.FS

// order is the order the ready-made tasks incentru ships are listed in. Any other comes after
// them, by its key. The two that are no files are contract recipes.
var order = []string{"update_website", "refund_order", "someone_leaving", contract.RecipeJoining, contract.RecipeChanging,
	contract.RecipeUpToDate, contract.RecipeAdmins, "announcement", contract.RecipeReport, "helpdesk_report", "website_report",
	"morning_check", "weekly_tidy_up", "site_down", "new_admin"}

// folder is what the folder of a task can be called, which is the task's key.
var folder = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,59}$`)

// Task is a ready-made task.
type Task struct {
	Key     string
	Version string
	// Family is the kind of work, such as "shop".
	Family string
	File   contract.OwnTask
	// Raw is the file as it is written.
	Raw []byte
}

// about is what stands beside a file.
type about struct {
	Version string `json:"version"`
	Family  string `json:"family"`
}

// Set is the ready-made tasks and the words that say what they are for.
type Set struct {
	Words    contract.Words
	tasks    map[string]*Task
	keys     []string
	routines []contract.ReadyRoutine
}

// Bundled is the set incentru ships.
var Bundled = sync.OnceValue(func() *Set {
	s, err := Load(bundled)
	if err != nil {
		panic("ready: " + err.Error())
	}
	return s
})

// Load reads the set in fsys: tasks/<key>/task.json and about.json for each task, and a words.json
// that describes words incentru doesn't know. The words incentru ships are always there.
func Load(fsys fs.FS) (*Set, error) {
	more, err := contract.LoadWords(fsys)
	if err != nil {
		return nil, err
	}
	s := &Set{Words: contract.BundledWords().With(more), tasks: map[string]*Task{}}
	dirs, err := fs.ReadDir(fsys, "tasks")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		t, err := read(fsys, d.Name())
		if err != nil {
			return nil, fmt.Errorf("the task %q: %w", d.Name(), err)
		}
		s.tasks[t.Key] = t
	}
	for _, r := range contract.Recipes() {
		if contract.BuiltIn(r.Key) {
			s.keys = append(s.keys, r.Key)
		}
	}
	s.keys = append(s.keys, slices.Sorted(maps.Keys(s.tasks))...)
	slices.SortStableFunc(s.keys, func(a, b string) int { return place(order, a) - place(order, b) })
	return s, s.gather()
}

func place(order []string, key string) int {
	if i := slices.Index(order, key); i >= 0 {
		return i
	}
	return len(order)
}

func read(fsys fs.FS, key string) (*Task, error) {
	if !folder.MatchString(key) {
		return nil, errors.New("a folder's name is at most 60 lower-case letters, digits, - and _, starting with a letter or a digit")
	}
	if contract.BuiltIn(key) {
		return nil, errors.New("incentru has a task of its own with this name")
	}
	raw, err := fs.ReadFile(fsys, path.Join("tasks", key, "task.json"))
	if err != nil {
		return nil, err
	}
	t := &Task{Key: key, Raw: raw}
	if t.File, err = contract.ParseOwnTask(raw); err != nil {
		return nil, err
	}
	raw, err = fs.ReadFile(fsys, path.Join("tasks", key, "about.json"))
	if err != nil {
		return nil, err
	}
	var a about
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("about.json: %w", err)
	}
	if a.Version == "" || !contract.IsWord(a.Family) {
		return nil, errors.New("about.json: give a version, and a family such as shop")
	}
	t.Version, t.Family = a.Version, a.Family
	return t, nil
}

// gather puts together the routines: those incentru has apart from any task, and those the files
// suggest.
func (s *Set) gather() error {
	s.routines = contract.ReadyRoutines()
	for _, k := range s.keys {
		t := s.tasks[k]
		if t == nil {
			continue
		}
		for _, w := range t.File.When {
			if s.Routine(w.Key) != nil {
				return fmt.Errorf("the task %q: there is another routine with the key %q", k, w.Key)
			}
			r := w.Routine("recipe:" + k)
			needs := w.Topics()
			// A single check belongs to the routine itself. A found start already
			// checked its watches and kept only the new findings.
			if topics := t.Watches(); len(topics) > 0 && len(w.Systems) == 0 && len(w.Then) > 0 &&
				!slices.ContainsFunc(w.Then, func(d contract.Do) bool { return d.Result != nil }) {
				if w.On.Found != nil && slices.Equal(topics, needs) {
					r.Do = r.Do[1:]
				} else if w.On.Schedule != nil {
					needs = slices.Clone(topics)
					r.Do[0] = contract.Do{Check: &contract.DoCheck{Watches: slices.Clone(topics)}}
				}
			}
			if len(needs) == 0 {
				needs = []string{k}
			}
			s.routines = append(s.routines, contract.ReadyRoutine{Key: w.Key, Name: w.Name, Description: w.Description, Needs: needs,
				Inputs: slices.Clone(w.Asks), Routine: r})
		}
	}
	slices.SortStableFunc(s.routines, func(a, b contract.ReadyRoutine) int {
		return place(routineOrder, a.Key) - place(routineOrder, b.Key)
	})
	return nil
}

// routineOrder is the order the ready-made routines incentru ships are listed in.
var routineOrder = []string{"morning_check", "weekly_tidy_up", "site_down", "new_admin", "big_orders", "someone_leaving", "someone_joining",
	"monthly_report", "client_reports", "weekly_helpdesk_report", "access_review", "check_up"}

// Keys are the keys of the ready-made tasks in the order they are listed in, with those of the
// tasks that are no files (contract.BuiltIn).
func (s *Set) Keys() []string { return slices.Clone(s.keys) }

// Task is the ready-made task with the key, or nil. One that is no file is not there.
func (s *Set) Task(key string) *Task { return s.tasks[key] }

// Title is the name of the ready-made task with the key, or "".
func (s *Set) Title(key string) string {
	if t := s.tasks[key]; t != nil {
		return t.File.Name
	}
	if r := contract.Recipe(key); r != nil && contract.BuiltIn(key) {
		return r.Title
	}
	return ""
}

// Routines are the ready-made routines.
func (s *Set) Routines() []contract.ReadyRoutine { return slices.Clone(s.routines) }

// Routine is the ready-made routine with the key, or nil.
func (s *Set) Routine(key string) *contract.ReadyRoutine {
	for i := range s.routines {
		if s.routines[i].Key == key {
			r := s.routines[i]
			return &r
		}
	}
	return nil
}

// IsReport says the ready-made task with the key is a report: a page of what systems say of a
// period.
func (s *Set) IsReport(key string) bool {
	w, _, ok := s.tasks[key].Word()
	return ok && w == contract.RecipeReport
}

// Covers says one ready-made task runs just the word, for all the kinds of work in kinds.
func (s *Set) Covers(word string, kinds []string) bool {
	for _, t := range s.tasks {
		if w, work, ok := t.Word(); ok && w == word &&
			(len(work) == 0 || !slices.ContainsFunc(kinds, func(k string) bool { return !slices.Contains(work, k) })) {
			return true
		}
	}
	return false
}

// Watches are the topics the task checks when that is all it does.
func (t *Task) Watches() []string {
	if t == nil || len(t.File.Steps) != 1 || len(t.File.Tables) > 0 || len(t.File.Inputs) > 0 || t.File.Result != nil {
		return nil
	}
	s := t.File.Steps[0]
	if s.Optional || s.Off || len(s.If) != 0 {
		return nil
	}
	return s.Watch
}

// Word is the word the task runs on every system, and the kinds of work it is limited to, when
// that is all it does: its one step takes each answer as the detail with the same key, and has no
// condition or choice of its own.
func (t *Task) Word() (word string, work []string, ok bool) {
	if t == nil || len(t.File.Steps) != 1 || len(t.File.Tables) > 0 || len(t.File.StopIf) > 0 || t.File.Result != nil {
		return "", nil, false
	}
	s := t.File.Steps[0]
	if s.Every == "" || len(s.Systems) > 0 || s.Optional || s.Off || len(s.Choices) > 0 || len(s.If) > 0 || s.Each != nil {
		return "", nil, false
	}
	if len(s.Input) != len(t.File.Inputs) {
		return "", nil, false
	}
	for k, v := range s.Input {
		if v.Ask != k {
			return "", nil, false
		}
	}
	return s.Every, s.Work, true
}
