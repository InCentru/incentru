// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// IndexLanguage is the declarative language version a module with an index section needs.
const IndexLanguage = 5

// AccessLanguage is the declarative language version a module needs for a person's outside field
// and a watch about left_with_access.
const AccessLanguage = 12

// PartialLanguage is the declarative language version a module needs for an index entry's partial.
const PartialLanguage = 15

// EveryLanguage is the declarative language version a module needs for an index entry's every.
const EveryLanguage = 17

// RefLanguage is the declarative language version a module needs for an index entry's ref, and for
// an input whose x-field is title or ref.
const RefLanguage = 18

// WithinLanguage is the declarative language version a module needs for an index entry's within,
// and for an input's x-within.
const WithinLanguage = 19

// FindLanguage is the declarative language version a module needs for an index entry's find.
const FindLanguage = 29

// SameLanguage is the declarative language version a module needs to say which details are the same
// as another system's and how they are changed: an index entry's set, a fact's detail and set, and
// the fields synced_from and key.
const SameLanguage = 30

// MinIndexEvery and MaxIndexEvery bound an index entry's every.
const (
	MinIndexEvery = 15 * time.Minute
	MaxIndexEvery = 7 * 24 * time.Hour
)

// Index says what kinds of things a connection's system holds (people, groups, pages, orders,
// tickets, files, devices and the like) and how incentru lists them, for the index it keeps on
// the machine. Every kind is described the same way: a title, its state, dates, a few key facts
// and links to things of other kinds. Every value in it is a CEL expression: `conn` is the
// connection's settings, `out` an action's output, `row` one listed item and `group` the group
// whose members are listed.
type Index struct {
	Kinds []IndexKind `json:"kinds"`
}

// IndexKind is one kind of thing and the read action that lists it, page by page. A kind other
// than person and group may be listed more than once, each entry with its own label, such as
// issues and merge requests: things are then told apart by entry as well as by id. The first
// entry of a kind should stay first, since a thing of a later entry is known by that entry's
// label.
type IndexKind struct {
	// Kind is one of IndexKinds.
	Kind string `json:"kind"`
	// Label names things of this kind for people, such as "Orders". It is translatable.
	Label string `json:"label"`
	// Action is the key of a read-only action of the module.
	Action string `json:"action"`
	// Input is the action's input, each value a CEL expression with conn bound.
	Input map[string]string `json:"input,omitempty"`
	// Find looks for things of this entry by name, so that one the list does not have yet can be
	// asked for. Without it the system is not asked.
	Find *IndexFind `json:"find,omitempty"`
	// Rows is a CEL list of the listed items, with out bound.
	Rows string `json:"rows"`
	// Next pages through the list.
	Next *IndexNext `json:"next,omitempty"`
	// Partial is a CEL bool with out bound: whether the list leaves some things out, as one of the
	// last 30 days does. A thing that is no longer in such a list is not taken for removed.
	Partial string `json:"partial,omitempty"`
	// Every is how often the list is worth reading, such as "24h", for a system that allows few
	// calls: from MinIndexEvery to MaxIndexEvery. The list is never read more often than the
	// setting for all systems says; without Every it is read as often as that.
	Every string `json:"every,omitempty"`
	// Since lists only what changed after a time, so a refresh can skip what it already has.
	Since *IndexSince `json:"since,omitempty"`
	// Fields map each standard field (KnownFields) to a CEL value with row bound.
	Fields map[string]string `json:"fields"`
	// Set says how a standard field (title, email or login) of a thing is changed, by its name.
	Set map[string]IndexSet `json:"set,omitempty"`
	// Facts are a few key facts worth showing and comparing, such as a price or who can open a
	// file. A change of one between refreshes is noticed.
	Facts []IndexFact `json:"facts,omitempty"`
	// Links point at things of other kinds, such as an order's customer or a file's owner.
	Links []IndexLink `json:"links,omitempty"`
	// Members lists one group's members, for a group kind whose rows do not carry them.
	Members *IndexMembers `json:"members,omitempty"`
}

// IndexFind is the read action that looks for things of an entry by name. It is asked once, and
// only its first answer counts.
type IndexFind struct {
	// Action is the key of a read-only action of the module: the entry's own when empty.
	Action string `json:"action,omitempty"`
	// Input is the whole input of that call, each value a CEL expression with conn and q bound: q
	// is the text to look for, words apart by one space. One of them has to read q.
	Input map[string]string `json:"input"`
	// Rows is a CEL list with out bound: the entry's own when empty. Its rows are shaped as those
	// of the list, since the entry's fields, facts and links read them.
	Rows string `json:"rows,omitempty"`
}

// readsQ finds q read as a name of its own in an expression, not as a key of something.
var readsQ = regexp.MustCompile(`(^|[^\w.'"])q($|[^\w'"])`)

// FindAction is the key of the action that looks for a name, or "" when the entry has none.
func (k *IndexKind) FindAction() string {
	if k.Find == nil {
		return ""
	}
	return cmp.Or(k.Find.Action, k.Action)
}

// checkFind refuses a find that could not look for a name.
func (m *Module) checkFind(where string, k *IndexKind) error {
	known, _ := m.InputSchema(k.FindAction())["properties"].(map[string]any)
	reads := false
	for _, key := range slices.Sorted(maps.Keys(k.Find.Input)) {
		if _, ok := known[key]; !ok {
			return fmt.Errorf("%s: action %q has no input %q", where, k.FindAction(), key)
		}
		reads = reads || readsQ.MatchString(k.Find.Input[key])
	}
	if !reads {
		return fmt.Errorf("%s: no input reads q, the text to look for", where)
	}
	return nil
}

// IndexFact is a labelled key fact: a CEL value with row bound, shown as text.
type IndexFact struct {
	// Label names the fact for people, such as "Price". It is translatable.
	Label string `json:"label"`
	// Value is null when the system does not say, and "" when it says there is none.
	Value string `json:"value"`
	// Detail is a word for what the fact says, such as job_title: facts of the same word in two
	// systems are the same detail. Without it, facts with the same label are. NoDetail says that
	// the fact is only about this system.
	Detail string `json:"detail,omitempty"`
	// Set says how the fact is changed.
	Set *IndexSet `json:"set,omitempty"`
}

// NoDetail is the Detail of a fact that is never compared with another system's.
const NoDetail = "none"

// IndexSet is the action that changes one detail of a thing, which has to be one that can be
// undone and that leaves every other detail as it is.
type IndexSet struct {
	// Action is the key of an action of the module.
	Action string `json:"action"`
	// Input is the action's whole input, each value a CEL expression with id, value and conn bound:
	// id is the thing's, value the text to set, "" to leave the detail empty.
	Input map[string]string `json:"input"`
}

// IndexLink points from a thing to things of another kind.
type IndexLink struct {
	// Label names the link for people, such as "Customer". It is translatable.
	Label string `json:"label"`
	// Kind is the kind linked to, one of IndexKinds.
	Kind string `json:"kind"`
	// Value is a CEL string or list with row bound: the linked things' ids in the same system,
	// or, for people, their email addresses or logins.
	Value string `json:"value"`
}

// IndexMembers is a read action that lists one group's members. Its input has group bound to
// the group's mapped fields.
type IndexMembers struct {
	Action string            `json:"action"`
	Input  map[string]string `json:"input,omitempty"`
	Rows   string            `json:"rows"`
	Next   *IndexNext        `json:"next,omitempty"`
	// Member is a CEL string with row bound: the member's email, login or id.
	Member string `json:"member"`
}

// IndexNext pages through a list: the input key that asks for the next page, and a CEL value
// over out that is the next page's token. A list ends when the value is null or empty.
type IndexNext struct {
	Input string `json:"input"`
	Value string `json:"value"`
}

// IndexSince is the input key that asks for entries changed after a time, and how the time is
// written: one of IndexSinceFormats.
type IndexSince struct {
	Input  string `json:"input"`
	Format string `json:"format,omitempty"`
}

var (
	// IndexKinds are the kinds of thing an index lists.
	IndexKinds = []string{"person", "group", "page", "post", "comment", "order", "product", "ticket", "issue",
		"task", "file", "device", "licence", "plugin", "site", "domain", "dns_record", "message", "event", "other"}
	// IndexFields are the fields every kind may map; id and title are required.
	// updated is when the thing was last changed. synced_from names the system that keeps the
	// thing's details here by a sync of its own, "" when nothing does; left out or null, it is not
	// known.
	IndexFields = []string{"id", "title", "state", "open", "created", "updated", "url", "synced_from"}
	// IndexThingFields are the further fields every kind but person may map. ref is what the
	// system's other calls name the thing by when that is neither its id nor its title, such as an
	// issue's number. within says what the thing is inside, such as an issue's repository: the
	// value an action's input is sent for that other thing.
	IndexThingFields = []string{"ref", "within"}
	// IndexRecordFields are the further fields every kind but person and group may map. key is what
	// names the same thing in other systems, such as a serial number or an article number.
	IndexRecordFields = []string{"key"}
	// IndexPersonFields are the further fields a person may map. A person needs one of title,
	// email and login rather than a title. outside says the person is a customer, a subscriber or
	// a contact rather than one of the organisation's own people. A field that is left out or
	// null is not known: only true and false are the system's answer.
	IndexPersonFields = []string{"email", "emails", "login", "off", "admin", "groups", "roles", "two_step", "last_sign_in", "outside"}
	// IndexGroupFields are the further fields a group may map; members is a list of the members'
	// emails, logins or ids, and admin says the group gives administrator rights.
	IndexGroupFields = []string{"email", "members", "admin"}
	// IndexSinceFormats are the ways a since input writes a time.
	IndexSinceFormats = []string{"rfc3339", "unix", "unix_ms"}
)

// Interval is Every as a duration, 0 when the entry has none.
func (k *IndexKind) Interval() time.Duration {
	d, err := time.ParseDuration(k.Every)
	if err != nil {
		return 0
	}
	return d
}

// KnownFields are the fields a kind may map.
func (k *IndexKind) KnownFields() []string {
	switch k.Kind {
	case "person":
		return append(slices.Clone(IndexFields), IndexPersonFields...)
	case "group":
		return slices.Concat(IndexFields, IndexThingFields, IndexGroupFields)
	}
	return slices.Concat(IndexFields, IndexThingFields, IndexRecordFields)
}

// SetFields are the standard fields whose change an entry's set may say.
func (k *IndexKind) SetFields() []string {
	switch k.Kind {
	case "person":
		return []string{"title", "email", "login"}
	case "group":
		return []string{"title", "email"}
	}
	return []string{"title"}
}

// sets are the entry's sets, by where each stands.
func (k *IndexKind) sets() map[string]*IndexSet {
	out := map[string]*IndexSet{}
	for f, s := range k.Set {
		out["set."+f] = &s
	}
	for i := range k.Facts {
		if s := k.Facts[i].Set; s != nil {
			out[fmt.Sprintf("facts.%d.set", i)] = s
		}
	}
	return out
}

// same is the first key of the entry that needs SameLanguage, or "".
func (k *IndexKind) same() string {
	switch {
	case len(k.sets()) > 0:
		return "an index entry's set"
	case slices.ContainsFunc(k.Facts, func(f IndexFact) bool { return f.Detail != "" }):
		return "a fact's detail"
	}
	for _, f := range []string{"synced_from", "key"} {
		if k.Fields[f] != "" {
			return "an index entry's field " + f
		}
	}
	return ""
}

// readsID and readsValue find id and value read as names of their own in an expression.
var (
	readsID    = regexp.MustCompile(`(^|[^\w.'"])id($|[^\w'"])`)
	readsValue = regexp.MustCompile(`(^|[^\w.'"])value($|[^\w'"])`)
)

// checkSets refuses a set that could not change its detail, or whose change could not be undone.
func (m *Module) checkSets(where string, k *IndexKind) error {
	for f := range k.Set {
		if !slices.Contains(k.SetFields(), f) {
			return fmt.Errorf("%s: set has no field %q: the fields are %s", where, f, strings.Join(k.SetFields(), ", "))
		}
	}
	sets := k.sets()
	for _, at := range slices.Sorted(maps.Keys(sets)) {
		s, where := sets[at], where+"."+at
		a := m.Actions[s.Action]
		switch {
		case s.Action == "":
			return fmt.Errorf("%s: names no action", where)
		case a == nil:
			return fmt.Errorf("%s: the module has no action %q", where, s.Action)
		case a.ReadOnly:
			return fmt.Errorf("%s: action %q only reads", where, s.Action)
		case a.Undo.Action == "":
			return fmt.Errorf("%s: action %q has no undo", where, s.Action)
		}
		known, _ := m.InputSchema(s.Action)["properties"].(map[string]any)
		id, value := false, false
		for _, key := range slices.Sorted(maps.Keys(s.Input)) {
			if _, ok := known[key]; !ok {
				return fmt.Errorf("%s: action %q has no input %q", where, s.Action, key)
			}
			id = id || readsID.MatchString(s.Input[key])
			value = value || readsValue.MatchString(s.Input[key])
		}
		if !id || !value {
			return fmt.Errorf("%s: the input has to read id, the thing to change, and value, the text to set", where)
		}
	}
	return nil
}

// checkIndex refuses an index section whose shape is wrong. It does not compile the CEL.
func (m *Module) checkIndex() error {
	x := m.Index
	if x == nil {
		return nil
	}
	if len(x.Kinds) == 0 {
		return errors.New("index: lists no kinds")
	}
	readAction := func(where, key string) error {
		a, ok := m.Actions[key]
		switch {
		case key == "":
			return fmt.Errorf("%s: names no action", where)
		case !ok || a == nil:
			return fmt.Errorf("%s: the module has no action %q", where, key)
		case !a.ReadOnly:
			return fmt.Errorf("%s: action %q changes things, and an index reads only", where, key)
		}
		return nil
	}
	type entry struct{ kind, label string }
	seen := map[entry]bool{}
	for i := range x.Kinds {
		k := &x.Kinds[i]
		where := fmt.Sprintf("index.kinds.%d", i)
		if !slices.Contains(IndexKinds, k.Kind) {
			return fmt.Errorf("%s: unknown kind %q: the kinds are %s", where, k.Kind, strings.Join(IndexKinds, ", "))
		}
		if k.Label == "" || k.Rows == "" {
			return fmt.Errorf("%s: label and rows are required", where)
		}
		if seen[entry{k.Kind, k.Label}] {
			return fmt.Errorf("%s: %s %q is listed twice: give each entry its own label", where, k.Kind, k.Label)
		}
		if (k.Kind == "person" || k.Kind == "group") && slices.ContainsFunc(x.Kinds[:i], func(o IndexKind) bool { return o.Kind == k.Kind }) {
			return fmt.Errorf("%s: a module lists people once and groups once", where)
		}
		seen[entry{k.Kind, k.Label}] = true
		if err := readAction(where, k.Action); err != nil {
			return err
		}
		if k.Find != nil {
			if err := readAction(where+".find", k.FindAction()); err != nil {
				return err
			}
			if err := m.checkFind(where+".find", k); err != nil {
				return err
			}
		}
		known := k.KnownFields()
		for f := range k.Fields {
			if !slices.Contains(known, f) {
				return fmt.Errorf("%s: unknown field %q: the fields are %s", where, f, strings.Join(known, ", "))
			}
		}
		if k.Fields["id"] == "" {
			return fmt.Errorf("%s: fields.id is required", where)
		}
		if k.Fields["title"] == "" && (k.Kind != "person" || (k.Fields["email"] == "" && k.Fields["login"] == "")) {
			return fmt.Errorf("%s: fields.title is required", where)
		}
		for _, f := range k.Facts {
			if f.Label == "" || f.Value == "" {
				return fmt.Errorf("%s: every fact needs a label and a value", where)
			}
			if f.Detail != "" && !IsWord(f.Detail) {
				return fmt.Errorf("%s: the detail %q is not a word: use small letters, digits and _", where, f.Detail)
			}
		}
		if err := m.checkSets(where, k); err != nil {
			return err
		}
		for _, l := range k.Links {
			if l.Label == "" || l.Value == "" || !slices.Contains(IndexKinds, l.Kind) {
				return fmt.Errorf("%s: every link needs a label, a value and a kind among %s", where, strings.Join(IndexKinds, ", "))
			}
		}
		if mem := k.Members; mem != nil {
			if k.Kind != "group" {
				return fmt.Errorf("%s: only a group has members", where)
			}
			if err := readAction(where+".members", mem.Action); err != nil {
				return err
			}
			if mem.Member == "" || mem.Rows == "" {
				return fmt.Errorf("%s.members: rows and member are required", where)
			}
		}
		if k.Every != "" {
			if d, err := time.ParseDuration(k.Every); err != nil || d < MinIndexEvery || d > MaxIndexEvery {
				return fmt.Errorf("%s: every is %q: give a time from 15m to 168h, such as 24h", where, k.Every)
			}
		}
		if s := k.Since; s != nil && (s.Input == "" || (s.Format != "" && !slices.Contains(IndexSinceFormats, s.Format))) {
			return fmt.Errorf("%s: since needs an input, and a format among %s", where, strings.Join(IndexSinceFormats, ", "))
		}
		if n := k.Next; n != nil && (n.Input == "" || n.Value == "") {
			return fmt.Errorf("%s: next needs an input and a value", where)
		}
	}
	return nil
}

// texts are the index section's texts a person reads.
func (x *Index) texts() []string {
	if x == nil {
		return nil
	}
	var out []string
	for _, k := range x.Kinds {
		out = append(out, k.Label)
		for _, f := range k.Facts {
			out = append(out, f.Label)
		}
		for _, l := range k.Links {
			out = append(out, l.Label)
		}
	}
	return out
}
