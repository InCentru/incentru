// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"fmt"
	"regexp"
	"slices"
	"unicode/utf8"
)

// WatchesLanguage is the declarative language version a module with watches needs.
const WatchesLanguage = 7

// Watch is something worth telling a person about that a module can look for in its system,
// such as paid orders that have not shipped. A routine runs it on a schedule or when the index
// notices a change, and tells the person what it found in one sentence.
type Watch struct {
	// Key names the watch, lower-case and unique in the module.
	Key string `json:"key"`
	// Title says what the watch looks for, in a few words, such as "Paid orders not shipped".
	Title string `json:"title"`
	// Topic is what the watch is about, one of WatchTopics. Ready-made routines pick watches by
	// topic, so a watch with a topic joins them on every connection of the module.
	Topic string `json:"topic,omitempty"`
	// Read finds the items with one of the module's read-only actions.
	Read *WatchRead `json:"read,omitempty"`
	// Index finds the items in the index incentru keeps of the system.
	Index *WatchIndex `json:"index,omitempty"`
	// Says is the sentence a person reads when the watch finds something. {count} stands for the
	// number of items and {system} for the connection's name.
	Says string `json:"says"`
	// Fix is the key of a task of the module, or of a recipe, that deals with what was found.
	Fix string `json:"fix,omitempty"`
	// Quiet is what a person reads when they run the watch and it finds nothing. Without it,
	// incentru says it in general words. Language 26.
	Quiet *WatchQuiet `json:"quiet,omitempty"`
}

// QuietLanguage is the declarative language version a module needs for Watch.Quiet.
const QuietLanguage = 26

// WatchQuiet says that all is well with what a watch looked at.
type WatchQuiet struct {
	// Count is a CEL whole number over out: how many things the watch looked at. Only for a watch
	// that reads; one that uses the index counts the records of its kind.
	Count string `json:"count,omitempty"`
	// One is the sentence when it looked at one thing, and Many the one for several, where {count}
	// stands for how many and {system} for the connection's name.
	One  string `json:"one"`
	Many string `json:"many"`
}

// WatchRead finds a watch's items with a read-only action. Every value is a CEL expression;
// conn is the connection's settings, out the action's output and now the time the watch runs,
// as RFC 3339 text: day(now, -1) is yesterday as a date such as 2026-12-17.
type WatchRead struct {
	// Action is the key of a read-only action of the module.
	Action string `json:"action"`
	// Input maps each input of the action to an expression.
	Input map[string]string `json:"input,omitempty"`
	// Items is a list over out: the items found. Without it the items are out.items.
	Items string `json:"items,omitempty"`
	// When is a bool over out and items: the watch found something. Without it, it found
	// something when there are items.
	When string `json:"when,omitempty"`
}

// WatchIndex finds a watch's items in the index. If is a CEL bool over item, a record of the
// kind with {id, title, state, facts}, and now, the time the watch runs as RFC 3339 text.
type WatchIndex struct {
	// Kind is one of the kinds the module's index lists.
	Kind string `json:"kind"`
	// Changes are kinds of noticed change (IndexChanges). With them, the watch finds the records
	// that changed so; without them, it finds the records there are now.
	Changes []string `json:"changes,omitempty"`
	If      string   `json:"if,omitempty"`
}

var (
	// WatchTopics are what a watch may be about.
	WatchTopics = []string{"site_down", "site_expiring", "dns_changed", "broken_links", "orders_not_shipped",
		"paid_order", "low_stock", "new_admin", "public_files", "person_leaving", "person_joining",
		"left_with_access", "backup_old", "no_two_step",
		"unused_accounts", "sign_in_expiring", "storage_full", "tickets_waiting", "unhappy_customers",
		"runs_failing", "security_alerts", "stale_changes", "warranty_ending", "audit_due", "unused_licences",
		"incidents_open", "alerts_firing"}
	// IndexChanges are the kinds of change the index notices.
	IndexChanges = []string{"added", "removed", "state_changed", "fact_changed", "turned_off", "turned_on",
		"admin_given", "admin_taken", "groups_changed", "roles_changed"}
)

// Limits on Module.Watches.
const (
	MaxWatches    = 16
	MaxWatchTitle = 60
	MaxWatchSays  = 120
)

var watchPlaceholder = regexp.MustCompile(`\{[^}]*\}`)

// Exprs are the watch's CEL expressions, each with where it is.
func (w Watch) Exprs() map[string]string {
	out := map[string]string{}
	add := func(where, e string) {
		if e != "" {
			out[where] = e
		}
	}
	if r := w.Read; r != nil {
		for k, e := range r.Input {
			add("read.input."+k, e)
		}
		add("read.items", r.Items)
		add("read.when", r.When)
	}
	if w.Index != nil {
		add("index.if", w.Index.If)
	}
	if w.Quiet != nil {
		add("quiet.count", w.Quiet.Count)
	}
	return out
}

// Watch is the module's watch with the key, or nil.
func (m *Module) Watch(key string) *Watch {
	for i := range m.Watches {
		if m.Watches[i].Key == key {
			return &m.Watches[i]
		}
	}
	return nil
}

func checkWatches(m Module) error {
	if len(m.Watches) > MaxWatches {
		return fmt.Errorf("the module has %d watches, and at most %d are allowed", len(m.Watches), MaxWatches)
	}
	seen := map[string]bool{}
	for i, w := range m.Watches {
		switch {
		case w.Key == "":
			return fmt.Errorf("watch %d has no key", i+1)
		case !taskKey.MatchString(w.Key):
			return fmt.Errorf("watch %q: a key is lower-case letters, digits and _", w.Key)
		case seen[w.Key]:
			return fmt.Errorf("watch %q is there twice", w.Key)
		case w.Title == "":
			return fmt.Errorf("watch %q has no title", w.Key)
		case utf8.RuneCountInString(w.Title) > MaxWatchTitle:
			return fmt.Errorf("watch %q: the title is longer than %d characters", w.Key, MaxWatchTitle)
		case w.Topic != "" && !slices.Contains(WatchTopics, w.Topic):
			return fmt.Errorf("watch %q: unknown topic %q", w.Key, w.Topic)
		case (w.Read == nil) == (w.Index == nil):
			return fmt.Errorf("watch %q: give exactly one of read and index", w.Key)
		case w.Says == "":
			return fmt.Errorf("watch %q has no says", w.Key)
		case utf8.RuneCountInString(w.Says) > MaxWatchSays:
			return fmt.Errorf("watch %q: says is longer than %d characters", w.Key, MaxWatchSays)
		}
		seen[w.Key] = true
		for _, p := range watchPlaceholder.FindAllString(w.Says, -1) {
			if p != "{count}" && p != TaskPlaceholder {
				return fmt.Errorf("watch %q: says may use only {count} and {system}, not %s", w.Key, p)
			}
		}
		if q := w.Quiet; q != nil {
			if q.Count == "" && w.Read != nil {
				return fmt.Errorf("watch %q: quiet has no count", w.Key)
			}
			if q.Count != "" && w.Read == nil {
				return fmt.Errorf("watch %q: quiet has a count, and only a watch that reads may have one", w.Key)
			}
			for _, says := range []string{q.One, q.Many} {
				if says == "" {
					return fmt.Errorf("watch %q: quiet needs one and many", w.Key)
				}
				if utf8.RuneCountInString(says) > MaxWatchSays {
					return fmt.Errorf("watch %q: quiet is longer than %d characters", w.Key, MaxWatchSays)
				}
				for _, p := range watchPlaceholder.FindAllString(says, -1) {
					if p != "{count}" && p != TaskPlaceholder {
						return fmt.Errorf("watch %q: quiet may use only {count} and {system}, not %s", w.Key, p)
					}
				}
			}
		}
		if r := w.Read; r != nil {
			a := m.Actions[r.Action]
			switch {
			case a == nil:
				return fmt.Errorf("watch %q: no action %q", w.Key, r.Action)
			case !a.ReadOnly:
				return fmt.Errorf("watch %q: the action %q changes something; a watch only reads", w.Key, r.Action)
			}
		}
		if x := w.Index; x != nil {
			if !m.indexes(x.Kind) {
				return fmt.Errorf("watch %q: the module's index lists no %q", w.Key, x.Kind)
			}
			for _, c := range x.Changes {
				if !slices.Contains(IndexChanges, c) {
					return fmt.Errorf("watch %q: unknown change %q", w.Key, c)
				}
			}
		}
		if w.Fix != "" && Recipe(w.Fix) == nil && !slices.ContainsFunc(m.Tasks, func(t Task) bool { return t.Key == w.Fix }) {
			return fmt.Errorf("watch %q: fix %q is neither a task of the module nor a recipe", w.Key, w.Fix)
		}
	}
	return nil
}

// indexes says the module's index lists things of the kind.
func (m Module) indexes(kind string) bool {
	if m.Index == nil {
		return false
	}
	return slices.ContainsFunc(m.Index.Kinds, func(k IndexKind) bool { return k.Kind == kind })
}
