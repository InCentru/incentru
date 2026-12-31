// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// maxSessions is how many records the app lists.
const maxSessions = 500

// addToRecord adds l to the record of session id. A session without a record gets none.
func addToRecord(directory string, store *local.Store, log *slog.Logger, id string, l sessions.Line) {
	if !sessions.ValidID(id) || !store.HasKey() {
		return
	}
	env, err := store.Key()
	if err == nil {
		err = sessions.Append(directory, env, id, l)
	}
	if err != nil && !errors.Is(err, sessions.ErrNoSession) {
		log.Warn("the record of an AI session cannot be added to", "error", err)
	}
}

// recordRunEnds tells the record of the AI session that started a task's run how the run ended, and
// when it was taken back.
func recordRunEnds(directory string, store *local.Store, log *slog.Logger) func(r *tasks.Run, undone bool, app string) {
	return func(r *tasks.Run, undone bool, app string) {
		if r.By.Session == "" {
			return
		}
		end := sessions.RunEnd{Run: r.ID, State: r.State, At: time.Now().UTC(), Undone: r.Undone()}
		end.Changes, end.Systems = r.Changes()
		if undone {
			end.By = &sessions.By{Kind: sessions.ByYou}
			if app != "" {
				end.By = &sessions.By{Kind: sessions.ByApp, Name: app}
			}
		}
		addToRecord(directory, store, log, r.By.Session, sessions.Line{Run: &end})
	}
}

// recordDecision tells the record of the AI session that asked for change c what person, or an app
// paired with this server, decided. A change that still waits for somebody else's yes is not decided.
func (o *nodeOps) recordDecision(c approval.Change, app, person string) {
	state := ""
	switch c.State {
	case approval.Approved, approval.Used:
		state = sessions.Approved
	case approval.Rejected:
		state = sessions.Rejected
	default:
		return
	}
	by := sessions.By{Kind: sessions.ByYou}
	switch {
	case person != "" && person != c.Asker:
		by = sessions.By{Kind: sessions.ByPerson, ID: person, Name: o.rulesInForce().Name(contract.RuleWho{Person: person})}
	case app != "":
		by = sessions.By{Kind: sessions.ByApp, Name: app}
	}
	store, _, err := o.open()
	if err != nil {
		return
	}
	addToRecord(o.directory, store, o.log, c.Session, sessions.Line{Decision: &sessions.Decision{
		Approval: c.ID, State: state, At: time.Now().UTC(), By: by}})
}

// keptSessions are the records of the AI sessions and what is still kept of the values, by id.
func (o *nodeOps) keptSessions() (env *secrets.Envelope, keep time.Duration, locked bool, data local.Data, err error) {
	keep, data, env, err = o.revealState()
	if !errors.Is(err, errRevealLocked) {
		return env, keep, false, data, err
	}
	store, data, err := o.open()
	if err == nil && store.HasKey() {
		env, err = store.Key()
	}
	return env, 0, true, data, err
}

// recordSummary is what the list of AI sessions says of a record. words says the AI tool's own words
// may be shown as it wrote them.
func recordSummary(s *sessions.Session, words bool, now time.Time) client.SessionSummary {
	v := client.SessionSummary{ID: s.ID, AITool: s.Tool, Started: s.Began, Last: s.Last, Ended: s.Ended, Connections: s.Systems(),
		Recorded: true, More: s.More}
	if v.Connections == nil {
		v.Connections = []string{}
	}
	v.Calls = s.More
	for _, p := range s.Purposes {
		v.Purposes = append(v.Purposes, client.SessionPurpose{Text: purposeText(p, words), At: p.At})
	}
	for i := range s.Steps {
		st := &s.Steps[i]
		times := max(st.Times, 1)
		v.Calls += times
		day := st.At.Local().Format(time.DateOnly)
		n := len(v.Days)
		if n == 0 || v.Days[n-1].Day != day {
			v.Days = append(v.Days, client.SessionDay{Day: day, First: st.At})
			n++
		}
		d := &v.Days[n-1]
		d.Last = st.At
		if !st.Last.IsZero() && st.Last.Local().Format(time.DateOnly) == day {
			d.Last = st.Last
		}
		if st.System != "" && !slices.Contains(d.Systems, st.System) {
			d.Systems = append(d.Systems, st.System)
		}
		countStep(&d.SessionCounts, st, times, now)
	}
	for _, d := range v.Days {
		v.Add(d.SessionCounts)
	}
	return v
}

func countStep(c *client.SessionCounts, st *sessions.Step, times int, now time.Time) {
	switch st.What {
	case sessions.Searched, sessions.Read:
		c.Reads += times
		if st.Found != nil {
			c.Found += *st.Found
		}
	case sessions.Changed:
		if st.Of > 0 && st.Found != nil {
			c.Changes += *st.Found
		} else {
			c.Changes += times
		}
	case sessions.Task:
		if st.Ended != nil {
			c.Changes += st.Ended.Changes
			c.Undone += st.Ended.Undone
		}
	case sessions.Refused:
		c.Refused += times
	case sessions.Failed:
		c.Failed += times
	case sessions.Asked:
		if st.Decision == nil && now.Before(st.Until) {
			c.Waiting++
		}
	}
}

func purposeText(p sessions.Purpose, words bool) string {
	if words && p.Own != "" {
		return p.Own
	}
	return p.Clean
}

func (o *nodeOps) clock() time.Time {
	if o.now != nil {
		return o.now()
	}
	return time.Now()
}

func (o *nodeOps) Sessions(ctx context.Context) (client.SessionsView, error) {
	env, keep, locked, data, err := o.keptSessions()
	if err != nil {
		return client.SessionsView{}, err
	}
	v := client.SessionsView{Locked: locked, Sessions: []client.SessionSummary{}, Chats: []client.ChatSource{}}
	if !locked {
		v.KeepHours, v.Chats = local.RevealKeepHours(data.Settings), o.chatSources(data.Settings)
	}
	if env == nil {
		return v, nil
	}
	if err := sessions.Sweep(o.directory, o.now); err != nil {
		return client.SessionsView{}, err
	}
	kept := map[string]reveal.Session{}
	if keep > 0 {
		list, err := reveal.List(o.directory, env, keep, o.now)
		if err != nil {
			return client.SessionsView{}, err
		}
		for _, s := range list {
			kept[s.ID] = s
		}
	}
	records, err := o.records.List(o.directory, env, time.Time{}, maxSessions)
	if err != nil {
		return client.SessionsView{}, err
	}
	if o.personalSessions(ctx) {
		v.Chats = nil
	}
	for i := range records {
		if !o.ownsSession(ctx, records[i].Person) {
			continue
		}
		s := recordSummary(&records[i], keep > 0, o.clock())
		_, s.Values = kept[s.ID]
		delete(kept, s.ID)
		v.Sessions = append(v.Sessions, s)
	}
	if o.personalSessions(ctx) {
		kept = nil
	}
	for _, s := range kept {
		v.Sessions = append(v.Sessions, sessionSummary(s))
	}
	slices.SortStableFunc(v.Sessions, func(a, b client.SessionSummary) int { return b.Last.Compare(a.Last) })
	return v, nil
}

// Session is one AI session: the steps of its record, and while the values are kept its calls with
// them filled in.
func (o *nodeOps) Session(ctx context.Context, id string) (client.SessionDetail, error) {
	env, keep, _, _, err := o.keptSessions()
	if err != nil {
		return client.SessionDetail{}, err
	}
	gone := client.Problemf(http.StatusNotFound, "There is no such AI session. It may have expired or been cleared.")
	if env == nil {
		return client.SessionDetail{}, gone
	}
	rec, recErr := sessions.Open(o.directory, id, env)
	if !o.ownsSession(ctx, rec.Person) {
		return client.SessionDetail{}, gone
	}
	if recErr != nil && !errors.Is(recErr, sessions.ErrNoSession) {
		return client.SessionDetail{}, recErr
	}
	d, err := client.SessionDetail{Lines: []client.RevealedCall{}}, reveal.ErrNoSession
	values := map[string]any{}
	if keep > 0 {
		var s reveal.Session
		if s, err = reveal.Open(o.directory, id, env, keep, o.now); err == nil {
			d = o.revealedSession(ctx, s)
			for _, l := range s.Lines {
				for tok, v := range l.Values {
					values[tok] = v
				}
			}
		}
	}
	switch {
	case err != nil && !errors.Is(err, reveal.ErrNoSession):
		return client.SessionDetail{}, err
	case err != nil && recErr != nil:
		return client.SessionDetail{}, gone
	case recErr != nil:
		d.SessionSummary.Values = true
		return d, nil
	}
	d.SessionSummary = recordSummary(&rec, keep > 0, o.clock())
	d.SessionSummary.Values = err == nil
	d.Steps = o.sessionSteps(ctx, &rec, values)
	d.Org, err = o.sessionOrg(ctx, &rec, env)
	return d, err
}

// sessionSteps are the steps of a record for the person, in the request's language, with those of
// values that are still kept.
func (o *nodeOps) sessionSteps(ctx context.Context, s *sessions.Session, values map[string]any) []client.SessionStep {
	title := o.stepTitles(ctx)
	out := make([]client.SessionStep, 0, len(s.Steps))
	for _, st := range s.Steps {
		v := client.SessionStep{Step: st, Title: title(st), About: []client.SessionValue{}}
		for _, tok := range st.About {
			val := client.SessionValue{Token: tok}
			if x, ok := values[tok]; ok {
				val.Value, _, _ = reveal.Fill(tok, map[string]any{tok: x})
			}
			v.About = append(v.About, val)
		}
		if st.What == sessions.Asked && st.Decision == nil && !st.Until.IsZero() && !o.clock().Before(st.Until) {
			v.Expired = true
		}
		out = append(out, v)
	}
	return out
}

// stepTitles says what a step's action does, in the request's language: by the integration's own
// words for it, or by the title it had when the record was made.
func (o *nodeOps) stepTitles(ctx context.Context) func(sessions.Step) string {
	lang := i18n.From(ctx)
	var registry *connector.Registry
	if _, r, err := nodeLocks(o.directory, o.locksFile, o.getenv); err == nil {
		registry = r
	}
	return func(st sessions.Step) string {
		if registry != nil && st.Integration != "" && st.Action != "" {
			if m := registry.Module(st.Integration); m != nil {
				if a := m.Actions[st.Action]; a != nil && a.Title != "" {
					return m.T(lang, a.Title)
				}
			}
		}
		switch {
		case st.Title != "":
			return i18n.T(lang, st.Title)
		case strings.TrimSpace(st.Action) != "":
			return i18n.T(lang, preview.Humanize(st.Action))
		}
		return ""
	}
}
