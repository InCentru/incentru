// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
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
func (s *server) findTool(ctx context.Context, args map[string]any) (any, error) {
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
	compare, _ := args["compare"].(bool)
	var matches []*findMatch
	var matched []index.Hit
	vague := false // the names are only like the one asked for, or more fit than limit
	for words, ids := range queries {
		q := findQuery{Words: words, Kinds: kinds, Limit: limit, Visible: make(map[string]index.Kinds)}
		sees := s.kinds(conns, func(id string) bool { return slices.Contains(ids, id) })
		for _, id := range ids {
			if k, ok := sees(id); ok {
				q.Visible[id] = k
			}
		}
		if len(q.Visible) == 0 {
			continue
		}
		var found *findFound
		if compare {
			// A comparison goes on from the entries that matched, which only a search here gives.
			found, err = q.search(ctx, s.cfg.Index)
		} else {
			found, err = q.lookup(ctx, s.cfg.Index)
		}
		if err != nil {
			return nil, err
		}
		matches = append(matches, found.matches...)
		matched = append(matched, found.hits...)
		vague = vague || found.vague
	}
	if compare && !vague {
		out, err := s.compareFound(conns, byID, data.Connections, matched)
		if out != nil || err != nil {
			return out, err
		}
	}
	var parts []string
	var taint *readInfo
	for _, m := range matches {
		conn := byID[m.Conn]
		raw, err := json.Marshal(m.Found)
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

// Visible limits the search before people are linked across systems. A missing
// connection allows nothing, an explicit nil allows all its lists.
type findQuery struct {
	Words   string
	Kinds   []string
	Limit   int
	Visible map[string]index.Kinds
}

type findMatch struct {
	Conn  string
	Found findHits
}

// findFound is what a search found. Only matches come back from a shared search.
type findFound struct {
	matches []*findMatch
	hits    []index.Hit
	vague   bool
}

type findHits struct {
	People []map[string]any `json:"people,omitempty"`
	Groups []map[string]any `json:"groups,omitempty"`
	Things []map[string]any `json:"things,omitempty"`
}

func (q findQuery) search(ctx context.Context, cache *index.Cache) (*findFound, error) {
	searcher, err := cache.SearcherOf(func(id string) (index.Kinds, bool) {
		k, ok := q.Visible[id]
		return k, ok
	})
	if err != nil {
		return nil, err
	}
	per := map[string]*findMatch{}
	out := &findFound{}
	at := func(conn string) *findHits {
		if per[conn] == nil {
			per[conn] = &findMatch{Conn: conn}
			out.matches = append(out.matches, per[conn])
		}
		return &per[conn].Found
	}
	opts := index.Options{Kinds: q.Kinds, Limit: q.Limit, WholeWords: true, Words: index.WordsIn(i18n.Supported()...)}
	answer := searcher.AskContext(ctx, q.Words, opts)
	out.vague = answer.Closest
	for _, g := range answer.Groups {
		out.vague = out.vague || g.More > 0
		out.hits = append(out.hits, g.Hits...)
		for _, h := range g.Hits {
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
	return out, ctx.Err()
}
