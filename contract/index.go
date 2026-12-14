// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// IndexLanguage is the declarative language version a module with an index section needs.
const IndexLanguage = 5

// Index says how incentru lists the people, groups and records in a connection's system, for
// the index it keeps on the machine. Every value in it is a CEL expression: `conn` is the
// connection's settings, `out` an action's output, `row` one listed item and `group` the group
// whose members are listed.
type Index struct {
	// People lists the system's accounts.
	People *IndexList `json:"people,omitempty"`
	// Groups lists the system's groups, and optionally their members.
	Groups *IndexGroups `json:"groups,omitempty"`
	// Records list the system's records (tickets, orders, posts), one entry per type.
	Records []IndexRecords `json:"records,omitempty"`
}

// IndexList is a read action that lists one kind of entry, page by page.
type IndexList struct {
	// Action is the key of a read-only action of the module.
	Action string `json:"action"`
	// Input is the action's input, each value a CEL expression with conn bound.
	Input map[string]string `json:"input,omitempty"`
	// Rows is a CEL list of the listed items, with out bound.
	Rows string `json:"rows"`
	// Next pages through the list.
	Next *IndexNext `json:"next,omitempty"`
	// Since lists only what changed after a time, so a refresh can skip what it already has.
	Since *IndexSince `json:"since,omitempty"`
	// Fields map each entry field (IndexPersonFields) to a CEL value with row bound.
	Fields map[string]string `json:"fields"`
}

// IndexGroups is a read action that lists groups, and one that lists a group's members.
type IndexGroups struct {
	Action string            `json:"action"`
	Input  map[string]string `json:"input,omitempty"`
	Rows   string            `json:"rows"`
	Next   *IndexNext        `json:"next,omitempty"`
	// Fields map each entry field (IndexGroupFields) to a CEL value with row bound.
	Fields map[string]string `json:"fields"`
	// Members lists one group's members.
	Members *IndexMembers `json:"members,omitempty"`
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

// IndexRecords is a read action that lists records of one type.
type IndexRecords struct {
	// Type is one of IndexRecordTypes.
	Type string `json:"type"`
	// Label names the records for people, such as "Tickets". It is translatable.
	Label  string            `json:"label"`
	Action string            `json:"action"`
	Input  map[string]string `json:"input,omitempty"`
	Rows   string            `json:"rows"`
	Next   *IndexNext        `json:"next,omitempty"`
	Since  *IndexSince       `json:"since,omitempty"`
	// Fields map each entry field (IndexRecordFields) to a CEL value with row bound.
	Fields map[string]string `json:"fields"`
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

// Entry fields an index section may map.
var (
	IndexPersonFields = []string{"id", "name", "email", "emails", "login", "off", "admin", "groups", "roles",
		"two_step", "last_sign_in"}
	IndexGroupFields  = []string{"id", "name", "email", "members"}
	IndexRecordFields = []string{"id", "title", "state", "open", "person", "created", "updated"}
	// IndexRecordTypes are the kinds of record an index lists.
	IndexRecordTypes = []string{"ticket", "order", "post", "page", "issue", "task", "device", "file", "other"}
	// IndexSinceFormats are the ways a since input writes a time.
	IndexSinceFormats = []string{"rfc3339", "unix", "unix_ms"}
)

// Lists are the index's lists by where they sit in the section ("people", "groups",
// "records.0"), each with its action and the fields it maps.
func (x *Index) Lists() []IndexListRef {
	var out []IndexListRef
	if x == nil {
		return nil
	}
	if p := x.People; p != nil {
		out = append(out, IndexListRef{"people", p.Action, p.Fields, IndexPersonFields})
	}
	if g := x.Groups; g != nil {
		out = append(out, IndexListRef{"groups", g.Action, g.Fields, IndexGroupFields})
		if g.Members != nil {
			out = append(out, IndexListRef{"groups.members", g.Members.Action, nil, nil})
		}
	}
	for i, r := range x.Records {
		out = append(out, IndexListRef{fmt.Sprintf("records.%d", i), r.Action, r.Fields, IndexRecordFields})
	}
	return out
}

// IndexListRef is one list of an index section.
type IndexListRef struct {
	Where  string
	Action string
	Fields map[string]string
	Known  []string
}

// checkIndex refuses an index section whose shape is wrong. It does not compile the CEL.
func (m *Module) checkIndex() error {
	x := m.Index
	if x == nil {
		return nil
	}
	if x.People == nil && x.Groups == nil && len(x.Records) == 0 {
		return errors.New("index: lists nothing")
	}
	for _, l := range x.Lists() {
		a, ok := m.Actions[l.Action]
		switch {
		case l.Action == "":
			return fmt.Errorf("index.%s: names no action", l.Where)
		case !ok || a == nil:
			return fmt.Errorf("index.%s: the module has no action %q", l.Where, l.Action)
		case !a.ReadOnly:
			return fmt.Errorf("index.%s: action %q changes things, and an index reads only", l.Where, l.Action)
		}
		if l.Known == nil {
			continue
		}
		if strings.TrimSpace(l.Fields["id"]) == "" {
			return fmt.Errorf("index.%s: fields.id is required", l.Where)
		}
		for f := range l.Fields {
			if !slices.Contains(l.Known, f) {
				return fmt.Errorf("index.%s: unknown field %q: the fields are %s", l.Where, f, strings.Join(l.Known, ", "))
			}
		}
	}
	if p := x.People; p != nil && p.Fields["name"] == "" && p.Fields["email"] == "" && p.Fields["login"] == "" {
		return errors.New("index.people: map at least one of name, email and login")
	}
	if g := x.Groups; g != nil && g.Members != nil && g.Members.Member == "" {
		return errors.New("index.groups.members: member is required")
	}
	for i, r := range x.Records {
		if !slices.Contains(IndexRecordTypes, r.Type) {
			return fmt.Errorf("index.records.%d: unknown type %q: the types are %s", i, r.Type, strings.Join(IndexRecordTypes, ", "))
		}
		if r.Label == "" || r.Fields["title"] == "" {
			return fmt.Errorf("index.records.%d: label and fields.title are required", i)
		}
	}
	for _, s := range []*IndexSince{sinceOf(x.People), recordsSince(x.Records)} {
		if s != nil && (s.Input == "" || (s.Format != "" && !slices.Contains(IndexSinceFormats, s.Format))) {
			return fmt.Errorf("index: since needs an input and a format among %s", strings.Join(IndexSinceFormats, ", "))
		}
	}
	return nil
}

func sinceOf(l *IndexList) *IndexSince {
	if l == nil {
		return nil
	}
	return l.Since
}

func recordsSince(rs []IndexRecords) *IndexSince {
	for _, r := range rs {
		if r.Since != nil && (r.Since.Input == "" || (r.Since.Format != "" && !slices.Contains(IndexSinceFormats, r.Since.Format))) {
			return r.Since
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
	for _, r := range x.Records {
		out = append(out, r.Label)
	}
	return out
}
