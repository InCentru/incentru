// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"maps"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// findTyped is in with each thing someone typed, by its id, name, tag or number, replaced by the
// picked form of the one thing it names in conns. A text that names nothing there, or several
// things, is an InputError, whether or not the input is required. While incentru has no list yet
// of a system the thing can be in, a text it does not find stays as it is. So does a number in a
// task of one's own: an order or a ticket can be newer than the list.
func (d Def) findTyped(in map[string]any, conns []Conn, s *index.Searcher) (map[string]any, error) {
	if s == nil || d.Action {
		return in, nil
	}
	out := maps.Clone(in)
	for _, x := range d.Inputs {
		v := in[x.Key]
		if _, picked := v.(map[string]any); picked || empty(v) || x.Type == index.KindPerson || !contract.IsIndexKind(x.Type) {
			continue
		}
		if d.Own != nil {
			if byName(x.Field) || x.Field == "" || x.Within != "" {
				continue
			}
			conns = systemsFor(d, x)
		}
		f := &finder{in: x, conns: holding(x, conns, s), refs: true}
		if len(f.conns) == 0 {
			continue
		}
		f.fill(s, byAny, "")
		f.number = d.Own != nil
		if !x.Many {
			one, err := f.typed(v)
			if err != nil {
				return nil, err
			}
			out[x.Key] = one
			continue
		}
		all := slices.Clone(items(v))
		for i, y := range all {
			one, err := f.typed(y)
			if err != nil {
				return nil, err
			}
			all[i] = one
		}
		out[x.Key] = all
	}
	return out, nil
}

// typed is the picked form of the one thing v names, or v when it is picked already or can only be
// looked up in the system.
func (f *finder) typed(v any) (any, error) {
	if _, picked := v.(map[string]any); picked {
		return v, nil
	}
	text := idText(v)
	list := written(f.by[foldText(text)], text)
	switch {
	case len(list) == 1:
		return list[0].value, nil
	case len(list) > 1:
		// The text itself is not repeated: an AI tool may have given it without seeing it.
		return nil, &InputError{f.in.Key, i18n.F("%s: what you gave fits %s in %s. Pick the one you mean, or give something only it has.",
			i18n.M(f.in.Label), i18n.P(len(list), "%d thing", "%d things"), i18n.V(f.systems()))}
	case f.number && onlyDigits.MatchString(text):
		return v, nil
	case len(f.known) == len(f.conns):
		return nil, &InputError{f.in.Key, i18n.F("%s: nothing in %s has the name or number you gave.", i18n.M(f.in.Label), i18n.V(f.systems()))}
	}
	return v, nil
}

// holding are those of conns that list things the input takes, or all of them when none does.
func holding(in contract.TaskInput, conns []Conn, s *index.Searcher) []Conn {
	kinds := kindsOf(in)
	var out []Conn
	for _, c := range conns {
		m, snap := c.Module(), snapOf(s, c)
		if m != nil && m.Index != nil && slices.ContainsFunc(m.Index.Kinds, func(k contract.IndexKind) bool { return slices.Contains(kinds, k.Kind) }) ||
			snap != nil && (slices.ContainsFunc(snap.Records, func(r index.Record) bool { return slices.Contains(kinds, r.Kind) }) ||
				slices.Contains(kinds, index.KindGroup) && len(snap.Groups) > 0) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return conns
	}
	return out
}

// typedIn are the connections a typed thing is looked for in, for the task's part on c: that one
// alone when the task runs apart on each, else every one that is not turned off.
func (p *Plan) typedIn(d Def, c Conn) []Conn {
	if d.Every {
		return []Conn{c}
	}
	var out []Conn
	for _, part := range d.Parts {
		if on, ok := p.req.Systems[part.Conn.Name]; (!ok || on) && !slices.ContainsFunc(out, func(x Conn) bool { return x.ID == part.Conn.ID }) {
			out = append(out, part.Conn)
		}
	}
	return out
}
