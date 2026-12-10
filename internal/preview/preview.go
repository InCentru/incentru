// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package preview describes a change in words for the person who approves it: one sentence on
// what it does, each field it sets with its value now and after, and whether it can be undone.
//
// A connector that implements connector.Previewer (a declarative module with "preview" and "undo"
// keys) describes its own changes. The LDAP connector's changes are described here. Other changes
// show only what they set, from their input: no read is ever invented for them.
package preview

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/InCentru/incentru/internal/i18n"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
)

// Change is the change to describe.
type Change struct {
	// Connector is the connection's connector; Connection the connection's name.
	Connector  connector.Connector
	Connection string
	// Action is the action's key and Title its title for people, when it has one.
	Action string
	Title  string
	// Input is the call's input.
	Input map[string]any
}

// Plan is how to describe one change.
type Plan struct {
	*connector.PreviewPlan
	summary func(target i18n.Msg) i18n.Msg
	input   map[string]any
}

// For is the plan for change c. It is never nil.
func For(c Change) *Plan {
	// An action's title is a text of its module, which the module's translations may translate.
	title := i18n.M(c.Title)
	if c.Title == "" {
		title = i18n.V(Humanize(c.Action))
	}
	in := func(s i18n.Msg) i18n.Msg {
		if c.Connection == "" {
			return s
		}
		return i18n.F("%s in %s", s, i18n.V(c.Connection))
	}
	generic := func(target i18n.Msg) i18n.Msg {
		if target.English() == "" {
			return in(title)
		}
		return in(i18n.F("%s: %s", title, target))
	}
	if p, ok := c.Connector.(connector.Previewer); ok {
		if plan := p.PreviewPlan(c.Action, c.Input); plan != nil {
			return &Plan{PreviewPlan: plan, summary: generic, input: c.Input}
		}
	}
	key := ""
	if c.Connector != nil {
		key = c.Connector.Manifest().Key
	}
	switch key {
	case "ldap":
		if plan, sum := ldapPlan(c.Action, c.Input); plan != nil {
			return &Plan{PreviewPlan: plan, summary: func(target i18n.Msg) i18n.Msg {
				if target.English() == "" {
					target = i18n.F("an entry")
				}
				return in(sum(target))
			}}
		}
	case "http":
		return &Plan{PreviewPlan: httpPlan(c.Input), summary: generic}
	}
	return &Plan{PreviewPlan: afterOnly(c.Input, connector.UndoUnknown, ""), summary: generic}
}

// Make is the preview of a change planned by p. before is what the plan's read returned, nil when
// there was no read; failed says the read was tried and failed. hide turns a value the person
// sees into what the change keeps: values the AI tool knows by a placeholder become that
// placeholder again. hide may be nil.
func (p *Plan) Make(before map[string]any, failed bool, now time.Time, hide func(string) string) *approval.Preview {
	if hide == nil {
		hide = func(s string) string { return s }
	}
	out := &approval.Preview{Undo: p.Undo, UndoHow: p.UndoHow, UndoMsg: kept(p.UndoMsg, nil, p.UndoHow)}
	if p.Read != "" {
		out.ReadFailed = failed
		if !failed && before != nil {
			out.ReadAt = now.UTC()
		}
	}
	if failed {
		before = nil
	}
	var rows []connector.PreviewRow
	target := ""
	if p.Build != nil {
		t, r, err := p.Build(before)
		if err != nil && before != nil {
			// The values now could not be made sense of: show what the change sets.
			out.ReadFailed, out.ReadAt = true, time.Time{}
			t, r, _ = p.Build(nil)
		}
		target, rows = t, r
		if err != nil && len(rows) == 0 {
			// Without the values now the plan has nothing to show: list what the change sends.
			_, rows, _ = afterOnly(p.input, "", "").Build(nil)
		}
	}
	out.Target = hide(cut(target))
	shown := func(s string) string { return hide(cut(s)) }
	for _, r := range rows {
		row := approval.PreviewRow{Field: cut(r.Field), Before: shown(r.Before), After: shown(r.After), HasBefore: r.HasBefore}
		row.FieldMsg = kept(r.FieldMsg, cut, row.Field)
		row.BeforeMsg = kept(r.BeforeMsg, shown, row.Before)
		row.AfterMsg = kept(r.AfterMsg, shown, row.After)
		out.Rows = append(out.Rows, row)
		if len(out.Rows) == maxRows {
			break
		}
	}
	sum := p.summary(i18n.V(out.Target))
	out.Summary = sum.English()
	out.SummaryMsg = kept(&sum, nil, out.Summary)
	return out
}

// kept is m with f applied to the texts in it that may hold data, so that it shows text, the
// value the preview keeps. It is nil when m is nil, is only that text, or shows anything else:
// a preview's other languages never hold a value its own text does not.
func kept(m *i18n.Msg, f func(string) string, text string) *i18n.Msg {
	if m == nil || m.Plain() {
		return nil
	}
	x := *m
	if f != nil {
		x = x.Map(f)
	}
	if x.English() != text {
		return nil
	}
	return &x
}

// maxRows caps the rows of one preview.
const maxRows = 40

// maxText caps one value of a preview, in characters.
const maxText = 80

func cut(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxText {
		return string(r)
	}
	return strings.TrimSpace(string(r[:maxText-1])) + "…"
}

// words is Words(v), with its own words (yes, no, nothing) kept so they can be translated.
func words(v any) i18n.Msg {
	switch w := Words(v); {
	case w == "nothing" && v != "nothing":
		return i18n.F("nothing")
	case w == "yes" && v == true, w == "no" && v == false:
		return i18n.F(w)
	default:
		return i18n.V(w)
	}
}

// Words is v in words for a person: yes or no for a boolean, "nothing" for null or an empty
// value, a list joined with commas.
func Words(v any) string {
	switch x := v.(type) {
	case nil:
		return "nothing"
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case string:
		if strings.TrimSpace(x) == "" {
			return "nothing"
		}
		return x
	case []any:
		if len(x) == 0 {
			return "nothing"
		}
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = Words(e)
		}
		return strings.Join(parts, ", ")
	case []string:
		if len(x) == 0 {
			return "nothing"
		}
		return strings.Join(x, ", ")
	case map[string]any:
		if len(x) == 0 {
			return "nothing"
		}
		keys := sortedKeys(x)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = Humanize(k) + ": " + Words(x[k])
		}
		return strings.Join(parts, "; ")
	}
	return fmt.Sprint(v)
}

// Humanize turns a key such as set_password or displayName into words: "Set password",
// "Display name".
func Humanize(key string) string {
	var b strings.Builder
	prev := rune(0)
	for _, r := range strings.TrimSpace(key) {
		switch {
		case r == '_' || r == '-' || r == '.':
			r = ' '
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			b.WriteRune(' ')
			r = unicode.ToLower(r)
		case unicode.IsUpper(r) && b.Len() > 0:
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
		prev = r
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// afterOnly shows each top-level input field and the value the change sets.
func afterOnly(input map[string]any, undo, how string) *connector.PreviewPlan {
	return &connector.PreviewPlan{Undo: undo, UndoHow: how, Build: func(map[string]any) (string, []connector.PreviewRow, error) {
		var rows []connector.PreviewRow
		for _, k := range sortedKeys(input) {
			rows = append(rows, connector.Row(i18n.V(Humanize(k)), words(input[k])))
		}
		return "", rows, nil
	}}
}

// httpPlan shows a request to a web API: the method and path, then the fields of its JSON body.
// A DELETE cannot be undone; whether another request can is unknown.
func httpPlan(input map[string]any) *connector.PreviewPlan {
	method := strings.ToUpper(strings.TrimSpace(fmt.Sprint(input["method"])))
	path, _ := input["path"].(string)
	plan := &connector.PreviewPlan{Undo: connector.UndoUnknown, Build: func(map[string]any) (string, []connector.PreviewRow, error) {
		rows := []connector.PreviewRow{connector.Row(i18n.F("Request"), i18n.V(strings.TrimSpace(method+" "+path)))}
		switch body := input["json"].(type) {
		case map[string]any:
			for _, k := range sortedKeys(body) {
				rows = append(rows, connector.Row(i18n.V(Humanize(k)), words(body[k])))
			}
		case nil:
			if s, ok := input["body"].(string); ok && s != "" {
				rows = append(rows, connector.Row(i18n.F("Body"), i18n.V(s)))
			}
		default:
			rows = append(rows, connector.Row(i18n.F("Body"), words(body)))
		}
		return path, rows, nil
	}}
	if method == "DELETE" {
		plan.Undo = connector.UndoNo
		plan.SetUndo(i18n.F("What a delete removes can't be brought back."))
	}
	return plan
}
