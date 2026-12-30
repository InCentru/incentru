// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// besideExamples is how many differences of a group an AI tool gets.
const besideExamples = 3

// besideScript is the saved task that replaces a script, and how it compared with the script the
// last time. It returns nil when there is no such task. An AI tool can only read a comparison.
func (s *server) besideScript(ctx context.Context, script string) map[string]any {
	own := s.cfg.Tasks.Own()
	if own == nil {
		return nil
	}
	hide := s.ownWords()
	var file *tasks.OwnFile
	var last *tasks.Beside
	var list *tasks.BesideList
	var at time.Time
	for _, f := range own.List() {
		if f.Problem != "" || f.Task.Script == nil || f.Task.Script.ID != script {
			continue
		}
		var b *tasks.Beside
		var when time.Time
		l, err := s.cfg.Tasks.Besides(ctx, tasks.PrefixOwn+f.Task.ID)
		if err == nil {
			for _, k := range l.Kept {
				if k.State == tasks.BesideDone && k.Finished.After(when) {
					b, when = k, k.Finished
				}
			}
		}
		if file == nil || when.After(at) {
			file, last, list, at = &f, b, l, when
		}
	}
	if file == nil {
		return nil
	}
	out := map[string]any{"task": tasks.PrefixOwn + file.Task.ID}
	switch job, lacks := s.savedJob(ctx, file.Task, hide); {
	case job != nil:
		out["job"] = job
		if lacks != "" {
			out["job_lacks"] = lacks
		}
	default:
		out["job_hidden"] = lacks
	}
	if last != nil {
		out["beside"] = s.besideOf(last, list, hide)
	}
	return out
}

// besideOf is a comparison as an AI tool gets it: the counts, the guesses, and a few examples with a
// placeholder for every value, whatever the field. Which field of a system a value stands in isn't
// always known here, and nothing says what a column of the script's file holds.
func (s *server) besideOf(b *tasks.Beside, l *tasks.BesideList, hide func(string) string) map[string]any {
	compared := "the file the script wrote with the task's table"
	if b.Kind == tasks.BesideChange {
		compared = "what the script changed with what the task would have changed"
	}
	out := map[string]any{"compared": compared, "result": b.Verdict, "counts": b.BesideCounts, "same_in_a_row": l.InARow}
	if !b.Current {
		out["notice"] = "The task was changed after this comparison."
	}
	if len(b.Why) > 0 {
		out["not_sure"] = "Something got in the way of this comparison. The person sees what in the incentru app."
	}
	var groups []any
	for _, g := range b.Groups {
		x := map[string]any{"count": g.Count, "result": g.State}
		if name := hide(strings.TrimSpace(g.Field)); name != "" {
			x["field"] = name
		} else if g.What != "" {
			x["what"] = hide(g.What)
		}
		if g.Say != nil {
			x["guess"] = hide(g.Say.English())
		}
		switch g.Choice {
		case tasks.BesideFine:
			x["person_says"] = "this is fine as it is"
		case tasks.BesideFix:
			x["person_says"] = "the task should do as the script does"
		}
		if !s.cfg.Locks.NoReveal && g.State != tasks.BesideUnseen {
			var examples []any
			for _, r := range g.First[:min(len(g.First), besideExamples)] {
				e := map[string]any{"row": s.besideValue(r.Key, l.By), "script": s.besideValue(r.Script, r.Field)}
				if b.Kind == tasks.BesideChange {
					e["before"] = s.besideValue(r.Start, r.Field)
				}
				if g.State != tasks.BesideOnlyScript {
					e["task"] = s.besideValue(r.Task, r.Field)
				}
				examples = append(examples, e)
			}
			if len(examples) > 0 {
				x["examples"] = examples
			}
		}
		groups = append(groups, x)
	}
	if len(groups) > 0 {
		out["groups"] = groups
	}
	return out
}

func (s *server) besideValue(v, field string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return s.table.Token(v, field)
}

// jobMask puts placeholders in the values of a saved task.
type jobMask struct {
	s       *server
	hide    func(string) string
	systems map[string][]string // the connections each system of the task can be
	all     []string
	never   bool // a value can't be given, not even as a placeholder
	lacks   bool // a default was left out
}

const jobHidden = "The task holds values that are hidden from you, in places where a placeholder can't stand. Write the job " +
	"again from the script and the differences."

// savedJob is a saved task as a job that the AI tool can correct and send back. Without one it says
// why, and with one it says what is missing from it.
func (s *server) savedJob(ctx context.Context, t contract.OwnTask, hide func(string) string) (map[string]any, string) {
	if s.cfg.Locks.NoReveal {
		return nil, "This computer does not keep placeholders, so the task stays hidden. Write the job again from the script and the differences."
	}
	conns, err := s.cfg.Tasks.Conns(ctx)
	if err != nil {
		return nil, jobHidden
	}
	m := &jobMask{s: s, hide: hide, systems: map[string][]string{}}
	for k, sys := range t.Systems {
		for _, c := range conns {
			if c.Connector == sys.Integration && (sys.ID == "" || sys.ID == c.ID) && (sys.Name == "" || sys.ID != "" || sys.Name == c.Name) {
				m.systems[k] = append(m.systems[k], c.ID)
				m.all = append(m.all, c.ID)
			}
		}
	}
	t.Script = &contract.OwnScript{ID: t.Script.ID, Name: hide(t.Script.Name)}
	raw, err := json.Marshal(t)
	if err != nil {
		return nil, jobHidden
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var job map[string]any
	if dec.Decode(&job) != nil {
		return nil, jobHidden
	}
	m.walk(job, "", m.all)
	if m.never {
		return nil, jobHidden
	}
	if m.lacks {
		return job, "What a question has filled in beforehand is left out. Tell the person to check it."
	}
	return job, ""
}

// walk masks everything below v in place. field is the detail it stands in, which goes to conns.
func (m *jobMask) walk(v any, field string, conns []string) {
	switch x := v.(type) {
	case []any:
		for i, e := range x {
			if text, ok := e.(string); ok {
				x[i] = m.word(text)
				continue
			}
			m.walk(e, field, conns)
		}
	case map[string]any:
		if sys, ok := x["system"].(string); ok && len(m.systems[sys]) > 0 {
			conns = m.systems[sys]
		} else if x["action"] != nil || x["task"] != nil || x["recipe"] != nil {
			conns = m.all
		}
		_, condition := x["is"].(string)
		for _, k := range slices.Sorted(maps.Keys(x)) {
			e := x[k]
			switch text, isText := e.(string); {
			case k == "default":
				if _, yesNo := e.(bool); !yesNo {
					delete(x, k)
					m.lacks = true
				}
			case k == "always":
				x[k] = m.literal(e, field, conns)
			case k == "value" && condition:
				x[k] = m.compared(x, e)
			case k == "text" && isText:
				x[k] = m.text(text, field, conns)
			case k == "formula" && isText:
				x[k] = m.formula(text, field, conns)
			case k == "input":
				if in, ok := e.(map[string]any); ok {
					for name, from := range in {
						m.walk(from, name, conns)
					}
				}
			case isText:
				x[k] = m.word(text)
			default:
				m.walk(e, field, conns)
			}
		}
	}
}

// word is a name, a key or a label. One that names something hidden with no placeholder can't be
// sent back, so the job isn't given.
func (m *jobMask) word(text string) string {
	out := m.hide(text)
	if strings.Contains(out, "[hidden]") {
		m.never = true
	}
	return out
}

func (m *jobMask) visible(field string, conns []string, number bool) bool {
	return len(conns) > 0 && !slices.ContainsFunc(conns, func(c string) bool { return !m.s.visible(c, field, number) })
}

func (m *jobMask) token(v any, field string, conns []string) any {
	if slices.ContainsFunc(conns, func(c string) bool { return m.s.never(c, field) }) {
		m.never = true
		return nil
	}
	tok := m.s.table.Token(v, field)
	m.s.table.AddOrigins(tok, conns)
	return tok
}

// literal is a value the task holds itself.
func (m *jobMask) literal(v any, field string, conns []string) any {
	switch x := v.(type) {
	case nil, bool:
		return v
	case string:
		if strings.TrimSpace(x) == "" {
			return x
		}
		if m.visible(field, conns, false) && m.hide(x) == x {
			return x
		}
		return m.token(x, field, conns)
	case json.Number:
		if m.visible(field, conns, true) {
			return x
		}
		n := any(x.String())
		if f, err := x.Float64(); err == nil {
			n = f
		}
		return m.token(n, field, conns)
	case []any:
		for i, e := range x {
			x[i] = m.literal(e, field, conns)
		}
	case map[string]any:
		for k, e := range x {
			if m.hide(k) != k {
				m.never = true
			}
			x[k] = m.literal(e, k, conns)
		}
	}
	return v
}

// compared is the value of a condition.
func (m *jobMask) compared(c map[string]any, v any) any {
	switch c["is"] {
	case contract.WhereLooks, contract.WhereMailDomain, contract.WhereNewer, contract.WhereOlder:
		return v
	}
	field, _ := c["field"].(string)
	for _, k := range []string{"item", "ask"} {
		if text, ok := c[k].(string); ok {
			field = text
		}
	}
	if from, ok := c["from"].(map[string]any); ok {
		field, _ = from["value"].(string)
	}
	return m.literal(v, lastKey(field), m.all)
}

var (
	// inBraces is a value in a text.
	inBraces = regexp.MustCompile(`\{[^{}]*\}`)
	// quotedText is a value written in a formula.
	quotedText = regexp.MustCompile(`'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`)
	// telling are words that are more than words: addresses, paths, domains and long numbers.
	telling = regexp.MustCompile(`[^\s{}'"]*(?:[\pL\d][@\\/.:][\pL\d]|@[\pL\d]|\\\\|\d{3})[^\s{}'"]*`)
)

// text keeps the plain words of a text and hides what tells more, unless the field is visible.
func (m *jobMask) text(text, field string, conns []string) string {
	text = m.word(text)
	if m.visible(field, conns, false) {
		return text
	}
	var out strings.Builder
	plain := func(part string) {
		out.WriteString(telling.ReplaceAllStringFunc(part, func(w string) string {
			if len(masking.Tokens(w)) > 0 {
				return w
			}
			tok, _ := m.token(w, field, conns).(string)
			return tok
		}))
	}
	at := 0
	for _, x := range inBraces.FindAllStringIndex(text, -1) {
		plain(text[at:x[0]])
		out.WriteString(text[x[0]:x[1]])
		at = x[1]
	}
	plain(text[at:])
	return out.String()
}

// formula is as text, but a formula can't hold a placeholder: one that would need it isn't given.
func (m *jobMask) formula(text, field string, conns []string) string {
	if m.hide(text) != text {
		m.never = true
	}
	if !m.visible(field, conns, false) {
		for _, q := range quotedText.FindAllString(text, -1) {
			if telling.MatchString(q) {
				m.never = true
			}
		}
	}
	return text
}
