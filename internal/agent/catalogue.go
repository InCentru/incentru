// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"log/slog"
	"maps"
	"slices"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/masking"
)

// CatalogueRow is one field of a connection's catalogue, with the class the masking gives it and
// the evidence for it.
type CatalogueRow struct {
	Field string
	// Class is what the field holds, from the strongest source that classes it.
	Class masking.Classed
	// Kind is the kind of placeholder a hidden value gets.
	Kind string
	// Type and Description are what the system's schema says of the field.
	Type, Description string
	// From lists where the field was seen: FromSchema, FromModule, FromResults.
	From []string
	// New is set for a field first seen after the connection's first inventory that the owner
	// has not classed: it is hidden until then.
	New bool
	// Suggest is a looser class the field's values suggest, never applied; SuggestWhy says why.
	Suggest    masking.Class
	SuggestWhy string
	// Rule is what the model gets of the field on the connection (masking.Settings.Rule),
	// RuleBy what decides it, and Rules the rules a choice for this connection alone can give it
	// (masking.Settings.RuleChoices).
	Rule, RuleBy string
	Rules        []string
	// Evidence is what each source says, strongest source first.
	Evidence []masking.Classed
}

// Catalogue lists the fields of connection id, which uses connector key: the ones its system's
// schema, its connector module and its own settings (declared) describe, the ones its results
// carried, as saved in dir, and the ones s's lists and the owner's choices name. Each comes with
// the class s gives it on the connection. The reasons the rows give are written in lang.
func Catalogue(lang, dir string, reg *connector.Registry, id, key string, declared map[string]connector.FieldClass, s masking.Settings) []CatalogueRow {
	f := newFieldClasses(reg, dir, slog.New(slog.DiscardHandler))
	f.lang = lang
	f.declare(id, key, declared)
	c := f.conns[id]
	module := f.moduleFields(key)
	evidence := f.Evidence(id)
	s.Schemas = settled{id, f.Classes(id), evidence}

	fields := map[string]bool{}
	for _, m := range []map[string]connector.FieldClass{c.Schema, declared, module} {
		for name := range m {
			fields[name] = true
		}
	}
	for name := range c.Fields {
		fields[name] = true
	}
	for name, cl := range ConnectionClasses(reg, key, c.Schema, declared) {
		if cl.Class != "" {
			fields[name] = true
		}
	}
	for name := range s.Plain {
		fields[name] = true
	}
	for name := range s.Text {
		fields[name] = true
	}
	for _, ch := range s.Classes {
		if ch.Conn == "" || ch.Conn == id {
			fields[ch.Field] = true
		}
	}
	for _, e := range s.Exceptions {
		if e.Conn == "" || e.Conn == id {
			fields[e.Field] = true
		}
	}

	out := make([]CatalogueRow, 0, len(fields))
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		row := CatalogueRow{Field: name, Class: s.Class(name, id), Kind: s.Kind(name, id),
			Evidence: s.Explain(name, id), From: slices.Clone(c.Fields[name].From)}
		for _, src := range []struct {
			m    map[string]connector.FieldClass
			from string
		}{{c.Schema, FromSchema}, {declared, FromSchema}, {module, FromModule}} {
			fc, ok := src.m[name]
			if !ok {
				continue
			}
			if row.Type == "" {
				row.Type = fc.Type
			}
			if row.Description == "" {
				row.Description = fc.Description
			}
			if !slices.Contains(row.From, src.from) {
				row.From = append(row.From, src.from)
			}
		}
		slices.Sort(row.From)
		found := evidence[name]
		row.New = found.New && !slices.ContainsFunc(row.Evidence, func(c masking.Classed) bool { return c.Source == masking.SourceYou })
		if found.Suggest != "" && found.Suggest != row.Class.Class {
			row.Suggest, row.SuggestWhy = found.Suggest, found.SuggestWhy
		}
		row.Rule, row.RuleBy, row.Rules = s.RuleChoices(name, id)
		out = append(out, row)
	}
	return out
}

// PreviewSchemas gives the classes that the system's schema saved in dir, the connector module
// and the connection's own settings (declared) set on connection id, which uses connector key,
// for masking a record the owner looks at. Nothing it masks is noted as a field seen.
func PreviewSchemas(dir string, reg *connector.Registry, id, key string, declared map[string]connector.FieldClass) masking.Schemas {
	f := newFieldClasses(reg, dir, slog.New(slog.DiscardHandler))
	f.declare(id, key, declared)
	return masking.Unobserved(f)
}

// Previews reads what dir has once and gives PreviewSchemas for each connection it is asked for,
// worked out once, with the fields known of the connection and their types.
func Previews(dir string, reg *connector.Registry) func(id, key string, declared map[string]connector.FieldClass) (masking.Schemas, map[string]string) {
	f := newFieldClasses(reg, dir, slog.New(slog.DiscardHandler))
	return func(id, key string, declared map[string]connector.FieldClass) (masking.Schemas, map[string]string) {
		f.declare(id, key, declared)
		types := map[string]string{}
		for name := range f.conns[id].Fields {
			types[name] = ""
		}
		for _, src := range []map[string]connector.FieldClass{f.conns[id].Schema, declared, f.moduleFields(key)} {
			for name, fc := range src {
				if types[name] == "" {
					types[name] = fc.Type
				}
			}
		}
		return settled{id, f.Classes(id), f.Evidence(id)}, types
	}
}

// settled is what is known of one connection's fields at one moment.
type settled struct {
	conn    string
	classes map[string]masking.Classed
	found   map[string]masking.Found
}

func (s settled) Classes(conn string) map[string]masking.Classed {
	if conn != s.conn {
		return nil
	}
	return s.classes
}

func (s settled) Evidence(conn string) map[string]masking.Found {
	if conn != s.conn {
		return nil
	}
	return s.found
}
