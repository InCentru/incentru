// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/tasks"
)

const toolAsk = "ask_to_see"

type fieldRef struct{ conn, field string }

func (s *server) eligible(f fieldRef) bool {
	return s.cfg.ShowField != nil && s.cfg.NodeID == "" && s.cfg.Rules.Current() == nil && !slices.Contains(s.dismissed, suggest.Key(f.conn, f.field)) && s.cfg.Masking.Suggestible(f.field, f.conn)
}

func (s *server) canAsk(conns []local.Connection) bool {
	if s.cfg.ShowField == nil || s.cfg.NodeID != "" {
		return false
	}
	for _, c := range conns {
		if rule, _ := s.cfg.Masking.ClassRuleOn(masking.Organisational, c.ID); rule != masking.Standin {
			continue
		}
		for name := range s.cfg.Masking.Plain {
			if s.eligible(fieldRef{c.ID, name}) {
				return true
			}
		}
		if schemas := s.cfg.Masking.Schemas; schemas != nil {
			for name := range schemas.Classes(c.ID) {
				if s.eligible(fieldRef{c.ID, name}) {
					return true
				}
			}
		}
	}
	return false
}

func (s *server) askToSee(args map[string]any) (any, error) {
	c, err := s.find(args)
	if err != nil {
		return nil, err
	}
	name, _ := args["field"].(string)
	why, _ := args["why"].(string)
	f := fieldRef{c.ID, strings.ToLower(strings.TrimSpace(name))}
	if f.field == "" || strings.TrimSpace(why) == "" {
		return nil, invalid("give a field and why you need it")
	}
	if s.cfg.Masking.Rule(f.field, c.ID) == masking.Real {
		return textResult("You see this field already.", false), nil
	}
	if s.cfg.Masking.Class(f.field, c.ID).Class != masking.Organisational {
		return textResult("This may be about a person. Pass the placeholder on whole.", false), nil
	}
	if !s.eligible(f) {
		return textResult("The user keeps this field hidden.", false), nil
	}
	if !s.roomFor([]fieldRef{f}) {
		return textResult("You have asked for two fields already.", false), nil
	}
	return textResult(s.offer(*c, f.field, "asked", toolAsk, why), false), nil
}

func (s *server) roomFor(fields []fieldRef) bool {
	n := len(s.offered)
	for _, f := range fields {
		if !s.offered[f] {
			n++
		}
	}
	return n <= 2
}

// offer never uses a value or the caller's explanation in an answer.
func (s *server) offer(c local.Connection, field, moment, action, why string) string {
	f := fieldRef{c.ID, strings.ToLower(field)}
	if !s.eligible(f) || !s.roomFor([]fieldRef{f}) {
		return ""
	}
	if s.offered == nil {
		s.offered = map[fieldRef]bool{}
	}
	s.offered[f] = true
	// A result is of use without the note. A refusal and an answer to ask_to_see always say it.
	again := s.noted[f] && action != toolAsk && moment != "pick" && moment != "job"
	if s.noted == nil {
		s.noted = map[fieldRef]bool{}
	}
	s.noted[f] = true
	if s.cfg.Suggest != nil {
		e := suggest.Entry{Connection: c.ID, Field: f.field, Moment: moment, Action: action, Session: s.session}
		if !s.cfg.Locks.NoReveal {
			e.Details = suggest.Details{Examples: s.examples[f], Why: why}
		}
		s.cfg.Suggest(e)
	}
	if again {
		return ""
	}
	effect := map[string]string{
		"count":     ", so the groups use placeholders",
		"pick":      ", so you cannot pick by it",
		"job":       ", so only the user can start this job",
		"not_found": ". Do not guess its values",
	}[moment]
	where, how := s.cfg.ShowField(c.Name, f.field), "here"
	if strings.HasPrefix(where, "incentru ") {
		how = "with this command"
	}
	return fmt.Sprintf("`%s` is hidden from you on %s%s. The user can show it to you %s: %s. It counts from your next call.", f.field, c.Name, effect, how, where)
}

var comparison = regexp.MustCompile(`\b([a-zA-Z_][a-zA-Z_0-9.-]*)\s*=\s*([^)&|,]+)`)

// undocumented is input without the values its action's schema lists: the AI tool read those, it did
// not guess them.
func undocumented(input, schema map[string]any) map[string]any {
	props, _ := schema["properties"].(map[string]any)
	of, _ := props["input"].(map[string]any)
	fields, _ := of["properties"].(map[string]any)
	out := maps.Clone(input)
	maps.DeleteFunc(out, func(k string, v any) bool {
		field, _ := fields[k].(map[string]any)
		switch listed := field["enum"].(type) {
		case []any:
			return slices.ContainsFunc(listed, func(x any) bool { return fmt.Sprint(x) == fmt.Sprint(v) })
		case []string:
			return slices.Contains(listed, fmt.Sprint(v))
		}
		return false
	})
	return out
}

func (s *server) missed(res map[string]any, c *local.Connection, v view) {
	if s.cfg.ShowField == nil {
		return
	}
	seen := map[string]bool{}
	check := func(name string, x any) {
		name = strings.ToLower(name)
		if seen[name] || tasks.Empty(x) || len(masking.Tokens(compactJSON(x))) != 0 {
			return
		}
		seen[name] = true
		if note := s.offer(*c, name, "not_found", v.action, ""); note != "" {
			addNote(res, note)
		}
	}
	var walk func(string, any)
	walk = func(key string, value any) {
		switch x := value.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				walk(k, x[k])
			}
		case []any:
			for _, item := range x {
				walk(key, item)
			}
		case string:
			check(key, x)
			for _, m := range comparison.FindAllStringSubmatch(x, -1) {
				check(m[1], m[2])
			}
		default:
			check(key, x)
		}
	}
	walk("", v.input)
}

// sample keeps a few short examples for the person, including for a later job.
func (s *server) sample(conn string, read any) {
	if s.cfg.ShowField == nil || s.cfg.Locks.NoReveal {
		return
	}
	if rule, _ := s.cfg.Masking.ClassRuleOn(masking.Organisational, conn); rule != masking.Standin {
		return
	}
	if s.examples == nil {
		s.examples = map[fieldRef][]string{}
	}
	var walk func(string, any)
	walk = func(name string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				walk(k, item)
			}
			return
		case []any:
			for _, item := range x[:min(10, len(x))] {
				walk(name, item)
			}
			return
		case bool, nil:
			return
		}
		f := fieldRef{conn, strings.ToLower(name)}
		if len(s.examples) >= 128 || len(s.examples[f]) >= 3 || !s.eligible(f) {
			return
		}
		text := fmt.Sprint(v)
		if text != "" && len(text) <= 160 && !masking.SecretValue(text) && !slices.Contains(s.examples[f], text) {
			s.examples[f] = append(s.examples[f], text)
		}
	}
	walk("", read)
}

// fixes runs the same privacy checks with proposed exceptions. Only a set that
// removes the refusal is useful. The live server's settings never change here.
func (s *server) fixes(blocked func(*server) bool) []fieldRef {
	if s.cfg.ShowField == nil {
		return nil
	}
	probe := &server{cfg: Config{Masking: s.cfg.Masking}}
	probe.cfg.Masking.Exceptions = slices.Clone(s.cfg.Masking.Exceptions)
	var try func([]fieldRef) []fieldRef
	try = func(fields []fieldRef) []fieldRef {
		var hidden []fieldRef
		probe.checkedFields = &hidden
		if !blocked(probe) {
			return fields
		}
		if len(fields) == 2 {
			return nil
		}
		for _, f := range hidden {
			if !s.eligible(f) {
				continue
			}
			next := append(fields, f)
			if !s.roomFor(next) {
				continue
			}
			ex := probe.cfg.Masking.Exceptions
			probe.cfg.Masking.Exceptions = append(ex, masking.Exception{Conn: f.conn, Field: f.field, Rule: masking.Real})
			result := try(next)
			probe.cfg.Masking.Exceptions = ex
			if len(result) > 0 {
				return result
			}
		}
		return nil
	}
	return try(nil)
}

func (s *server) taskNotes(res map[string]any, d tasks.Def, only []string, given map[string]any, moment string) {
	if d.Written != nil && d.Written.OnlyUser {
		return
	}
	fields := s.fixes(func(p *server) bool {
		if d.Own != nil && p.picksHidden(d) {
			return true
		}
		if d.Version2() && p.tellsHidden(d, asksHidden(given)) {
			return true
		}
		for key := range p.hiddenFilters(d, only, d.HasPage()) {
			if !tasks.Empty(given[key]) {
				return true
			}
		}
		return false
	})
	if len(fields) == 0 {
		return
	}
	conns, err := s.usable()
	if err != nil {
		return
	}
	for _, f := range fields {
		for _, c := range conns {
			if c.ID == f.conn {
				if note := s.offer(c, f.field, moment, toolRunTask, ""); note != "" {
					addNote(res, note)
				}
			}
		}
	}
}

func (s *server) refresh() {
	if s.cfg.Refresh != nil {
		if ms, ok := s.cfg.Refresh(); ok {
			s.cfg.Masking, s.noted = ms, nil
		}
	}
	s.cfg.Masking = s.fields(s.cfg.Masking) // the rules may have changed, or a date in them passed
	s.lendFiles()
}

// hiddenNote says that a field the AI tool counted by, or asked for by name, is hidden. Of the fields
// asked for by name it takes one that an AI tool needs most, so that a session keeps its two
// suggestions for what matters.
func (s *server) hiddenNote(res map[string]any, c *local.Connection, v view, rep masking.Report) {
	// Booleans and nulls pass through masking unchanged and have no tally.
	if v.countBy != "" && rep.Fields[v.countBy] != nil {
		if note := s.offer(*c, v.countBy, "count", v.action, ""); note != "" {
			addNote(res, note)
		}
		return
	}
	if s.cfg.Needed == nil {
		return
	}
	hidden := slices.DeleteFunc(slices.Clone(v.fields), func(name string) bool {
		got := rep.Fields[name]
		return got == nil || got.Hidden == 0 || !s.eligible(fieldRef{c.ID, strings.ToLower(name)})
	})
	if len(hidden) == 0 {
		return
	}
	for _, name := range s.cfg.Needed(*c, hidden) {
		if note := s.offer(*c, name, "asked", v.action, ""); note != "" {
			addNote(res, note)
			return
		}
	}
}
