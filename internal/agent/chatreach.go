// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/masking"
)

// chatReach is a chat's reach_json: where each tool's calls can carry values, the flows allowed
// between connections, and the connections' names. See Chat in agent.proto.
type chatReach struct {
	Tools map[string]toolReach `json:"tools"`
	Flows []chatFlow           `json:"flows"`
	Names map[string]string    `json:"connections"`
}

// toolReach is one tool's reach: Connections maps JSON pointers into the call's arguments to the
// connections a value there can get to. When the reach depends on an argument, By points at it
// and Of maps its value to such a pointer map.
type toolReach struct {
	Connections map[string][]string            `json:"connections"`
	By          string                         `json:"by"`
	Of          map[string]map[string][]string `json:"of"`
}

// chatFlow lets values of the given kinds (every kind when empty) read from one connection be
// filled in on another.
type chatFlow struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Kinds []string `json:"kinds"`
}

// parseReach reads reach_json. Empty input gives a reach that knows no tool, so no placeholder
// is filled in on any call.
func parseReach(raw []byte) (*chatReach, error) {
	r := &chatReach{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return r, nil
	}
	var wire struct {
		Tools map[string]struct {
			Connections map[string]connIDs            `json:"connections"`
			By          string                        `json:"by"`
			Of          map[string]map[string]connIDs `json:"of"`
		} `json:"tools"`
		Flows []struct {
			From  connID   `json:"from"`
			To    connID   `json:"to"`
			Kinds []string `json:"kinds"`
		} `json:"flows"`
		Names map[string]string `json:"connections"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&wire); err != nil {
		return nil, err
	}
	r.Tools = make(map[string]toolReach, len(wire.Tools))
	for name, t := range wire.Tools {
		tr := toolReach{By: t.By, Connections: map[string][]string{}}
		for p, ids := range t.Connections {
			tr.Connections[p] = ids
		}
		if t.Of != nil {
			tr.Of = make(map[string]map[string][]string, len(t.Of))
			for v, m := range t.Of {
				tr.Of[v] = make(map[string][]string, len(m))
				for p, ids := range m {
					tr.Of[v][p] = ids
				}
			}
		}
		r.Tools[name] = tr
	}
	for _, f := range wire.Flows {
		r.Flows = append(r.Flows, chatFlow{From: string(f.From), To: string(f.To), Kinds: f.Kinds})
	}
	r.Names = wire.Names
	return r, nil
}

// connID is a connection id sent as a string or a number.
type connID string

func (c *connID) UnmarshalJSON(b []byte) error {
	var v any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return err
	}
	s, ok := idString(v)
	if !ok {
		return fmt.Errorf("a connection id must be a string or a number, not %s", b)
	}
	*c = connID(s)
	return nil
}

// connIDs is a list of connection ids, each a string or a number.
type connIDs []string

func (c *connIDs) UnmarshalJSON(b []byte) error {
	var ids []connID
	if err := json.Unmarshal(b, &ids); err != nil {
		return err
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	*c = out
	return nil
}

func idString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	}
	return "", false
}

// parseOrigins reads a map of a key (a placeholder or a JSON pointer) to connection ids, as
// origins_json and a tool message's from hold them.
func parseOrigins(v any) (map[string][]string, error) {
	if v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("it must be an object of lists of connection ids")
	}
	out := make(map[string][]string, len(obj))
	for k, item := range obj {
		list, ok := item.([]any)
		if !ok {
			return nil, fmt.Errorf("%q must be a list of connection ids", k)
		}
		for _, id := range list {
			s, ok := idString(id)
			if !ok {
				return nil, fmt.Errorf("%q holds a connection id that is not a string or a number", k)
			}
			out[k] = append(out[k], s)
		}
	}
	return out, nil
}

// loadOrigins reads origins_json into the table.
func loadOrigins(t *masking.Table, raw []byte) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return err
	}
	m, err := parseOrigins(v)
	if err != nil {
		return err
	}
	for tok, conns := range m {
		t.AddOrigins(tok, conns)
	}
	return nil
}

// reachFor is the reach of a call to tool with the given arguments. A place no pointer covers,
// a tool the reach does not list, and an argument value Of does not list are unknown.
func (r *chatReach) reachFor(tool string, args any) masking.Reach {
	unknown := func(string) ([]string, bool) { return nil, false }
	tr, ok := r.Tools[tool]
	if !ok {
		return unknown
	}
	m := tr.Connections
	if tr.By != "" {
		v, found := valueAt(args, tr.By)
		if !found {
			return unknown
		}
		if m, ok = tr.Of[v]; !ok {
			return unknown
		}
	}
	return func(ptr string) ([]string, bool) {
		best, found := "", false
		for key := range m {
			if masking.Covers(key, ptr) && (!found || len(key) > len(best)) {
				best, found = key, true
			}
		}
		if !found {
			return nil, false
		}
		return m[best], true
	}
}

// valueAt is the string or number at JSON pointer ptr in v, as text.
func valueAt(v any, ptr string) (string, bool) {
	if ptr != "" {
		if !strings.HasPrefix(ptr, "/") {
			return "", false
		}
		for _, part := range strings.Split(ptr[1:], "/") {
			part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			switch x := v.(type) {
			case map[string]any:
				var ok bool
				if v, ok = x[part]; !ok {
					return "", false
				}
			case []any:
				i, err := strconv.Atoi(part)
				if err != nil || i < 0 || i >= len(x) {
					return "", false
				}
				v = x[i]
			default:
				return "", false
			}
		}
	}
	return idString(v)
}

// allowed reports whether a flow lets a value of kind read from connection from be filled in on
// connection to.
func (r *chatReach) allowed(from, to, kind string) bool {
	for _, f := range r.Flows {
		if f.From == from && f.To == to && (len(f.Kinds) == 0 || slices.Contains(f.Kinds, kind)) {
			return true
		}
	}
	return false
}

func (r *chatReach) name(id string) string {
	if n := r.Names[id]; n != "" {
		return n
	}
	return "connection " + id
}

// refusal is what a refused call carries: a message for the model and the person, and the
// placeholders that were stopped, with where they came from and where they would have gone. It
// holds no value.
func (r *chatReach) refusal(tool string, stopped []masking.Stopped) map[string]any {
	type group struct {
		kind     string
		from, to []string
		unknown  bool
		tokens   []string
	}
	var groups []*group
	unknown := false
	for _, st := range stopped {
		g := &group{kind: st.Kind, from: st.From, to: st.To, unknown: st.To == nil}
		if g.unknown {
			unknown = true
		}
		i := slices.IndexFunc(groups, func(o *group) bool {
			return o.kind == g.kind && o.unknown == g.unknown && slices.Equal(o.from, g.from) && slices.Equal(o.to, g.to)
		})
		if i < 0 {
			groups = append(groups, g)
			i = len(groups) - 1
		}
		groups[i].tokens = append(groups[i].tokens, st.Token)
	}
	list := make([]any, 0, len(groups))
	for _, g := range groups {
		var to any
		if !g.unknown {
			to = g.to
		}
		from := g.from
		if from == nil {
			from = []string{}
		}
		list = append(list, map[string]any{"tokens": g.tokens, "kind": g.kind, "from": from, "to": to})
	}
	names := func(ids []string) string {
		ns := make([]string, len(ids))
		for i, id := range ids {
			ns[i] = r.name(id)
		}
		sort.Strings(ns)
		return strings.Join(ns, " and ")
	}
	var b strings.Builder
	if unknown {
		fmt.Fprintf(&b, "incentru stopped this call: it does not know which connections %s reaches, so it fills in no placeholder in it.", tool)
	} else {
		b.WriteString("incentru stopped this call.")
	}
	for _, g := range groups {
		if g.unknown {
			continue
		}
		tokens := strings.Join(g.tokens, ", ")
		if len(g.from) == 0 {
			fmt.Fprintf(&b, " %s did not come from a connection, so incentru fills it in only on calls that reach none.", tokens)
			continue
		}
		from, to := names(g.from), names(g.to)
		fmt.Fprintf(&b, " %s came from %s, and this call would carry it to %s. To let %s values go from %s to %s, allow that flow.",
			tokens, from, to, g.kind, from, to)
	}
	return map[string]any{"message": b.String(), "stopped": list}
}
