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
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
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
	// Name is what a person calls the thing with the id that an input picks from the index, given
	// the input's property, or "" when it is not known. It may be nil.
	Name func(p map[string]any, id any) string
	// Names are what a person calls the things the inputs hold by an id, by input. They come
	// before Name.
	Names map[string]string
	// Who is what a person calls what the change makes, when neither the module nor Names says.
	Who string
}

// Plan is how to describe one change.
type Plan struct {
	*connector.PreviewPlan
	change Change
	// says says what the change does to the target, without the system.
	says func(target i18n.Msg) i18n.Msg
	// sent are the rows of what the change sends.
	sent func() []connector.PreviewRow
}

// For is the plan for change c. It is never nil.
func For(c Change) *Plan {
	// An action's title is a text of its module, which the module's translations may translate.
	title := i18n.M(c.Title)
	if c.Title == "" {
		title = i18n.M(Humanize(c.Action))
	}
	plain := func(target i18n.Msg) i18n.Msg {
		subject := c.subject(target.English())
		if subject.English() == "" {
			return title
		}
		return i18n.F("%s: %s", title, subject)
	}
	generic := func(target i18n.Msg) i18n.Msg {
		if s, ok := c.sentence(target.English()); ok {
			return s
		}
		return plain(target)
	}
	if p, ok := c.Connector.(connector.Previewer); ok {
		if plan := p.PreviewPlan(c.Action, c.Input); plan != nil {
			return &Plan{PreviewPlan: plan, change: c, says: generic, sent: c.sent}
		}
	}
	key := ""
	if c.Connector != nil {
		key = c.Connector.Manifest().Key
	}
	switch key {
	case "ldap":
		if plan, sum := ldapPlan(c.Action, c.Input, c.Names); plan != nil {
			return &Plan{PreviewPlan: plan, change: c, says: func(target i18n.Msg) i18n.Msg {
				if target.English() == "" {
					target = i18n.F("an entry")
				}
				return sum(target)
			}, sent: c.sent}
		}
	case "http":
		return &Plan{PreviewPlan: httpPlan(c.Input), change: c, says: generic, sent: c.sent}
	}
	plan := &connector.PreviewPlan{Undo: connector.UndoUnknown, Build: func(map[string]any) (string, []connector.PreviewRow, error) {
		return "", c.sent(), nil
	}}
	return &Plan{PreviewPlan: plan, change: c, says: generic, sent: c.sent}
}

// Make is the preview of a change planned by p. before is what the plan's read returned, nil when
// there was no read; failed says the read was tried and failed. hide turns a value the person
// sees into what the change keeps: values the AI tool knows by a placeholder become that
// placeholder again. hide may be nil.
func (p *Plan) Make(before map[string]any, failed bool, now time.Time, hide func(string) string) *approval.Preview {
	if hide == nil {
		hide = func(s string) string { return s }
	}
	out := &approval.Preview{Own: p.change.action().Own, Undo: p.Undo, UndoHow: p.UndoHow, UndoMsg: kept(p.UndoMsg, nil, p.UndoHow)}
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
			rows = p.sent()
		}
	} else {
		rows = p.sent()
	}
	byID := p.change.byID()
	target = named(target, byID)
	out.Target = hide(cut(target))
	shown := func(s string) string { return hide(cut(s)) }
	for _, r := range rows {
		original := r
		if n := p.change.inRow(r.Field, r.Before, byID); n != "" {
			r.Before, r.BeforeMsg = n, nil
		}
		if n := p.change.inRow(r.Field, r.After, byID); n != "" {
			r.After, r.AfterMsg = n, nil
		}
		if n := p.change.option(r.Field, r.Before); n != "" {
			m := i18n.M(n)
			r.Before, r.BeforeMsg = n, &m
		}
		if n := p.change.option(r.Field, r.After); n != "" {
			m := i18n.M(n)
			r.After, r.AfterMsg = n, &m
		}
		// Keep the values as they are when naming them would hide a change.
		if original.HasBefore && original.Before != original.After && r.Before == r.After {
			r = original
		}
		row := approval.PreviewRow{Field: cut(r.Field), Before: shown(r.Before), After: shown(r.After), HasBefore: r.HasBefore}
		row.Field, row.FieldMsg = field(row.Field, r.FieldMsg, shown)
		row.BeforeMsg = kept(r.BeforeMsg, shown, row.Before)
		row.AfterMsg = kept(r.AfterMsg, shown, row.After)
		out.Rows = append(out.Rows, row)
		if len(out.Rows) == MaxRows {
			break
		}
	}
	// Each value is hidden by itself: the words around them are not data.
	does := MapValues(p.says(i18n.V(target)), func(s string) string { return hide(cut(s)) })
	out.Does = does.English()
	out.DoesMsg = kept(&does, nil, out.Does)
	sum := does
	if p.change.Connection != "" {
		sum = i18n.F(onConnection, does, i18n.V(p.change.Connection))
	}
	out.Summary = sum.English()
	out.SummaryMsg = kept(&sum, nil, out.Summary)
	return out
}

// Does says what the change does, as far as that is known without reading anything.
func (p *Plan) Does() i18n.Msg {
	target := ""
	if p.Build != nil {
		target, _, _ = p.Build(nil)
	}
	return MapValues(p.says(i18n.V(named(target, p.change.byID()))), cut)
}

// onConnection is a preview's summary: what the change does, and the name of its connection.
const onConnection = "%s (%s)"

// Hidden is p with hide applied to every value in it: those its sentences name, its target, each
// row's value now and after, and a value a row's field names, such as the group of "Member of
// Sales". The words around the values are not data and stay as written: the sentences', how to
// undo the change and the connection's name. A module's text in a row is searched as a whole,
// since it can be worked out from data, and so is any text kept without the form that tells its
// values from its words. p is not changed.
func Hidden(p approval.Preview, hide func(string) string) approval.Preview {
	sentence := func(text string, m *i18n.Msg) (string, *i18n.Msg) {
		if m == nil || m.Plain() || m.English() != text {
			return hide(text), nil
		}
		x := *m
		if x.Key == onConnection && !x.Module && len(x.Args) == 2 {
			x = i18n.F(onConnection, MapValues(x.Args[0], hide), x.Args[1])
		} else {
			x = MapValues(x, hide)
		}
		return x.English(), &x
	}
	cell := func(text string, m *i18n.Msg) (string, *i18n.Msg) {
		if m == nil || m.Plain() || m.English() != text {
			return hide(text), nil
		}
		x := m.Map(hide)
		return x.English(), &x
	}
	out := p
	out.Summary, out.SummaryMsg = sentence(p.Summary, p.SummaryMsg)
	out.Does, out.DoesMsg = sentence(p.Does, p.DoesMsg)
	out.Target = hide(p.Target)
	out.Rows = nil
	for _, r := range p.Rows {
		r.Field, r.FieldMsg = cell(r.Field, r.FieldMsg)
		r.Before, r.BeforeMsg = cell(r.Before, r.BeforeMsg)
		r.After, r.AfterMsg = cell(r.After, r.AfterMsg)
		out.Rows = append(out.Rows, r)
	}
	out.Warnings = nil
	for _, w := range p.Warnings {
		out.Warnings = append(out.Warnings, MapValues(w, hide))
	}
	return out
}

// field is a row's field with f applied to the texts of m, its other form, that may hold data. A
// module can work a field out from data, such as a person's name, so its texts are searched too.
// Without another form it is the name of a field.
func field(text string, m *i18n.Msg, f func(string) string) (string, *i18n.Msg) {
	if m == nil || m.Plain() || cut(m.English()) != text {
		return text, nil
	}
	x := m.Map(f)
	if whole := x.English(); cut(whole) != whole {
		return cut(whole), nil
	}
	return x.English(), &x
}

// MapValues is m with f applied to the values in it, and not to the words around them. m is not
// changed.
func MapValues(m i18n.Msg, f func(string) string) i18n.Msg {
	if m.Module && len(m.Holes) == 0 {
		return m
	}
	if m.Plain() {
		return i18n.V(f(m.Value))
	}
	if m.Module {
		return m.Map(f)
	}
	m.Args = slices.Clone(m.Args)
	for i := range m.Args {
		m.Args[i] = MapValues(m.Args[i], f)
	}
	return m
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

// MaxRows caps the rows of one preview.
const MaxRows = 40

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

// sent shows each input of the change and the value it sets, as the action's form has them: in
// its order, by their labels, with the names of choices and of picked things.
func (c Change) sent() []connector.PreviewRow {
	a, keys := c.action(), c.keys()
	var rows []connector.PreviewRow
	for _, k := range keys {
		p := a.InputProperty(k)
		v := c.value(p, c.Input[k])
		if n := c.Names[k]; n != "" {
			v = i18n.V(n)
		}
		rows = append(rows, connector.Row(label(k, p), v))
	}
	return rows
}

// keys are the change's inputs in the order of the action's form, then any it does not know.
func (c Change) keys() []string {
	keys := slices.DeleteFunc(c.action().InputKeys(), func(k string) bool { _, ok := c.Input[k]; return !ok })
	for _, k := range sortedKeys(c.Input) {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// label is what a form calls the property: its title, else its key in words.
func label(key string, p map[string]any) i18n.Msg {
	if s, _ := p[contract.WordTitle].(string); s != "" {
		return i18n.M(s)
	}
	return i18n.V(Humanize(key))
}

// value is Words(v) for a value of the property p, with the names p has for its choices, labels
// for what is inside it, and the names of picked things.
func (c Change) value(p map[string]any, v any) i18n.Msg {
	switch x := v.(type) {
	case []any:
		if len(x) == 0 {
			break
		}
		of := p
		if items, ok := p["items"].(map[string]any); ok && len(contract.PropertyKinds(p)) == 0 && len(contract.PropertyEnum(p)) == 0 {
			of = items
		}
		parts := make([]i18n.Msg, len(x))
		for i, e := range x {
			parts[i] = c.value(of, e)
		}
		return joined(parts, ", ")
	case map[string]any:
		if len(x) == 0 {
			break
		}
		props, _ := p["properties"].(map[string]any)
		var parts []i18n.Msg
		for _, k := range sortedKeys(x) {
			in, _ := props[k].(map[string]any)
			parts = append(parts, i18n.F("%s: %s", label(k, in), c.value(in, x[k])))
		}
		return joined(parts, "; ")
	case nil, bool:
	default:
		text := fmt.Sprint(x)
		if s := contract.PropertyOption(p, text); s != "" {
			return i18n.M(s)
		}
		if text != "" && slices.ContainsFunc(contract.PropertyEnum(p), func(e any) bool { return fmt.Sprint(e) == text }) {
			return i18n.V(Humanize(text))
		}
		if c.Name != nil && len(contract.PropertyKinds(p)) > 0 {
			if s := c.Name(p, x); s != "" {
				return i18n.V(s)
			}
		}
	}
	return words(v)
}

// joined are the parts with sep between them.
func joined(parts []i18n.Msg, sep string) i18n.Msg {
	holes := make([]string, len(parts))
	for i := range parts {
		holes[i] = "%s"
	}
	m := i18n.F(strings.Join(holes, sep), parts...)
	if !slices.ContainsFunc(parts, hasWords) {
		return i18n.V(m.English())
	}
	return m
}

// hasWords says m has a text another language can say differently.
func hasWords(m i18n.Msg) bool {
	if m.Plain() || m.Module || len(m.Args) == 0 {
		return !m.Plain()
	}
	return slices.ContainsFunc(m.Args, hasWords)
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
