// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

// maxSubjects is how many things a change's subject names.
const maxSubjects = 3

var (
	idKey     = regexp.MustCompile(`(?i)(^|_)(ids?|dn|key|tag|number|ref|login|sys_ids?)$`)
	personKey = regexp.MustCompile(`(?i)(^|_)(user|member|person|people|assignee|owner|agent|email|login|account)(_|$)`)
	number    = regexp.MustCompile(`^[0-9]+$`)
	idSuffix  = regexp.MustCompile(`(?i)[ _-]+(ids?|dn)$`)
)

// HoldsID says the input named key, with property p, holds what a system tells a thing by rather
// than an amount or a text.
func HoldsID(key string, p map[string]any) bool {
	return len(contract.PropertyKinds(p)) > 0 || idKey.MatchString(key)
}

// Text is the text of an id: a number as it is written, and "" for anything that is not one value.
func Text(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

// action is what the module says about the change's action. It is never nil.
func (c Change) action() *contract.Action {
	if m := connector.ModuleOf(c.Connector); m != nil && m.Actions[c.Action] != nil {
		return m.Actions[c.Action]
	}
	return &contract.Action{}
}

// name is what a person calls what input k holds, or "" when that is not known.
func (c Change) name(k string) string {
	if n := c.Names[k]; n != "" {
		return n
	}
	p, v := c.action().InputProperty(k), c.Input[k]
	if c.Name == nil || len(contract.PropertyKinds(p)) == 0 {
		return ""
	}
	list, ok := v.([]any)
	if !ok {
		return c.Name(p, v)
	}
	if len(list) == 0 || len(list) > maxSubjects {
		return ""
	}
	var names []string
	for _, x := range list {
		n := c.Name(p, x)
		if n == "" {
			return ""
		}
		names = append(names, n)
	}
	return strings.Join(names, ", ")
}

// byID are the names of the ids the change sends. An id two inputs name differently is left out,
// and so is a number that is also the id of something whose name is not known: order 5 is not
// customer 5.
func (c Change) byID() map[string]string {
	out := map[string]string{}
	for k, v := range c.Input {
		id := Text(v)
		if id == "" {
			continue
		}
		n := c.name(k)
		if n == "" && !(number.MatchString(id) && HoldsID(k, c.action().InputProperty(k))) {
			continue
		}
		if old, ok := out[id]; ok && old != n {
			n = ""
		}
		out[id] = n
	}
	return out
}

// inRow is the name of the thing whose id is the value of the row called field, or "". A number
// is only an id in a row that is called what the id is of: a stock of 5 is not product 5.
func (c Change) inRow(field, value string, byID map[string]string) string {
	n := byID[value]
	if n == "" || !number.MatchString(value) {
		return n
	}
	for k, v := range c.Input {
		if Text(v) == value && c.name(k) == n && strings.EqualFold(field, Humanize(idSuffix.ReplaceAllString(k, ""))) {
			return n
		}
	}
	return ""
}

// option is the name the form has for value in the row called field, or "": a row called "Role"
// shows "End user" for end-user when the action's input of that name offers it as a choice.
func (c Change) option(field, value string) string {
	if value == "" {
		return ""
	}
	a := c.action()
	for _, k := range a.InputKeys() {
		p := a.InputProperty(k)
		if !strings.EqualFold(field, label(k, p).English()) && !strings.EqualFold(field, Humanize(k)) {
			continue
		}
		if n := contract.PropertyOption(p, value); n != "" {
			return n
		}
	}
	return ""
}

// named is a target with an id in it, "<id>" or "<word> <id>", replaced by its name.
func named(target string, byID map[string]string) string {
	target = strings.TrimSpace(target)
	if n := byID[target]; n != "" {
		return n
	}
	if word, id, ok := strings.Cut(target, " "); ok && word != "" {
		if n := byID[id]; n != "" {
			return n
		}
	}
	return target
}

// subject is what the change is about: target, else what its inputs hold, people first. A thing
// without a known name shows as its id with a word that says what it is.
func (c Change) subject(target string) i18n.Msg {
	keys := c.keys()
	slices.SortStableFunc(keys, func(a, b string) int {
		return rank(personKey.MatchString(a)) - rank(personKey.MatchString(b))
	})
	var names, ids []i18n.Msg
	bare := false
	for _, k := range keys {
		p := c.action().InputProperty(k)
		id := Text(c.Input[k])
		n := c.name(k)
		switch {
		case n != "":
			if !strings.Contains(target, n) && !slices.ContainsFunc(names, func(m i18n.Msg) bool { return m.Value == n }) {
				names = append(names, i18n.V(n))
			}
		case id != "" && HoldsID(k, p):
			bare = bare || id == target
			if !strings.Contains(target, id) || id == target {
				ids = append(ids, i18n.F("%s %s", word(k, p), i18n.V(id)))
			}
		}
	}
	if (target == "" || bare) && len(names) == 0 && c.Who != "" {
		return i18n.V(c.Who)
	}
	var parts []i18n.Msg
	if target != "" && !bare {
		parts = append(parts, i18n.V(target))
		// What the module names is enough, besides the things whose names are known.
		ids = nil
	}
	parts = append(append(parts, names...), ids...)
	return joined(parts[:min(len(parts), maxSubjects)], ", ")
}

func rank(first bool) int {
	if first {
		return 0
	}
	return 1
}

// word says what the id in input key is: its label, or its key in words without "id".
func word(key string, p map[string]any) i18n.Msg {
	l := label(key, p)
	if l.Module {
		return l // the module's translations have the whole label
	}
	if short := idSuffix.ReplaceAllString(l.Value, ""); short != "" {
		return i18n.V(short)
	}
	return l
}

// sentence is the change in the module's own words (contract.Says), or false when it has none
// whose every part is known.
func (c Change) sentence(target string) (i18n.Msg, bool) {
	a := c.action()
	in := maps.Clone(a.Defaults)
	if in == nil {
		in = map[string]any{}
	}
	maps.Copy(in, c.Input)
	for _, s := range a.Says {
		if s.If != "" {
			v, err := connector.EvalTask(s.If, map[string]any{"input": in})
			if err != nil {
				return i18n.Msg{}, false
			}
			if v != true {
				continue
			}
		}
		m := i18n.Msg{Key: s.Text, Module: true}
		for _, h := range s.Holes() {
			part, ok := c.hole(h, in, target)
			if !ok {
				return i18n.Msg{}, false
			}
			if m.Holes == nil {
				m.Holes = map[string]i18n.Msg{}
			}
			m.Holes[h] = part
		}
		return m, true
	}
	return i18n.Msg{}, false
}

// needsName says whether v, a value of the input named key with property p, is an id a sentence
// can't show without its name. A title, a login and an email address are what people call the
// thing already. An input that takes a login or an email address often takes an id too: a login of
// digits only, or an email address without an @, counts as one.
func needsName(key string, p map[string]any, v any) bool {
	switch p[contract.WordField] {
	case contract.FieldTitle:
		return false
	case "login":
		return number.MatchString(Text(v))
	}
	return HoldsID(key, p) && !strings.Contains(Text(v), "@")
}

// hole is what fills the part of a sentence named after input h: the name of what the input
// holds, else its value in words. ok is false when that is empty, or an id without a name.
func (c Change) hole(h string, in map[string]any, target string) (i18n.Msg, bool) {
	p := c.action().InputProperty(h)
	if h == contract.SaysTarget && p == nil {
		if target == "" {
			return i18n.Msg{}, false
		}
		for k, v := range c.Input {
			if Text(v) == target && c.name(k) == "" && needsName(k, c.action().InputProperty(k), v) {
				return i18n.Msg{}, false
			}
		}
		return i18n.V(target), true
	}
	if n := c.name(h); n != "" {
		return i18n.V(n), true
	}
	v := in[h]
	list, many := v.([]any)
	if !many {
		if v == nil || Words(v) == "nothing" || needsName(h, p, v) {
			return i18n.Msg{}, false
		}
		return c.value(p, v), true
	}
	if len(list) == 0 {
		return i18n.Msg{}, false
	}
	of := p
	if items, ok := p["items"].(map[string]any); ok && len(contract.PropertyKinds(p)) == 0 && len(contract.PropertyEnum(p)) == 0 {
		of = items
	}
	var parts []i18n.Msg
	for _, x := range list[:min(len(list), maxSubjects)] {
		n := ""
		if c.Name != nil {
			n = c.Name(of, x)
		}
		switch {
		case n != "":
			parts = append(parts, i18n.V(n))
		case needsName(h, of, x):
			return i18n.Msg{}, false
		default:
			parts = append(parts, c.value(of, x))
		}
	}
	all := joined(parts, ", ")
	if more := len(list) - maxSubjects; more > 0 {
		all = i18n.F("%s and %s more", all, i18n.V(strconv.Itoa(more)))
	}
	return all, true
}
