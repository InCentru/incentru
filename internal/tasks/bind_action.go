// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// sendKey names, in a bound person or thing of an action's form, the value the action is sent.
const sendKey = "send"

// bindAction binds the checked inputs of one action's form to its connection. What a person
// picked becomes the value the action's schema takes: an id, an email address, a login, a title or
// a ref. What they typed is sent as typed when the system's list does not have it, since the list
// can be older than the thing, and always for a title or a ref. The message is why the action
// cannot run, such as a picked person or thing that is not in this system, or that is inside
// something other than what the form says.
func bindAction(inputs []contract.TaskInput, checked map[string]any, c Conn, a *contract.Action, s *index.Searcher) (map[string]any, *i18n.Msg) {
	out := make(map[string]any, len(checked))
	for k, v := range checked {
		out[k] = v
	}
	snap := snapOf(s, c)
	for _, in := range inputs {
		if !contract.IsIndexKind(in.Type) {
			continue
		}
		v := checked[in.Key]
		if empty(v) {
			continue
		}
		p := a.InputProperty(in.Key)
		field := pickField(p)
		number := hasType(p, "integer") || hasType(p, "number")
		if of, ok := p["items"].(map[string]any); ok && in.Many {
			number = hasType(of, "integer") || hasType(of, "number")
		}
		one := func(v any) (any, *i18n.Msg) {
			text, msg := pickedValue(in, v, field, c, s, snap)
			if msg != nil || !number {
				return text, msg
			}
			n, err := strconv.ParseFloat(text, 64)
			if err != nil {
				m := i18n.F("%s is not filled in the right way.", i18n.M(in.Label))
				return nil, &m
			}
			return n, nil
		}
		if !in.Many {
			value, msg := one(v)
			if msg != nil {
				return out, msg
			}
			out[in.Key] = map[string]any{sendKey: value}
			continue
		}
		values := []any{}
		for _, item := range items(v) {
			value, msg := one(item)
			if msg != nil {
				return out, msg
			}
			if !slices.Contains(values, value) {
				values = append(values, value)
			}
		}
		out[in.Key] = map[string]any{sendKey: values}
	}
	return out, checkPlaces(inputs, checked, out, c, snap)
}

// items are the things given for an input that takes several: a list, or text with one on each
// line or between commas.
func items(v any) []any {
	switch x := v.(type) {
	case []any:
		return slices.DeleteFunc(slices.Clone(x), empty)
	case string:
		return splitList(x)
	}
	return []any{v}
}

// splitList are the items of a text, one on each line or between commas.
func splitList(text string) []any {
	var out []any
	for _, s := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == ',' }) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// pickedValue is the field of one picked or typed person or thing, for connection c.
func pickedValue(in contract.TaskInput, v any, field string, c Conn, s *index.Searcher, snap *index.Snapshot) (string, *i18n.Msg) {
	picked, isPicked := v.(map[string]any)
	var b map[string]any
	var name string
	if in.Type == index.KindPerson {
		if !isPicked {
			return typedPerson(idText(v), field, c, s, snap), nil
		}
		if id, _ := picked["person"].(string); s == nil || s.People.ByID[id] == nil {
			m := i18n.F("That person is no longer in what incentru found in your systems. Pick them again.")
			return "", &m
		}
		b, name = bindPerson(v, c, s, snap)
	} else if byName(field) {
		if !isPicked {
			// A typed 12 is number 12, never the thing whose id is 12.
			return idText(v), nil
		}
		return pickedName(in, picked, field, c, snap)
	} else {
		kind := in.Type
		if k, _ := picked["kind"].(string); slices.Contains(in.Kinds, k) {
			kind = k
		}
		b, name = bindRecord(kind, v, c, snap)
		// An id is only known within its kind: order 12 is not post 12.
		if snap != nil && kind != index.KindGroup && b["elsewhere"] != true {
			id, _ := b["id"].(string)
			b["found"] = slices.ContainsFunc(snap.Records, func(r index.Record) bool {
				return r.ID == id && slices.Contains(in.Kinds, r.Kind)
			})
		}
	}
	if !isPicked {
		if value, _ := b[field].(string); b["found"] == true && value != "" {
			return value, nil
		}
		return idText(v), nil
	}
	if t, _ := picked["title"].(string); t != "" {
		name = t
	}
	var m i18n.Msg
	value, _ := b[field].(string)
	switch {
	case b["elsewhere"] == true:
		m = i18n.F("%s is in another system.", i18n.V(name))
	case b["found"] != true && in.Type == index.KindPerson && (snap != nil || value == ""):
		m = i18n.F("%s has no account in %s.", i18n.V(name), i18n.V(c.Name))
	case b["found"] != true && in.Type != index.KindPerson && snap != nil:
		m = i18n.F("%s is not in %s.", i18n.V(name), i18n.V(c.Name))
	case value == "" && field == "email":
		m = i18n.F("%s has no email address in %s.", i18n.V(name), i18n.V(c.Name))
	case value == "":
		m = i18n.F("%s cannot be used here.", i18n.V(name))
	default:
		return value, nil
	}
	return "", &m
}

// pickedName is the title or the ref of a picked thing, for connection c.
func pickedName(in contract.TaskInput, picked map[string]any, field string, c Conn, snap *index.Snapshot) (string, *i18n.Msg) {
	name := pickedTitle(picked)
	if elsewhere(picked, c) {
		m := i18n.F("%s is in another system.", i18n.V(name))
		return "", &m
	}
	things := thingsOf(in, picked, snap)
	var m i18n.Msg
	switch {
	case len(things) == 0:
		m = i18n.F("%s is not in %s.", i18n.V(name), i18n.V(c.Name))
	case len(things) > 1 && field == contract.FieldRef:
		m = i18n.F("%s fits more than one thing in %s, so incentru cannot tell which one you mean.", i18n.V(name), i18n.V(c.Name))
	case field == contract.FieldTitle && things[0].title != "":
		return things[0].title, nil
	case field == contract.FieldRef && things[0].ref != "":
		return things[0].ref, nil
	case field == contract.FieldTitle:
		m = i18n.F("%s has no name in what incentru found in %s. Refresh the system, then pick it again.", i18n.V(name), i18n.V(c.Name))
	default:
		m = i18n.F("%s has no number or short name in what incentru found in %s. Refresh the system, then pick it again.", i18n.V(name), i18n.V(c.Name))
	}
	return "", &m
}

// pickedTitle is what a person calls a picked thing.
func pickedTitle(picked map[string]any) string {
	title, _ := picked["title"].(string)
	return cmp.Or(title, idText(picked["id"]))
}

// elsewhere says the picked thing is in another system than connection c.
func elsewhere(picked map[string]any, c Conn) bool {
	sys, _ := picked["system"].(string)
	return sys != "" && sys != c.Name && sys != c.ID
}

// thing is what the index says of a picked thing.
type thing struct{ title, ref, within string }

// thingsOf are the things a picked value of input in can mean. An id is only known within its kind
// and its list: issue 12 is not repository 12.
func thingsOf(in contract.TaskInput, picked map[string]any, snap *index.Snapshot) []thing {
	kind := in.Type
	if k, _ := picked["kind"].(string); slices.Contains(in.Kinds, k) {
		kind = k
	}
	id := idText(picked["id"])
	var things []thing
	if snap != nil && kind == index.KindGroup {
		for _, g := range snap.Groups {
			if g.ID == id {
				things = append(things, thing{g.Name, g.Ref, g.Within})
			}
		}
	} else if snap != nil {
		for _, r := range snap.Records {
			if r.ID == id && r.Kind == kind && (in.List == "" || snap.EntryLabel(r.Kind, r.Entry) == in.List) {
				things = append(things, thing{r.Title, r.Ref, r.Within})
			}
		}
	}
	if len(things) > 1 {
		// The same id in several lists: the picked title tells which one is meant.
		title, _ := picked["title"].(string)
		things = slices.DeleteFunc(things, func(t thing) bool { return t.title != title })
	}
	return things
}

// typedPerson is the field of the person someone typed, for connection c: the account of its
// system with that id, email or login, else the account of whoever has that email elsewhere, else
// the text itself. An id or a login of another system is never looked up: account 5 there can be
// someone else here.
func typedPerson(text, field string, c Conn, s *index.Searcher, snap *index.Snapshot) string {
	if snap == nil {
		return text
	}
	value := func(a *index.Account) string {
		switch field {
		case "id":
			return cmp.Or(a.ID, text)
		case "login":
			return cmp.Or(a.Login, text)
		}
		if all := a.AllEmails(); a.Email == "" && len(all) > 0 {
			return all[0]
		}
		return cmp.Or(a.Email, text)
	}
	for _, is := range []func(a *index.Account) bool{
		func(a *index.Account) bool { return a.ID == text },
		func(a *index.Account) bool { return slices.Contains(a.AllEmails(), strings.ToLower(text)) },
		func(a *index.Account) bool { return a.Login != "" && strings.EqualFold(a.Login, text) },
	} {
		for i := range snap.Accounts {
			if is(&snap.Accounts[i]) {
				return value(&snap.Accounts[i])
			}
		}
	}
	if strings.Contains(text, "@") {
		if b, _ := bindPerson(text, c, s, snap); b["found"] == true {
			if v, _ := b[field].(string); v != "" {
				return v
			}
		}
	}
	return text
}

// idText is a typed value as text; a number is written in full.
func idText(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// namesIn finds what a person calls the thing an action's input sends the id of, in what the index
// holds of the system. An email, a login or a title already says who or what it is, and a ref stays
// as it is sent, since issue 7 of one repository is not issue 7 of another. An id that more than one
// thing has, of the kinds and the list the input picks from, stays an id.
func namesIn(snap *index.Snapshot) func(p map[string]any, id any) string {
	if snap == nil {
		return nil
	}
	return func(p map[string]any, v any) string {
		id := idText(v)
		if id == "" || pickField(p) != "id" {
			return ""
		}
		kinds := contract.PropertyKinds(p)
		list, _ := p[contract.WordList].(string)
		var names []string
		add := func(name string) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
		if slices.Contains(kinds, index.KindPerson) {
			for _, a := range snap.Accounts {
				if a.ID == id {
					add(cmp.Or(a.Name, a.Email, a.Login))
				}
			}
		}
		if slices.Contains(kinds, index.KindGroup) {
			for _, g := range snap.Groups {
				if g.ID == id {
					add(g.Name)
				}
			}
		}
		for _, r := range snap.Records {
			if r.ID == id && slices.Contains(kinds, r.Kind) && (list == "" || snap.EntryLabel(r.Kind, r.Entry) == list) {
				add(r.Title)
			}
		}
		if len(names) != 1 {
			return ""
		}
		return names[0]
	}
}
