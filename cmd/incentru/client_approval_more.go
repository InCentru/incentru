// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/tasks"
)

// simple reports whether a change's first row and its summary say everything it does, so that it
// can be decided on from the list.
func simple(c approval.Change) bool {
	p := c.Preview
	return p != nil && c.Task == "" && c.Stopped == nil && len(c.Steps) == 0 && c.Things == nil && len(c.Read) == 0 &&
		len(p.Rows) <= 1 && p.Undo != "no" && !p.ReadFailed
}

// kindOf is the same for changes that ask for the same thing for the same asker.
func kindOf(c approval.Change) string {
	if c.Stopped != nil {
		return ""
	}
	what := c.Action
	if c.Task != "" {
		what = c.Task
	}
	return strings.Join([]string{c.Asker, c.Routine, c.AITool, c.Connection, c.Tool, what}, "\n")
}

// whoseOK fills in what the rules about who may do what say of change c: whose it is, who gave an
// OK and whose is missing, and whether the person in ctx can decide.
func (o *nodeOps) whoseOK(ctx context.Context, c approval.Change, s *client.ApprovalSummary) {
	set := o.rulesInForce()
	if set == nil {
		return
	}
	name := func(id string) string { return set.Name(contract.RuleWho{Person: id}) }
	s.For = name(c.Asker)
	for _, id := range c.OKs() {
		if n := name(id); n != "" {
			s.OKBy = append(s.OKBy, n)
		}
	}
	if c.State != approval.Pending {
		return
	}
	who := rules.From(ctx).Person
	s.NotYours = !c.MayApprove(set, who)
	s.MayRefuse = s.NotYours && c.MayDecide(set, who)
	for _, n := range c.Needs {
		if n.OK != "" {
			continue
		}
		var by []string
		if n.Self {
			by = append(by, s.For)
		}
		for _, w := range n.By {
			by = append(by, set.Name(w))
		}
		for _, one := range by {
			if one != "" && !slices.Contains(s.NeedsOK, one) {
				s.NeedsOK = append(s.NeedsOK, one)
			}
		}
	}
}

// seenByAI fills in what the AI tool knows of change c, next to what d shows the person. A
// preview is made on this machine, with values it read for the person that the AI tool never got.
// So a cell is shown only when it is certain that the AI tool knows it: it holds nothing but
// placeholders, it is what the AI tool sent, or it is a sentence of incentru without a value. A value
// from before the change was never sent, also when the AI tool sent the same text for something else.
func seenByAI(c approval.Change, d *client.ApprovalDetail) {
	sent := sentTexts(c.Input)
	if c.Preview != nil && d.Preview != nil {
		s := seenPreview(c.Preview, d.Preview, sent)
		d.PreviewAI = &s
	}
	stopped, n := stoppedStep(c), 0
	for i := range c.Steps {
		if i == stopped || n >= len(d.Steps) {
			continue
		}
		d.StepsAI = append(d.StepsAI, seenPreview(&c.Steps[i], &d.Steps[n], sent))
		n++
	}
}

// knownText is s as the AI tool knows it, or true when it doesn't know it. filled is s with the
// values in it: a value the AI tool met before is a placeholder in s, also inside a text that it
// wrote itself.
func knownText(s, filled string, sent func(string) (string, bool)) (string, bool) {
	if onlyPlaceholders(s) {
		return masking.ShowInvisible(s), false
	}
	for _, one := range []string{s, filled} {
		if t, ok := sent(one); ok {
			return masking.ShowInvisible(t), false
		}
	}
	return "", true
}

func seenPreview(p, shown *approval.Preview, sent func(string) (string, bool)) client.ApprovalSeen {
	var v client.ApprovalSeen
	text := func(s, filled string) (string, bool) { return knownText(s, filled, sent) }
	if p.Target != "" {
		v.Target, v.TargetHidden = text(p.Target, "")
	}
	words := func(s string, m *i18n.Msg) bool {
		return s != "" && (s == tasks.MadeMarker || m != nil && onlyWords(*m))
	}
	for i, r := range p.Rows {
		var row client.ApprovalSeenRow
		if r.HasBefore {
			switch {
			case words(r.Before, r.BeforeMsg):
				row.Before = shown.Rows[i].Before
			case onlyPlaceholders(r.Before):
				row.Before = masking.ShowInvisible(r.Before)
			default:
				row.BeforeHidden = true
			}
		}
		if r.After != "" {
			if words(r.After, r.AfterMsg) {
				row.After = shown.Rows[i].After
			} else {
				row.After, row.AfterHidden = text(r.After, shown.Rows[i].After)
			}
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

// inParts cuts the sentences of d into words and values, each value next to what the AI tool knows
// of it: what the change does, what each step does, why the AI tool asked, and the names. Without
// real values to show there is nothing to put next to each other.
func inParts(c approval.Change, d *client.ApprovalDetail, lang string, module func(connection string) func(string) string) {
	if !d.ValuesKept {
		return
	}
	cut := cutter{values: shortNames(c.Values), sent: sentTexts(c.Input)}
	if p := c.Preview; p != nil {
		d.SummaryParts = cut.sentence(p.SummaryMsg, p.Summary, p.Target, c.Connection, lang, module(c.Connection))
	}
	stopped := stoppedStep(c)
	for i, p := range c.Steps {
		if i == stopped {
			continue
		}
		system := stepSystem(c, p)
		m, text := p.DoesMsg, p.Does
		if text == "" { // the system stands next to the step, not in its sentence
			m, text = p.SummaryMsg, p.Summary
			if m != nil && m.Key == "%s (%s)" && !m.Module && len(m.Args) == 2 && m.Args[1].Value == p.System {
				m = &m.Args[0]
			}
			if p.System != "" {
				text = strings.TrimSuffix(text, " ("+p.System+")")
			}
		}
		parts := cut.sentence(m, text, p.Target, system, lang, module(system), given(p, text)...)
		if parts == nil {
			parts = []client.ApprovalPart{{Text: masking.ShowInvisible(text)}}
		}
		d.StepParts = append(d.StepParts, parts)
	}
	d.WhyParts = cut.sentence(nil, c.Why, "", "", lang, nil)
	for _, name := range d.Names {
		part := client.ApprovalPart{Text: name, Hidden: true}
		for _, tok := range masking.Tokens(c.Input + "\n" + stepTexts(c)) {
			if v, ok := cut.values[tok]; ok && fmt.Sprint(v) == name {
				part.Seen, part.Hidden = tok, false
				break
			}
		}
		if t, ok := cut.sent(name); ok && part.Hidden {
			part.Seen, part.Hidden = t, false
		}
		d.NameParts = append(d.NameParts, part)
	}
}

// given are the values p sends that text, what p does, also says, as whole words. Shorter ones, such
// as yes and no, may be words of the sentence itself.
func given(p approval.Preview, text string) []string {
	const shortest = 4
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	var out []string
	for _, r := range p.Rows {
		before, after, ok := strings.Cut(text, r.After)
		if r.HasBefore || !ok || utf8.RuneCountInString(r.After) < shortest {
			continue
		}
		last, _ := utf8.DecodeLastRuneInString(before)
		if next, _ := utf8.DecodeRuneInString(after); !word(last) && !word(next) {
			out = append(out, r.After)
		}
	}
	return out
}

// stepSystem is the connection step p of change c works in.
func stepSystem(c approval.Change, p approval.Preview) string {
	if p.System != "" {
		return p.System
	}
	return c.Connection
}

// stepTexts are the sentences and targets of c's steps, a line for each.
func stepTexts(c approval.Change) string {
	var b strings.Builder
	for _, p := range c.Steps {
		b.WriteString(p.Summary + "\n" + p.Target + "\n")
	}
	return b.String()
}

// cutter cuts sentences that hold placeholders. values are the real values of the placeholders,
// and sent finds a text among those the AI tool sent.
type cutter struct {
	values map[string]any
	sent   func(string) (string, bool)
}

// mark stands on both sides of a value's number while a sentence is put together. No text that is
// shown holds it.
const mark = "\x00"

// sentence is text in parts, or nil when it holds no value. m, its other form, tells its values from
// its words, which can hold placeholders of their own; without one the values are its placeholders, target, who or what it is about, and more.
// system is a name the AI tool knows.
func (k cutter) sentence(m *i18n.Msg, text, target, system, lang string, module func(string) string, more ...string) []client.ApprovalPart {
	var values []string
	keep := func(s string) string {
		s = strings.ReplaceAll(s, mark, "\uFFFD")
		if strings.TrimSpace(s) == "" || s == system {
			return s
		}
		values = append(values, s)
		return mark + strconv.Itoa(len(values)-1) + mark
	}
	var others []string
	if m != nil {
		// The words of a person's own task can hold placeholders too.
		text = markValues(*m, keep).In(lang, module)
		others = masking.Tokens(text)
	} else {
		text = strings.ReplaceAll(text, mark, "\uFFFD")
		others = slices.Concat([]string{target}, more, masking.Tokens(text))
	}
	var pairs []string
	for _, one := range others {
		if one != "" && strings.Contains(text, one) {
			pairs = append(pairs, one, keep(one))
		}
	}
	text = strings.NewReplacer(pairs...).Replace(text)
	if len(values) == 0 {
		return nil
	}
	var out []client.ApprovalPart
	for i, piece := range strings.Split(text, mark) {
		if piece == "" {
			continue
		}
		if i%2 == 0 {
			out = append(out, client.ApprovalPart{Text: masking.ShowInvisible(piece)})
			continue
		}
		n, err := strconv.Atoi(piece)
		if err != nil || n >= len(values) {
			return nil
		}
		filled, _, _ := reveal.Fill(values[n], k.values)
		part := client.ApprovalPart{Text: masking.ShowInvisible(filled)}
		part.Seen, part.Hidden = knownText(values[n], filled, k.sent)
		if part.Seen == part.Text {
			part.Seen = ""
		}
		out = append(out, part)
	}
	return out
}

// markValues is m with f applied to the values in it, and not to the words around them.
func markValues(m i18n.Msg, f func(string) string) i18n.Msg {
	switch {
	case m.Plain():
		return i18n.V(f(m.Value))
	case m.Module && len(m.Holes) == 0:
		return m
	case m.Module:
		return m.Map(f)
	}
	args := make([]i18n.Msg, len(m.Args))
	for i, a := range m.Args {
		args[i] = markValues(a, f)
	}
	m.Args = args
	return m
}

// onlyWords reports whether m is made of incentru's own words alone. A module's text may be a
// value it read.
func onlyWords(m i18n.Msg) bool {
	return !m.Plain() && !m.Module && len(m.Holes) == 0 && !slices.ContainsFunc(m.Args, func(a i18n.Msg) bool { return !onlyWords(a) })
}

// onlyPlaceholders reports whether s is one or more placeholders and nothing else.
func onlyPlaceholders(s string) bool {
	tokens := masking.Tokens(s)
	for _, t := range tokens {
		s = strings.ReplaceAll(s, t, "")
	}
	return len(tokens) > 0 && strings.Trim(s, ", \n") == ""
}

// minCut is the shortest text cut with "…" that is taken for the start of one the AI tool sent.
const minCut = 20

// sentTexts finds a text among the values of the call's input and the lists of them, whatever its
// case, and gives it as it was sent.
func sentTexts(input string) func(string) (string, bool) {
	texts := map[string]string{}
	var walk func(v any) string
	walk = func(v any) string {
		s := ""
		switch x := v.(type) {
		case nil:
			return ""
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
			return ""
		case []any:
			parts := make([]string, 0, len(x))
			for _, e := range x {
				parts = append(parts, walk(e))
			}
			s = strings.Join(parts, ", ")
		default:
			s = fmt.Sprint(x)
		}
		if s != "" {
			texts[strings.ToLower(s)] = s
		}
		return s
	}
	var in any
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if dec.Decode(&in) == nil {
		walk(in)
	}
	return func(s string) (string, bool) {
		if t, ok := texts[strings.ToLower(s)]; ok {
			return t, true
		}
		start, cut := strings.CutSuffix(s, "…")
		if !cut || len(start) < minCut {
			return "", false
		}
		for _, t := range texts {
			if strings.HasPrefix(t, start) {
				return s, true
			}
		}
		return "", false
	}
}

// maxStory is how many steps of an AI session ApprovalStory shows.
const maxStory = 6

// approvalStory is what session s did before its line at, which asked for a change. It holds no
// value: titles, names of connections and counts.
func (o *nodeOps) approvalStory(ctx context.Context, s *reveal.Session, at int) *client.ApprovalStory {
	v := &client.ApprovalStory{Started: s.Started, Steps: []client.ApprovalStoryStep{}}
	title := o.actionTitles(ctx)
	var last string
	for _, l := range s.Lines[:at] {
		if l.Kind != reveal.KindCall {
			continue
		}
		step := client.ApprovalStoryStep{At: l.Time, Kind: "read", Title: title(l), Connection: l.Connection, Times: 1}
		switch {
		case l.Refused:
			step.Kind = "refused"
		case l.Approval == "requested":
			step.Kind = "asked"
		case !l.OK:
			step.Kind = "failed"
		case l.Change && !l.DryRun:
			step.Kind = "change"
			v.Changes++
		default:
			v.Reads++
			step.Found = foundIn(l.Output)
		}
		same := strings.Join([]string{step.Kind, l.Connection, l.Tool, l.Action}, "\n")
		if n := len(v.Steps); n > 0 && same == last {
			v.Steps[n-1].Times++
			v.Steps[n-1].Found += step.Found
			continue
		}
		last = same
		v.Steps = append(v.Steps, step)
	}
	if n := len(v.Steps) - maxStory; n > 0 {
		v.Earlier, v.Steps = n, v.Steps[n:]
	}
	return v
}

// foundIn counts the records in an answer that is a list, and is 0 for any other answer.
func foundIn(output string) int {
	var out struct {
		Rows    []json.RawMessage `json:"rows"`
		Entries []json.RawMessage `json:"entries"`
	}
	if json.Unmarshal([]byte(output), &out) != nil {
		return 0
	}
	return max(len(out.Rows), len(out.Entries))
}

// actionTitles says what the call of a kept line does, in the request's language.
func (o *nodeOps) actionTitles(ctx context.Context) func(reveal.Line) string {
	lang := i18n.From(ctx)
	connectors := map[string]string{}
	var registry *connector.Registry
	if _, data, err := o.open(); err == nil {
		for _, c := range data.Connections {
			connectors[c.Name] = c.Connector
		}
		_, registry, _ = nodeLocks(o.directory, o.locksFile, o.getenv)
	}
	return func(l reveal.Line) string {
		if registry != nil && connectors[l.Connection] != "" {
			if m := registry.Module(connectors[l.Connection]); m != nil {
				if a := m.Actions[l.Action]; a != nil && a.Title != "" {
					return m.T(lang, a.Title)
				}
			}
		}
		what := l.Action
		if what == "" {
			what = l.Tool
		}
		return i18n.T(lang, preview.Humanize(what))
	}
}

// approvedCall says how the call that ran under approval id went, or nil when s has none.
func approvedCall(s *reveal.Session, id string) *bool {
	for _, l := range s.Lines {
		if l.ApprovalID == id && l.Approval == approval.Approved {
			return &l.OK
		}
	}
	return nil
}

// approvalResult is what came of change c, or nil when nothing ran under it.
func (o *nodeOps) approvalResult(ctx context.Context, c approval.Change) *client.ApprovalResult {
	if c.State != approval.Used && (c.State != approval.Approved || c.Run == "") {
		return nil
	}
	v := &client.ApprovalResult{}
	if c.Task == "" {
		return v
	}
	e, err := o.taskEngine()
	if err != nil {
		return v
	}
	runs, err := e.Runs()
	if err != nil {
		return v
	}
	for _, r := range runs {
		if r.ID != c.Run && r.By.Approval != c.ID || !o.sharesRun(ctx, r) {
			continue
		}
		v.Run = r.ID
		if r.Over() {
			ok := !r.Failed()
			v.OK = &ok
			if !r.Finished.IsZero() && o.runView(ctx, r).CanUndo {
				if until := r.Finished.Add(tasks.UndoFor); time.Now().Before(until) {
					v.UndoUntil = until
				}
			}
		}
		break
	}
	return v
}

// approvalField is the hidden field that the AI session which asked for c needed most lately on the
// same connection. Only who manages this machine can answer it.
func (o *nodeOps) approvalField(ctx context.Context, c approval.Change) *suggest.Entry {
	if c.Session == "" || c.Connection == "" || !o.manages(ctx) {
		return nil
	}
	entries, err := o.Suggestions(ctx, c.Connection)
	if err != nil {
		o.log.Warn("the suggestions about hidden fields cannot be read", "error", err)
		return nil
	}
	var last *suggest.Entry
	for i := range entries {
		if e := &entries[i]; e.Session == c.Session && (last == nil || e.Last.After(last.Last)) {
			last = e
		}
	}
	return last
}
