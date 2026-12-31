// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/mcp"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// approvals opens the changes kept for approval, after deleting (and logging) the ones that
// expired. With no local key no change was ever kept, and the store is nil.
func (o *nodeOps) approvals() (*approval.Store, locks.Locks, error) {
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return nil, inForce, err
	}
	store, _, err := o.open()
	if err != nil {
		return nil, inForce, err
	}
	if !store.HasKey() {
		return nil, inForce, nil
	}
	env, err := store.Key()
	if err != nil {
		return nil, inForce, err
	}
	st, err := approval.New(o.directory, env, o.now)
	if err != nil {
		return nil, inForce, err
	}
	files.New(o.directory, env).Sweep()
	gone, err := st.Sweep()
	if err != nil {
		o.log.Warn("expired approvals could not be cleared", "error", err)
	}
	for _, c := range gone {
		o.recordActivity(mcp.ExpiredEntry(c))
	}
	return st, inForce, nil
}

func (o *nodeOps) recordActivity(e activity.Entry) {
	if err := (&activity.Recorder{Dir: o.directory}).Record(e); err != nil {
		o.log.Warn("the activity log cannot be written", "error", err)
	}
}

// approvalSummary is c for the list of changes. Its preview is in language lang already (see
// previewIn).
func approvalSummary(c approval.Change, lang string) client.ApprovalSummary {
	s := client.ApprovalSummary{ID: c.ID, AITool: c.AITool, Tool: c.Tool, Connection: c.Connection,
		Action: c.Action, Title: c.Title, Requested: c.Requested, Expires: c.Expires, Decided: c.Decided, State: c.State, DecidedBy: c.DecidedBy,
		AIToolName: aitools.DisplayName(c.AITool), Routine: c.Routine, Why: c.Why, Tell: c.Tell, Simple: simple(c), Kind: kindOf(c),
		Own: c.Own || c.Preview != nil && c.Preview.Own}
	if p := c.Preview; p != nil {
		s.Summary, s.Undo = p.Summary, p.Undo
		if len(p.Rows) > 0 {
			s.First = firstRow(p.Rows[0], lang)
		}
	}
	if c.Stopped != nil {
		s.Stopped = c.Stopped.In(lang, nil)
	}
	return s
}

// firstRow is a preview row on one line, in language lang: "Account: locked → unlocked".
func firstRow(r approval.PreviewRow, lang string) string {
	orNothing := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return i18n.T(lang, "nothing")
		}
		return s
	}
	if r.HasBefore {
		return r.Field + ": " + orNothing(r.Before) + " → " + orNothing(r.After)
	}
	return r.Field + ": " + orNothing(r.After)
}

// filledPreview is p with values filled in: rows in full, and the summary and target with a
// directory name (uid=ada,ou=people,…) shortened to its first value. It returns how many
// placeholders it filled.
func filledPreview(p *approval.Preview, values map[string]any) (*approval.Preview, int) {
	if p == nil {
		return nil, 0
	}
	short := shortNames(values)
	out := *p
	total := 0
	fill := func(s string, vals map[string]any) string {
		if len(masking.Tokens(s)) == 0 {
			return masking.ShowInvisible(s)
		}
		f, n, _ := reveal.Fill(s, vals)
		total += n
		return masking.ShowInvisible(f)
	}
	out.Summary, out.Target = fill(p.Summary, short), fill(p.Target, short)
	filled := total
	out.Does, out.UndoHow = fill(p.Does, short), fill(p.UndoHow, short)
	total = filled // Does repeats what the summary says
	out.Rows = make([]approval.PreviewRow, len(p.Rows))
	for i, r := range p.Rows {
		r.Before, r.After = fill(r.Before, values), fill(r.After, values)
		filled = total
		r.Field = fill(r.Field, short)
		total = filled // the summary names it too
		out.Rows[i] = r
	}
	filled = total
	out.Warnings = make([]i18n.Msg, len(p.Warnings))
	for i, w := range p.Warnings {
		out.Warnings[i] = preview.MapValues(w, func(s string) string { return fill(s, short) })
	}
	return &out, filled
}

// shortNames are values with each directory name shortened to its first value.
func shortNames(values map[string]any) map[string]any {
	short := map[string]any{}
	for k, v := range values {
		short[k] = v
		if s, ok := v.(string); ok {
			short[k] = shortName(s)
		}
	}
	return short
}

// shortName is a directory name (uid=ada,ou=people,…) shortened to its first value, and any
// other value as it is.
func shortName(name string) string {
	name = strings.TrimSpace(name)
	if k, rest, ok := strings.Cut(name, "="); ok && !strings.ContainsAny(k, " ,") && strings.Contains(rest, ",") {
		name, _, _ = strings.Cut(rest, ",")
	}
	return name
}

// previewIn puts a change's preview and its steps' previews in the request's language: their
// sentences, rows and undo notes from the forms the previews keep them in, with the words of the
// connection's module translated by the module.
func (o *nodeOps) previewIn(ctx context.Context, inForce locks.Locks) func(approval.Change) approval.Change {
	return inLanguage(i18n.From(ctx), o.connectionWords(ctx, inForce))
}

// connectionWords finds what translates the words of a connection's module into the request's
// language, nil when nothing does. Each connection's module is looked up once.
func (o *nodeOps) connectionWords(ctx context.Context, inForce locks.Locks) func(connection string) func(string) string {
	lang := i18n.From(ctx)
	var (
		registry *connector.Registry
		data     local.Data
		opened   bool
		modules  = map[string]func(string) string{}
	)
	return func(connection string) func(string) string {
		if lang == i18n.English {
			return nil
		}
		if f, ok := modules[connection]; ok {
			return f
		}
		if !opened {
			opened = true
			if _, d, err := o.open(); err == nil {
				data = d
				registry, _ = nodeRegistry(o.directory, inForce, nil)
			}
		}
		var f func(string) string
		if i := data.Find(connection); i >= 0 && registry != nil {
			m := registry.Module(data.Connections[i].Connector)
			f = func(s string) string { return m.T(lang, s) }
		}
		modules[connection] = f
		return f
	}
}

// inLanguage is previewIn for language lang, module giving what translates the words of a
// connection's module.
func inLanguage(lang string, module func(connection string) func(string) string) func(approval.Change) approval.Change {
	return func(c approval.Change) approval.Change {
		m := module(c.Connection)
		if m != nil && c.Task == "" {
			c.Title = m(c.Title)
		}
		c.Title = i18n.T(lang, c.Title)
		c.Preview = translatePreview(c.Preview, lang, m)
		if len(c.Steps) > 0 {
			steps := make([]approval.Preview, len(c.Steps))
			for i := range c.Steps {
				steps[i] = *translatePreview(&c.Steps[i], lang, module(stepSystem(c, c.Steps[i])))
			}
			c.Steps = steps
		}
		return c
	}
}

// translatePreview is a copy of p in language lang, module translating the words of the
// connection's module (nil keeps them). A text without another form stays as it is, except an
// undo note, which may be the module's own words.
func translatePreview(p *approval.Preview, lang string, module func(string) string) *approval.Preview {
	if p == nil {
		return nil
	}
	in := func(m *i18n.Msg, s string) string {
		if m == nil {
			return s
		}
		return m.In(lang, module)
	}
	out := *p
	out.Summary = in(p.SummaryMsg, p.Summary)
	out.Does = in(p.DoesMsg, p.Does)
	out.UndoHow = in(p.UndoMsg, p.UndoHow)
	if p.UndoMsg == nil && p.UndoHow != "" && module != nil {
		out.UndoHow = module(p.UndoHow)
	}
	out.Rows = make([]approval.PreviewRow, len(p.Rows))
	for i, r := range p.Rows {
		r.Field, r.Before, r.After = in(r.FieldMsg, r.Field), in(r.BeforeMsg, r.Before), in(r.AfterMsg, r.After)
		// The marker is a value the plan compares, so it is only translated where it is shown.
		if r.After == tasks.MadeMarker {
			r.After = i18n.T(lang, "(made when it runs)")
		}
		r.FieldMsg, r.BeforeMsg, r.AfterMsg = nil, nil, nil
		out.Rows[i] = r
	}
	out.SummaryMsg, out.DoesMsg, out.UndoMsg = nil, nil, nil
	out.Warnings = make([]i18n.Msg, len(p.Warnings))
	for i, w := range p.Warnings {
		out.Warnings[i] = i18n.V(w.In(lang, module))
	}
	return &out
}

// approvalDetail is c with its values filled in, unless the owner keeps no values. Its preview is
// in language lang already (see previewIn); kept is the change as it was kept.
func approvalDetail(kept, c approval.Change, inForce locks.Locks, lang string) client.ApprovalDetail {
	d := client.ApprovalDetail{ApprovalSummary: approvalSummary(c, lang), Input: c.Input, InputAI: c.Input,
		ValuesKept: !inForce.NoReveal}
	if d.ValuesKept {
		d.Values, d.Names = c.Values, changeNames(kept)
		d.Input, d.Filled, _ = reveal.Fill(c.Input, c.Values)
		d.Why, _, _ = reveal.Fill(c.Why, c.Values)
	} else {
		d.Input, _, _ = reveal.Fill(c.Input, nil)
	}
	d.Input = masking.ShowInvisible(d.Input)
	values := c.Values
	if !d.ValuesKept {
		values = nil
	}
	var n int
	d.Preview, n = filledPreview(c.Preview, values)
	d.Filled += n
	if d.Preview != nil {
		d.Summary = d.Preview.Summary
		if len(d.Preview.Rows) > 0 {
			d.First = firstRow(d.Preview.Rows[0], lang)
		}
	}
	d.Task = c.Task
	if d.Task == tasks.WrittenTitle {
		d.Task = tasks.WrittenMsg().In(lang, nil)
	}
	stopped := stoppedStep(c)
	for i := range c.Steps {
		if i == stopped {
			continue // Stopped says it
		}
		step, n := filledPreview(&c.Steps[i], values)
		d.Filled += n
		if step != nil {
			d.Steps = append(d.Steps, *step)
		}
	}
	d.Lists = approvalLists(lang, c)
	d.Reason = c.Reason
	d.ReadMore = c.ReadMore
	for _, r := range c.Read {
		d.Read = append(d.Read, client.ApprovalRead{Connection: r.Connection, Tool: r.Tool,
			Input: masking.ShowInvisible(r.Input), Texts: r.Texts, Summaries: r.Summaries, Time: r.Time, N: r.N})
	}
	return d
}

func (o *nodeOps) Approvals(ctx context.Context) (client.ApprovalsView, error) {
	st, inForce, err := o.approvals()
	if err != nil {
		return client.ApprovalsView{}, err
	}
	v := client.ApprovalsView{On: inForce.ApproveChanges, Changes: []client.ApprovalSummary{}}
	if st == nil {
		return v, nil
	}
	list, err := st.List()
	if err != nil {
		return client.ApprovalsView{}, err
	}
	in, lang := o.previewIn(ctx, inForce), i18n.From(ctx)
	for _, c := range list {
		if !o.sharesChange(ctx, c) {
			continue
		}
		s := approvalSummary(in(c), lang)
		o.whoseOK(ctx, c, &s)
		v.Changes = append(v.Changes, s)
	}
	return v, nil
}

// maxNames is how many real values ApprovalsNamed shows for one change.
const maxNames = 3

func (o *nodeOps) ApprovalsNamed(ctx context.Context) (client.ApprovalsView, error) {
	st, inForce, err := o.approvals()
	if err != nil || st == nil {
		v, _ := o.Approvals(ctx)
		return v, err
	}
	list, err := st.List()
	if err != nil {
		return client.ApprovalsView{}, err
	}
	v := client.ApprovalsView{On: inForce.ApproveChanges, Changes: []client.ApprovalSummary{}}
	in, lang := o.previewIn(ctx, inForce), i18n.From(ctx)
	for _, c := range list {
		if !o.sharesChange(ctx, c) {
			continue
		}
		inForce := o.valuesFor(ctx, c, inForce)
		kept := c
		c = in(c)
		s := approvalSummary(c, lang)
		o.whoseOK(ctx, c, &s)
		if !inForce.NoReveal {
			s.Names = changeNames(kept)
			s.Why, _, _ = reveal.Fill(c.Why, c.Values)
			shown := len(s.Names)
			if p, n := filledPreview(c.Preview, c.Values); p != nil {
				s.Summary = p.Summary
				if len(p.Rows) > 0 {
					s.First = firstRow(p.Rows[0], lang)
				}
				shown += n
			}
			// The list is read again every few seconds: the values a change shows are recorded
			// the first time this Client shows them.
			if shown > 0 && o.firstListed(c.ID) {
				o.recordReveal(ctx, "approval", c.Connection, shown)
			}
		}
		v.Changes = append(v.Changes, s)
	}
	return v, nil
}

// firstListed reports whether change id is listed with its values for the first time by this
// Client.
func (o *nodeOps) firstListed(id string) bool {
	o.listedMu.Lock()
	defer o.listedMu.Unlock()
	if o.listed == nil {
		o.listed = map[string]bool{}
	}
	if o.listed[id] {
		return false
	}
	o.listed[id] = true
	return true
}

// changeNames are the first people and things change c is about, by their real names: the values
// its input names, in that order. A directory name (uid=ada,ou=people,…) is shortened to its first
// value. For a task they are what its steps touch, since the call can name people the steps never
// touch: a step's target, or else the hidden values its sentence was made with. c is as it was
// kept, because its sentences in another language no longer hold their values apart.
func changeNames(c approval.Change) []string {
	var out []string
	add := func(name string) {
		name = shortName(name)
		// A bare number (a count, an id) says nothing on its own, so it is left out.
		if len(out) == maxNames || strings.Trim(name, "0123456789.-") == "" ||
			slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, name) }) {
			return
		}
		out = append(out, name)
	}
	named := func(text string) {
		for _, tok := range masking.Tokens(text) {
			if k := masking.KindOf(tok); k == "value" || k == "text" {
				continue // a state or a whole text, not who or what the change is about
			}
			if v, ok := c.Values[tok]; ok {
				add(fmt.Sprint(v))
			}
		}
	}
	if c.Tool != "run_task" {
		named(c.Input)
		return out
	}
	for i := range c.Steps {
		step := &c.Steps[i]
		filled := func(text string) {
			if f, _, _ := reveal.Fill(text, c.Values); len(masking.Tokens(f)) == 0 {
				add(masking.ShowInvisible(f))
			}
		}
		switch {
		case step.Target != "":
			filled(step.Target)
		case step.SummaryMsg != nil:
			for _, v := range hiddenValues(*step.SummaryMsg) {
				if toks := masking.Tokens(v); len(toks) == 1 && toks[0] == v {
					named(v)
				} else {
					filled(v)
				}
			}
		default:
			named(step.Summary)
		}
	}
	return out
}

// hiddenValues are the values m was made with that hold a placeholder, in the order m says them.
func hiddenValues(m i18n.Msg) []string {
	if m.Key == "" {
		if len(masking.Tokens(m.Value)) == 0 {
			return nil
		}
		return []string{m.Value}
	}
	var out []string
	for _, a := range m.Args {
		out = append(out, hiddenValues(a)...)
	}
	holes := slices.SortedFunc(maps.Keys(m.Holes), func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.Index(m.Key, "{"+a+"}"), strings.Index(m.Key, "{"+b+"}")), cmp.Compare(a, b))
	})
	for _, k := range holes {
		out = append(out, hiddenValues(m.Holes[k])...)
	}
	return out
}

var errNoChange = client.Problemf(http.StatusNotFound, "There is no such change. It may have expired.")

func (o *nodeOps) Approval(ctx context.Context, id string) (client.ApprovalDetail, error) {
	st, inForce, err := o.approvals()
	if err != nil {
		return client.ApprovalDetail{}, err
	}
	if st == nil {
		return client.ApprovalDetail{}, errNoChange
	}
	c, err := st.Find(id)
	if errors.Is(err, approval.ErrNotFound) {
		return client.ApprovalDetail{}, errNoChange
	}
	if err != nil {
		return client.ApprovalDetail{}, err
	}
	if !o.sharesChange(ctx, c) {
		return client.ApprovalDetail{}, errNoChange
	}
	inForce = o.valuesFor(ctx, c, inForce)
	lang, module := i18n.From(ctx), o.connectionWords(ctx, inForce)
	d := approvalDetail(c, inLanguage(lang, module)(c), inForce, lang)
	o.whoseOK(ctx, c, &d.ApprovalSummary)
	seenByAI(c, &d)
	inParts(c, &d, lang, module)
	d.Result = o.approvalResult(ctx, c)
	if o.isHere(ctx) { // the sessions are for the person of this computer
		if s, i := o.approvalCall(id); s != nil {
			d.Session, d.N = s.ID, s.Lines[i].N
			d.Story = o.approvalStory(ctx, s, i)
			if d.Result != nil && d.Result.OK == nil && d.Result.Run == "" {
				d.Result.OK = approvedCall(s, id)
			}
		}
	}
	d.Field = o.approvalField(ctx, c)
	shown := d.Filled
	for _, comparison := range c.Comparisons {
		sh := *comparison
		if !d.ValuesKept {
			sh.Parts = nil
		}
		for _, part := range sh.Parts {
			shown += len(part.Rows)
		}
		d.Comparisons = append(d.Comparisons, shownView(texts{lang: lang}, &sh))
	}
	o.stoppedRuns(ctx, c, &d)
	if w := o.writtenOf(c); w != nil {
		d.Written = o.approvalWritten(ctx, w)
		shown += w.Filled
	}
	if shown > 0 {
		o.recordReveal(ctx, "approval", c.Connection, shown)
	}
	return d, nil
}

// approvalCall finds the kept AI session that asked for change id and the place of that call in its
// lines, if any.
func (o *nodeOps) approvalCall(id string) (*reveal.Session, int) {
	keep, _, env, err := o.revealState()
	if err != nil || env == nil || keep <= 0 {
		return nil, 0
	}
	list, err := reveal.List(o.directory, env, keep, o.now)
	if err != nil {
		return nil, 0
	}
	for _, s := range list {
		full, err := reveal.Open(o.directory, s.ID, env, keep, o.now)
		if err != nil {
			continue
		}
		if i := slices.IndexFunc(full.Lines, func(l reveal.Line) bool { return l.ApprovalID == id }); i >= 0 {
			return &full, i
		}
	}
	return nil, 0
}

func (o *nodeOps) DecideApproval(ctx context.Context, id string, approve bool, reason string) (client.ApprovalDetail, error) {
	return o.decideApproval(ctx, id, approve, reason, false)
}

func (o *nodeOps) TellApproval(ctx context.Context, id, words string) (client.ApprovalDetail, error) {
	return o.decideApproval(ctx, id, false, words, true)
}

func (o *nodeOps) decideApproval(ctx context.Context, id string, approve bool, reason string, tell bool) (client.ApprovalDetail, error) {
	st, inForce, err := o.approvals()
	if err != nil {
		return client.ApprovalDetail{}, err
	}
	if st == nil {
		return client.ApprovalDetail{}, errNoChange
	}
	var draft *extras.Draft
	if approve {
		if asked, err := st.Find(id); err == nil {
			if draft, err = o.draftFor(ctx, asked, inForce); err != nil {
				return client.ApprovalDetail{}, err
			}
		}
	}
	app, appKey := appBy(ctx)
	c, err := st.DecideAs(id, approve, reason, approval.Decider{App: app, AppKey: appKey,
		Person: rules.From(ctx).Person, Rules: o.rulesInForce(), Tell: tell})
	switch {
	case errors.Is(err, approval.ErrNotFound):
		return client.ApprovalDetail{}, errNoChange
	case errors.Is(err, approval.ErrNotYours):
		return client.ApprovalDetail{}, client.Problemf(http.StatusForbidden, "Somebody else decides on this change.")
	case errors.Is(err, approval.ErrDecided):
		return client.ApprovalDetail{}, client.Problemf(http.StatusConflict, "This change was already decided.")
	case errors.Is(err, approval.ErrExpired):
		return client.ApprovalDetail{}, client.Problemf(http.StatusGone,
			"This change expired before it was decided. Ask your AI tool to try it again.")
	case err != nil:
		return client.ApprovalDetail{}, err
	}
	state := activity.ApprovalRejected
	if approve {
		state = activity.ApprovalApproved
	}
	o.recordActivity(activity.Entry{Time: time.Now(), Tool: activity.ClientTool, Connection: c.Connection, Action: c.Action,
		Change: true, OK: true, Approval: state, ApprovalID: c.ID, App: app, AppKey: appKey})
	o.recordDecision(c, app, rules.From(ctx).Person)
	// Under rules a yes may still need somebody else's: the change then goes on waiting.
	if draft != nil && c.State == approval.Approved {
		if c, err = o.keepDraft(st, c, draft); err != nil {
			return client.ApprovalDetail{}, err
		}
	}
	if c.Routine != "" {
		o.kickRoutines()
	}
	if c.Run != "" {
		if err := o.taskDecided(ctx, st, c); err != nil {
			return client.ApprovalDetail{}, err
		}
	}
	inForce = o.valuesFor(ctx, c, inForce)
	d := approvalDetail(c, o.previewIn(ctx, inForce)(c), inForce, i18n.From(ctx))
	o.whoseOK(ctx, c, &d.ApprovalSummary)
	return d, nil
}
