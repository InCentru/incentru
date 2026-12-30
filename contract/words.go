// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
)

// WordsLanguage is the declarative language version a module needs for a task's for, an input's
// like, and a family or a topic the versions before it do not know.
const WordsLanguage = 28

// MaxTaskWords is the most words a task can say it is for.
const MaxTaskWords = 4

// Words are the words integrations use to say what their tasks and watches are for, so that a task
// can ask for every system that has one. An integration may use a word nobody described: a
// description only gives it a title, and says what a task with the word asks for.
type Words struct {
	Tasks   []Word  `json:"tasks,omitempty"`
	Work    []Topic `json:"work,omitempty"`
	Watches []Topic `json:"watches,omitempty"`
}

// Word is something many systems have a task for, such as setting a password or posting an
// announcement. Tasks of different modules with the same word are shown as one, and run on the
// systems the person chooses.
type Word struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Family      string `json:"family,omitempty"`
	// PartOf is the word that does this on every system at once, as part of more.
	PartOf string `json:"part_of,omitempty"`
	// Fits are the states of an account the word is for, as a task's fits.
	Fits []string `json:"fits,omitempty"`
	// Inputs are what a person fills in once for every system.
	Inputs []TaskInput `json:"inputs,omitempty"`
}

// Topic is a kind of work or what a watch is about, with its title.
type Topic struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

//go:embed words.json
var wordsJSON []byte

var words = func() Words {
	w, err := ParseWords(wordsJSON)
	if err != nil {
		panic("contract: words.json: " + err.Error())
	}
	return w
}()

var wordKey = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

// IsWord says key can be a word.
func IsWord(key string) bool { return wordKey.MatchString(key) }

// BundledWords are the words incentru ships.
func BundledWords() Words {
	return Words{slices.Clone(words.Tasks), slices.Clone(words.Work), slices.Clone(words.Watches)}
}

// ParseWords reads a words.json and checks it.
func ParseWords(raw []byte) (Words, error) {
	var w Words
	if err := json.Unmarshal(raw, &w); err != nil {
		return w, err
	}
	seen := map[string]bool{}
	for _, x := range w.Tasks {
		where := fmt.Sprintf("the word %q", x.Key)
		switch {
		case !IsWord(x.Key):
			return w, fmt.Errorf("%s: a word is lower-case letters, digits and _, starting with a letter", where)
		case seen[x.Key]:
			return w, fmt.Errorf("%s is there twice", where)
		case x.Title == "":
			return w, fmt.Errorf("%s has no title", where)
		}
		seen[x.Key] = true
		if err := checkInputs(where, x.Inputs); err != nil {
			return w, err
		}
	}
	for _, list := range [][]Topic{w.Work, w.Watches} {
		seen := map[string]bool{}
		for _, x := range list {
			if !IsWord(x.Key) || x.Title == "" || seen[x.Key] {
				return w, fmt.Errorf("the word %q needs a title and has to be there once", x.Key)
			}
			seen[x.Key] = true
		}
	}
	return w, nil
}

// LoadWords is the words in words.json of fsys, or none when it has no such file.
func LoadWords(fsys fs.FS) (Words, error) {
	raw, err := fs.ReadFile(fsys, "words.json")
	if errors.Is(err, fs.ErrNotExist) {
		return Words{}, nil
	}
	if err != nil {
		return Words{}, err
	}
	w, err := ParseWords(raw)
	if err != nil {
		return w, fmt.Errorf("words.json: %w", err)
	}
	return w, nil
}

// With is w with the words of more that it does not have.
func (w Words) With(more Words) Words {
	out := Words{slices.Clone(w.Tasks), slices.Clone(w.Work), slices.Clone(w.Watches)}
	for _, x := range more.Tasks {
		if out.Task(x.Key) == nil {
			out.Tasks = append(out.Tasks, x)
		}
	}
	add := func(list, more []Topic) []Topic {
		for _, x := range more {
			if topicTitle(list, x.Key) == "" {
				list = append(list, x)
			}
		}
		return list
	}
	out.Work, out.Watches = add(out.Work, more.Work), add(out.Watches, more.Watches)
	return out
}

// Task is the word with the key, or nil.
func (w Words) Task(key string) *Word {
	if i := slices.IndexFunc(w.Tasks, func(x Word) bool { return x.Key == key }); i >= 0 {
		x := w.Tasks[i]
		return &x
	}
	return nil
}

// WorkTitle is the title of the kind of work, or "".
func (w Words) WorkTitle(key string) string { return topicTitle(w.Work, key) }

// WatchTitle says when a watch about the topic finds something, such as "When an order is paid",
// or is "".
func (w Words) WatchTitle(key string) string { return topicTitle(w.Watches, key) }

func topicTitle(list []Topic, key string) string {
	if i := slices.IndexFunc(list, func(x Topic) bool { return x.Key == key }); i >= 0 {
		return list[i].Title
	}
	return ""
}

func topicKeys(list []Topic) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = x.Key
	}
	return out
}

// The kinds of work and the topics that every version of incentru with tasks and watches knows. A
// module that uses another one needs WordsLanguage.
var (
	firstFamilies = []string{"website", "shop", "people", "files", "helpdesk", "messages", "devices", "reports"}
	firstTopics   = []string{"site_down", "site_expiring", "dns_changed", "broken_links", "orders_not_shipped",
		"paid_order", "low_stock", "new_admin", "public_files", "person_leaving", "person_joining",
		"left_with_access", "backup_old", "no_two_step",
		"unused_accounts", "sign_in_expiring", "storage_full", "tickets_waiting", "unhappy_customers",
		"runs_failing", "security_alerts", "stale_changes", "warranty_ending", "audit_due", "unused_licences",
		"incidents_open", "alerts_firing"}
)

// wordsKey is the first key of the module that needs WordsLanguage, or "".
func (m *Module) wordsKey() string {
	for _, t := range m.Tasks {
		switch {
		case len(t.For) > 0:
			return "a task's for"
		case IsWord(t.Family) && !slices.Contains(firstFamilies, t.Family):
			return "the family " + t.Family
		case slices.ContainsFunc(t.Inputs, func(in TaskInput) bool { return in.Like != "" }):
			return "an input's like"
		}
	}
	for _, w := range m.Watches {
		if IsWord(w.Topic) && !slices.Contains(firstTopics, w.Topic) {
			return "the topic " + w.Topic
		}
	}
	return ""
}

// WordsOf are the words of the task: those of its for, the job it does and the recipe it joins.
func WordsOf(t Task) []string {
	out := slices.Clone(t.For)
	for _, w := range []string{JobOf(t), t.Recipe} {
		if w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// From says which of the word's inputs fill in those of the task, by the keys of the task's. ok is
// false when they are not enough to run the task, or the task does not take what the word needs. A
// task that joins a recipe has the word's inputs themselves, and then from is nil.
func (w Word) From(t Task) (from map[string]string, ok bool) {
	if t.Recipe == w.Key {
		return nil, true
	}
	from, err := wordInputs(t, w, !slices.Contains(t.For, w.Key))
	return from, err == nil
}

// isJob says the key is one of the words a task can name as its job.
func isJob(key string) bool { return slices.Contains(jobWords, key) }

func checkFor(t Task) error {
	if len(t.For) == 0 {
		return nil
	}
	switch {
	case t.Recipe != "" || t.Job != "":
		return fmt.Errorf("task %q: for says what recipe and job say, so give one of them", t.Key)
	case len(t.Steps) == 0:
		return fmt.Errorf("task %q says what it is for and has no steps", t.Key)
	case len(t.For) > MaxTaskWords:
		return fmt.Errorf("task %q: for has at most %d words", t.Key, MaxTaskWords)
	}
	for i, key := range t.For {
		switch {
		case !IsWord(key):
			return fmt.Errorf("task %q: for: %q is not a word: lower-case letters, digits and _, starting with a letter", t.Key, key)
		case slices.Contains(t.For[:i], key):
			return fmt.Errorf("task %q: for has %q twice", t.Key, key)
		case BuiltIn(key):
			return fmt.Errorf("task %q: %s is not something a task can be for", t.Key, key)
		}
		if w := words.Task(key); w != nil {
			if _, err := wordInputs(t, *w, false); err != nil {
				return fmt.Errorf("task %q: for: %w", t.Key, err)
			}
		}
	}
	return nil
}

// checkLike checks an input that compares the groups of two people.
func checkLike(where string, inputs []TaskInput) error {
	n := 0
	for _, in := range inputs {
		if in.Like == "" {
			continue
		}
		n++
		i := slices.IndexFunc(inputs, func(x TaskInput) bool { return x.Key == in.Like })
		switch {
		case n > 1:
			return fmt.Errorf("%s: only one input has like", where)
		case in.Type != "person" || !in.Required:
			return fmt.Errorf("%s: input %q: like is for a required input of type person", where, in.Key)
		case i < 0 || in.Like == in.Key || inputs[i].Type != "person" || !inputs[i].Required:
			return fmt.Errorf("%s: input %q: like names another required input of type person", where, in.Key)
		}
	}
	return nil
}

// Like are the keys of the input for the person whose groups change, and of the one for the
// colleague they become like, when the inputs compare two people.
func Like(inputs []TaskInput) (person, colleague string, ok bool) {
	for _, in := range inputs {
		if in.Like != "" {
			return in.Like, in.Key, true
		}
	}
	return "", "", false
}

// Apart says administrator rights of the person the input takes are kept apart (see AdminApart).
func (in TaskInput) Apart() bool { return in.AdminApart || in.Like != "" }
