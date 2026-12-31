// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
	vals "github.com/InCentru/incentru/internal/values"
)

// A task of version 2 can work with values: put them in texts, work out formulas, judge
// conditions and work on lists. Over a value hidden from the AI tool, some of that would tell it
// about the value: whether a condition held, how long it is, where a list was cut. So what the AI
// tool may start is decided here, before anything is read, from the task, what was given for it
// and the privacy settings. A value is
//
//   - clear, when the AI tool gets all of it as it is: anything may be done with it;
//   - hidden: it may be passed on whole, alone or put together with others, and what comes out is
//     hidden too. That confirms a complete guess at most, which any call can already do;
//   - what isn't known counts as hidden.
//
// A task that does more than that with a hidden value is for the user alone, with one fixed answer.
// See docs/security-model.md.

// clear says the AI tool gets every value of the shape as it is.
func (s *server) clear(sh *tasks.Shape) bool {
	return sh != nil && sh.Clear(s.visible)
}

func (s *server) leafClear(x *tasks.Shape) bool { return x.LeafClear(s.visible) }

// hinted says the AI tool gets hints of what each value looks like, and nothing else of it.
func (s *server) hinted(x *tasks.Shape) bool {
	return x != nil && x.Conn.ID != "" && !s.never(x.Conn.ID, x.Path) && s.cfg.Masking.Rule(lastKey(x.Path), x.Conn.ID) == masking.Hints
}

// judges says a condition on a value of the shape tells the AI tool nothing it does not get.
func (s *server) judges(sh *tasks.Shape, is string) bool {
	switch is {
	case contract.WhereEmpty, contract.WhereNotEmpty:
		if sh != nil && sh.Whole() {
			return true // whether a list has anything in it, which its count says too
		}
	case contract.WhereLooks, contract.WhereMailDomain:
		if s.hinted(sh) {
			return true
		}
	}
	return s.clear(sh)
}

// asksHidden are the keys of the questions answered with a placeholder: their values are hidden
// for this call.
func asksHidden(given map[string]any) map[string]bool {
	out := map[string]bool{}
	for k, v := range given {
		if len(masking.Tokens(compactJSON(v))) > 0 {
			out[k] = true
		}
	}
	return out
}

// readClear says a value a text or a formula reads is clear. asked are the hidden answers.
func (s *server) readClear(st tasks.Stage, r vals.Named, asked map[string]bool) bool {
	switch r.Path[0] {
	case vals.NameToday:
		return true
	case vals.NameAsk:
		return !asked[r.Path[1]]
	}
	sh := st.Place(r.Path)
	return r.Size && sh != nil && sh.Whole() || s.clear(sh)
}

// tellsHidden says a step of a task of version 2 does more with a hidden value than pass it on
// whole. asked are the questions whose answers are hidden.
func (s *server) tellsHidden(d tasks.Def, asked map[string]bool) bool {
	return slices.ContainsFunc(d.AllStages(), func(st tasks.Stage) bool {
		for _, c := range st.If {
			if c.Ask != "" {
				if asked[c.Ask] {
					return true
				}
				continue
			}
			if !s.judges(st.Place(c.Source().Reads()[0].Path), c.Is) {
				return true
			}
		}
		if st.List != nil && s.listTells(st, asked) || st.Each != nil && s.whereTells(st.ListThing(st.Each.Step, st.Each.Table, st.Each.List), st.Each.Where) {
			return true
		}
		for _, in := range st.Def.Inputs {
			if v := st.Input[in.Key]; s.detailTells(st, v, st.QueryOf(in.Key), asked) {
				return true
			}
		}
		return false
	})
}

func (s *server) whereTells(thing *tasks.Shape, where []contract.OwnWhere) bool {
	return slices.ContainsFunc(where, func(w contract.OwnWhere) bool { return !s.judges(thing.At(w.Field), w.Is) })
}

// listTells says a list step sorts, picks or adds up by a hidden field, or finds the same value in
// two lists when the AI tool can read only one of them. Finding equal ones in one list is allowed: two
// hidden values that are equal have the same placeholder already, and the list step never takes a
// hidden value for the same as one the AI tool can read.
func (s *server) listTells(st tasks.Stage, asked map[string]bool) bool {
	l := st.List
	thing := st.ListThing(l.Step, l.Table, l.List)
	switch l.Do {
	case contract.ListFilter:
		return s.whereTells(thing, l.Where)
	case contract.ListSort:
		return !s.clear(thing.At(l.By))
	case contract.ListTotal:
		return slices.ContainsFunc(l.Add, func(f string) bool { return !s.clear(thing.At(f)) })
	case contract.ListLookup, contract.ListCompare:
		return s.compareTells(st, asked)
	}
	return false
}

// compareTells says a comparison or a lookup tells the AI tool something of a hidden value. Whether
// two hidden values are the same shows in their placeholders already. Beside a value it can read,
// the answer would say what the hidden one is.
func (s *server) compareTells(st tasks.Stage, asked map[string]bool) bool {
	l := st.List
	var hidden [2]bool
	var formulas [2]*vals.Formula
	var things [2]*tasks.Shape
	for i, x := range l.Lists() {
		things[i] = st.ListThing(x.Step, x.Table, x.List)
		by, formula := l.MatchOf(x)
		if formula == "" {
			hidden[i] = !s.clear(things[i].At(by))
			continue
		}
		f, err := vals.ParseFormula(formula)
		if err != nil {
			return true
		}
		for _, r := range f.Refs {
			if r.Path[0] != vals.NameItem {
				if !s.readClear(st, r, asked) {
					return true
				}
			} else if !s.clear(things[i].At(strings.Join(r.Path[1:], "."))) {
				hidden[i] = true
			}
		}
		formulas[i] = f
	}
	// A guess before one value and after the other would match only when it is right.
	return hidden[0] != hidden[1] || hidden[0] && !vals.SameMatch(formulas[0], formulas[1]) || slices.ContainsFunc(l.Fields, func(f contract.OwnField) bool {
		return s.clear(things[0].At(f.First)) != s.clear(things[1].At(f.Second))
	})
}

func (s *server) detailTells(st tasks.Stage, v contract.OwnValue, query string, asked map[string]bool) bool {
	hides := slices.ContainsFunc(v.Reads(), func(r vals.Named) bool { return !s.readClear(st, r, asked) })
	switch {
	case v.Formula != "":
		f, err := vals.ParseFormula(v.Formula)
		return err != nil || hides && !f.Whole
	case v.Worded != nil:
		// Which language a message is in would say what a hidden value is.
		by, err := vals.ParseText(v.Worded.Language)
		return err != nil || slices.ContainsFunc(vals.TextReads(by), func(r vals.Named) bool { return !s.readClear(st, r, asked) })
	case v.Text != "" && query == contract.QueryLDAP:
		parts, err := vals.ParseText(v.Text)
		return err != nil || (hides || len(masking.Tokens(v.Text)) > 0) && comparesPart(parts)
	}
	return false
}

// ldapPart matches what makes an LDAP filter more than "these values are equal": a part of a
// value, an order, a likeness, an either-or or a not. The values themselves are escaped.
var ldapPart = regexp.MustCompile(`[*|!<>~:]`)

// comparesPart says the fixed words of an LDAP filter make it find by more than whole values.
func comparesPart(parts []vals.TextPart) bool {
	return slices.ContainsFunc(parts, func(p vals.TextPart) bool { return p.Path == nil && ldapPart.MatchString(p.Words) })
}

// onlyUserModel is the answer for a task that asks a model: what it answers is the user's to look at.
func (s *server) onlyUserModel(d tasks.Def) map[string]any {
	where := " in the incentru app"
	if d.Written != nil {
		if link := s.taskLink(d.ID); link != "" {
			where = " here: " + link + s.place("task")
		}
	}
	return refuse(sessions.WhyInput, "Not run: this task goes by what a model answers, so only the user can run it. "+
		"Nothing was read or changed. They find it"+where)
}

// worksWithHidden is the answer for a task whose question was answered with a placeholder, when
// the task does more with the answer than pass it on, or nil.
func (s *server) worksWithHidden(d tasks.Def, given map[string]any) map[string]any {
	if !d.Version2() {
		return nil
	}
	if asked := asksHidden(given); len(asked) > 0 && s.tellsHidden(d, asked) {
		return s.onlyUser(d)
	}
	return nil
}

// mayUse2 is mayUse for a task of version 2: it checks every value a text, a formula or a detail
// names. With onlyFiles it checks those from a file.
func (s *server) mayUse2(d tasks.Def, data local.Data, onlyFiles bool) map[string]any {
	for _, st := range d.AllStages() {
		for _, in := range st.Def.Inputs {
			for _, r := range st.Input[in.Key].Reads() {
				sh := st.Place(r.Path)
				if sh == nil || r.Size && sh.Whole() {
					continue
				}
				for _, x := range sh.Leaves() {
					if x.Mine || x.Conn.ID == "" || onlyFiles && x.Column == "" {
						continue
					}
					if x.Path != "" && s.never(x.Conn.ID, x.Path) || x.Column != "" && s.cfg.Masking.Rule(x.Column, x.Conn.ID) == masking.Never {
						return refuse(sessions.WhyPlaceholder, "Not run: "+strings.Join(r.Path, ".")+", which the step \""+st.Key+
							"\" uses, is never given to an AI tool, so a job cannot use it. Nothing was changed.")
					}
					if s.leafClear(x) {
						continue
					}
					kind := s.kind(cmp.Or(x.Column, lastKey(x.Path)), x.Conn.ID)
					for _, p := range st.Def.Parts {
						if p.Conn.ID != x.Conn.ID && !data.FlowAllowed(x.Conn.ID, p.Conn.ID, kind) {
							return refused(data, p.Conn.Name, []masking.Stopped{{Token: strings.Join(r.Path, "."), Kind: kind, From: []string{x.Conn.ID}}})
						}
					}
				}
			}
		}
	}
	return nil
}

// worked hides a value a job worked out from hidden ones: from now on the AI tool gets a
// placeholder for it, which comes from every connection those do.
func (s *server) worked(seen []any, field string, real any) {
	if text, ok := real.(string); ok && strings.TrimSpace(text) == "" || real == nil {
		return
	}
	token := s.table.Token(real, field)
	var from []string
	for _, tok := range masking.Tokens(compactJSON(seen)) {
		for _, conn := range s.table.From(tok) {
			if !slices.Contains(from, conn) {
				from = append(from, conn)
			}
		}
	}
	s.table.AddOrigins(token, from)
}

// fillText fills in the placeholders in the fixed words of a text. A value that is put into a
// query is escaped, as those the text names are.
func fillText(text, query string, fill func(token string) (any, map[string]any, error)) (string, map[string]any, error) {
	parts, err := vals.ParseTextUpTo(text, contract.MaxMessageHTML)
	if err != nil {
		return "", nil, invalid("the job: %s", err)
	}
	for i, p := range parts {
		if p.Path != nil {
			continue
		}
		for _, tok := range masking.Tokens(p.Words) {
			v, refusal, err := fill(tok)
			if err != nil || refusal != nil {
				return "", refusal, err
			}
			word, ok := vals.PlainWord(v)
			if !ok {
				return "", nil, invalid("the job: a value behind a placeholder cannot be used where it stands")
			}
			if word != tok {
				p.Words = strings.ReplaceAll(p.Words, tok, tasks.Escaped(query, word))
			}
		}
		parts[i] = p
	}
	return vals.JoinText(parts), nil, nil
}

// maxListRows is the most things of a list a job worked out that one answer gives.
const maxListRows = 200

// listResult is what a list or watch step gave as the AI tool sees it, with only the fields it asked for.
func (s *server) listResult(sys *tasks.System, p *tasks.Plan, fields []string) any {
	seen, ok := p.SeenList(sys)
	if !ok {
		return nil
	}
	out, isMap := seen.(map[string]any)
	if isMap && sys.List != nil && sys.List.Do == contract.ListCompare {
		return s.compareResult(out, fields)
	}
	list, _ := out["items"].([]any)
	if !isMap || list == nil {
		return seen
	}
	most := maxListRows
	if s.cfg.Rows > 0 {
		most = min(most, s.cfg.Rows)
	}
	answer := map[string]any{"count": out["count"]}
	if len(list) > most {
		answer["not_shown"] = len(list) - most
		list = list[:most]
	}
	answer["items"] = rowsWith(list, "items.", fields)
	return json.RawMessage(compactJSON(answer))
}

// compareResult is what a comparison gave: its numbers, and each list with how many of it are not
// shown. fields name a list, as "only_second", or a field of one, as "only_second.uid". All lists
// together have as many rows as one list of another step.
func (s *server) compareResult(out map[string]any, fields []string) any {
	left := maxListRows
	if s.cfg.Rows > 0 {
		left = min(left, s.cfg.Rows)
	}
	counts, _ := out[contract.ListCounts].(map[string]any)
	answer := map[string]any{contract.ListCounts: counts}
	for _, name := range []string{contract.ListOnlyFirst, contract.ListOnlySecond, contract.ListDifferent, contract.ListApart, contract.ListSame} {
		var some []string
		whole := len(fields) == 0
		for _, f := range fields {
			if f == name {
				whole = true
			} else if strings.HasPrefix(f, name+".") {
				some = append(some, f)
			}
		}
		list, _ := out[name].([]any)
		if !whole && some == nil || len(list) == 0 {
			continue
		}
		if whole {
			some = nil
		}
		list = list[:min(len(list), left)]
		left -= len(list)
		m := map[string]any{"rows": rowsWith(list, name+".", some)}
		if n, ok := counts[name].(float64); ok && int(n) > len(list) {
			m["not_shown"] = int(n) - len(list)
		}
		answer[name] = m
	}
	return json.RawMessage(compactJSON(answer))
}

// rowsWith are the rows with only the fields, or whole without any. prefix may come before the
// name of a field.
func rowsWith(list []any, prefix string, fields []string) []any {
	rows := make([]any, len(list))
	for i, x := range list {
		rows[i] = x
		if m, ok := x.(map[string]any); ok && len(fields) > 0 {
			row := map[string]any{}
			for _, f := range fields {
				f = strings.TrimPrefix(f, prefix)
				if v, ok := m[f]; ok {
					row[f] = v
				} else if v := deep(m, strings.Split(f, ".")); v != nil {
					row[f] = v
				}
			}
			rows[i] = row
		}
	}
	return rows
}

func deep(v any, path []string) any {
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}
