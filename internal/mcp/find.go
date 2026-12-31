// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// maxFind is the most hits find returns per kind.
const maxFind = 50

func findTool() tool {
	return tool{name: toolFind, title: "Find people and things", readOnly: true,
		description: "Finds people, groups and other things (pages, orders, tickets, files, devices...) " +
			"across every connection at once, from the list incentru keeps on this machine, by any word of " +
			"their name, email address, login, title or id, and by plain words for what the systems say of " +
			"them, such as \"contractors in finance\", \"disabled accounts\" or \"group of ann example\". When " +
			"nothing fits, the closest names come back. With `compare`, it shows where one person or thing " +
			"differs between systems. Values come as placeholders, as from any other " +
			"read; use a connection's own tools to read or change what you found.",
		schema: map[string]any{"type": "object", "properties": map[string]any{
			"query": map[string]any{"type": "string", "description": "what to look for: a part of a name, or who or what is wanted in plain words"},
			"kinds": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
				"description": "only these kinds, such as person, group, ticket or order; empty for every kind"},
			"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": maxFind,
				"description": "at most this many of each kind (default 10)"},
			"compare": map[string]any{"type": "boolean", "description": "when exactly one person or thing fits, compare what each " +
				"system says of it: details and groups that are the same, different, only in one, not known or, " +
				"where a value is hidden from you, not_told"},
		}, "required": []string{"query"}}}
}

// findTool searches the index over the connections this session may use. Each connection's
// hits are masked as a read from it would be, so the placeholders match the session's others.
func (s *server) findTool(args map[string]any) (any, error) {
	q, _ := args["query"].(string)
	if strings.TrimSpace(q) == "" {
		return textResult("give words to look for in query", true), nil
	}
	var kinds []string
	if ks, ok := args["kinds"].([]any); ok {
		for _, k := range ks {
			if k, ok := k.(string); ok && k != "" {
				kinds = append(kinds, k)
			}
		}
	}
	limit := 10
	if n, ok := args["limit"].(json.Number); ok {
		if v, err := n.Int64(); err == nil {
			limit = min(max(int(v), 1), maxFind)
		}
	}
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	data, err := s.cfg.Load()
	if err != nil {
		return nil, err
	}
	// Placeholders in the query are filled in for each connection on its own, and a connection
	// a value may not go to is left out, so find never tells whether one system's value is in
	// another. Connections that get the same words are searched together.
	byID := map[string]*local.Connection{}
	queries := map[string][]string{}
	for i := range conns {
		revealed, stopped := s.table.RevealFor(q, conns[i].ID, data.FlowAllowed)
		if len(stopped) > 0 {
			continue
		}
		byID[conns[i].ID] = &conns[i]
		words := fmt.Sprint(revealed)
		queries[words] = append(queries[words], conns[i].ID)
	}
	type hits struct {
		People []map[string]any `json:"people,omitempty"`
		Groups []map[string]any `json:"groups,omitempty"`
		Things []map[string]any `json:"things,omitempty"`
	}
	per := map[string]*hits{}
	var matched []index.Hit
	closest, more := false, false // the names are only like the one asked for; more fit than limit
	var order []string
	at := func(conn string) *hits {
		if per[conn] == nil {
			per[conn] = &hits{}
			order = append(order, conn)
		}
		return per[conn]
	}
	for words, ids := range queries {
		searcher, err := s.cfg.Index.SearcherOf(s.kinds(conns, func(id string) bool { return slices.Contains(ids, id) }))
		if err != nil {
			return nil, err
		}
		found := searcher.Ask(words, index.Options{Kinds: kinds, Limit: limit, WholeWords: true, Words: index.WordsIn(i18n.Supported()...)})
		closest = closest || found.Closest
		for _, g := range found.Groups {
			more = more || g.More > 0
			for _, h := range g.Hits {
				matched = append(matched, h)
				switch {
				case h.Person != nil:
					for _, r := range h.Person.Accounts {
						a := r.Account
						p := map[string]any{"id": a.ID, "name": a.Name, "email": a.Email, "login": a.Login, "off": a.Off,
							"admin": a.Admin, "groups": searcher.People.AccountGroups(r)}
						at(r.Snap.Conn).People = append(at(r.Snap.Conn).People, p)
					}
				case h.Group != nil:
					at(h.Snap.Conn).Groups = append(at(h.Snap.Conn).Groups,
						map[string]any{"id": h.Group.ID, "name": h.Group.Name, "email": h.Group.Email})
				case h.Record != nil:
					r := h.Record
					th := map[string]any{"kind": r.Kind, "id": r.ID, "title": r.Title, "state": r.State}
					at(h.Snap.Conn).Things = append(at(h.Snap.Conn).Things, th)
				}
			}
		}
	}
	if compare, _ := args["compare"].(bool); compare && !closest && !more {
		out, err := s.compareFound(conns, byID, data.Connections, matched)
		if out != nil || err != nil {
			return out, err
		}
	}
	var parts []string
	var taint *readInfo
	for _, id := range order {
		conn := byID[id]
		raw, err := json.Marshal(per[id])
		if err != nil {
			return nil, err
		}
		text, rep := s.maskOutput(conn, raw, outputRecords)
		c, _ := s.cfg.Registry.Get(conn.Connector)
		if info := (readInfo{conn: conn.Name, outside: c != nil && outsideContent(conn, c), rep: rep}); info.taints() && taint == nil {
			taint = &info
		}
		name, _ := json.Marshal(conn.Name)
		parts = append(parts, `{"connection":`+string(name)+`,"found":`+text+`}`)
	}
	slices.Sort(parts)
	out := textResult("["+strings.Join(parts, ",")+"]", false)
	if taint != nil {
		out[readKey] = *taint
	}
	return out, nil
}
