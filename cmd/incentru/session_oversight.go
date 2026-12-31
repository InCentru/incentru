// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/InCentru/incentru/internal/rules"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/oversight"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
)

// What an organisation collects of the AI sessions on this computer, for the person they are about.

// collected is the organisation's setting in force here, or nil when nothing can be collected.
func (o *nodeOps) collected() (*oversight.Set, error) {
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return nil, err
	}
	if inForce.OrgKeyAtLeast(locks.OrgKeyNever) {
		return nil, nil
	}
	return oversight.NewSource(o.directory).Current(), nil
}

func (o *nodeOps) Oversight(ctx context.Context) (client.OversightView, error) {
	set, err := o.collected()
	if err != nil {
		return client.OversightView{}, err
	}
	t, ok := set.Terms(o.oversightPerson(ctx, set))
	if !ok {
		return client.OversightView{}, nil
	}
	return client.OversightView{On: true, Org: t.OrgName, Since: t.Since, Reason: t.Reason, Look: t.Look, KeepDays: t.KeepDays,
		LongerBecause: t.LongerBecause, Terms: t.Digest, Shown: oversight.Shown(o.directory, t)}, nil
}

func (o *nodeOps) OversightShown(ctx context.Context, terms string) error {
	set, err := o.collected()
	if err != nil {
		return err
	}
	// Terms that changed while the page was open were not the ones shown.
	if t, ok := set.Terms(o.oversightPerson(ctx, set)); ok && t.Digest == terms {
		return oversight.MarkShown(o.directory, t, o.clock())
	}
	return nil
}

// sessionOrg is what the organisation has of a session: exactly what was sent, and who opened its
// names. It is nil when no organisation collects or ever got it.
func (o *nodeOps) sessionOrg(ctx context.Context, s *sessions.Session, env *secrets.Envelope) (*client.SessionOrg, error) {
	set, err := o.collected()
	if err != nil {
		return nil, err
	}
	sent, err := sessions.LoadSent(o.directory, env, s.ID)
	if err != nil {
		return nil, err
	}
	v := &client.SessionOrg{Looks: []client.SessionLook{}}
	for _, l := range s.Looks {
		name := l.Name
		if name == "" {
			name = l.User
		}
		v.Looks = append(v.Looks, client.SessionLook{Name: name, Why: l.Why, At: l.At, Values: l.Values})
	}
	if sent != nil && sent.Out.V != 0 {
		v.Name, v.State, v.Sent, v.More, v.Cut = sent.OrgName, client.OrgHas, sent.At, sent.Out.More, sent.Out.Cut
		for _, p := range sent.Out.Purposes {
			v.Purposes = append(v.Purposes, client.SessionPurpose{Text: p.Text, At: p.At})
		}
		v.Steps = o.sentSteps(ctx, sent.Out.Steps)
		return v, nil
	}
	if t, ok := set.Collects(s); ok {
		v.Name, v.State = t.OrgName, client.OrgWaits
		return v, nil
	}
	if t, ok := set.Terms(o.oversightPerson(ctx, set)); ok {
		v.Name, v.State = t.OrgName, client.OrgNot
		return v, nil
	}
	return nil, nil
}

// sentSteps are steps as they were sent, for the page that shows the machine's own.
func (o *nodeOps) sentSteps(ctx context.Context, steps []sessions.OutStep) []client.SessionStep {
	title := o.stepTitles(ctx)
	out := make([]client.SessionStep, 0, len(steps))
	for i, st := range steps {
		s := sessions.Step{N: i + 1, At: st.At, Last: st.Last, Times: st.Times, What: st.What, System: st.System, Integration: st.Integration,
			Action: st.Action, Title: st.Title, Does: st.Does, Found: st.Found, Of: st.Of, Hidden: st.Hidden, Texts: st.Texts, Why: st.Why, Fields: st.Fields}
		if st.Decided != "" {
			s.Decision = &sessions.Decision{State: st.Decided, By: sessions.By{Kind: st.DecidedBy}}
		}
		if st.Ran != "" {
			s.Ended = &sessions.RunEnd{State: st.Ran, Changes: st.Changes, Systems: st.Systems, Undone: st.Undone}
		}
		v := client.SessionStep{Step: s, Title: title(s), About: []client.SessionValue{}, Untold: st.Untold}
		for _, tok := range st.About {
			v.About = append(v.About, client.SessionValue{Token: tok})
		}
		out = append(out, v)
	}
	return out
}

// personalSessions reports whether ctx may see only the sessions recorded as its own person's. On
// a person's own computer every session is theirs, also one from before the rules named them.
func (o *nodeOps) personalSessions(ctx context.Context) bool {
	who := rules.From(ctx).Person
	if o.server {
		return who != "" || o.rulesInForce() != nil || enrolled(o.directory)
	}
	return who != "" && who != o.rulesInForce().Here()
}
func (o *nodeOps) ownsSession(ctx context.Context, person string) bool {
	return !o.personalSessions(ctx) || person != "" && person == rules.From(ctx).Person
}
func (o *nodeOps) oversightPerson(ctx context.Context, set *oversight.Set) string {
	if o.personalSessions(ctx) {
		return rules.From(ctx).Person
	}
	return set.Person()
}

func (o *nodeOps) ClearSessions(ctx context.Context, id string) (client.ClearedSessions, error) {
	if !o.personalSessions(ctx) {
		return o.clearRecords(id)
	}
	env, _, _, _, err := o.keptSessions()
	var done client.ClearedSessions
	if err != nil || env == nil {
		return done, err
	}
	list, err := sessions.List(o.directory, env, time.Time{}, math.MaxInt)
	if err != nil {
		return done, err
	}
	for _, rec := range list {
		if !o.ownsSession(ctx, rec.Person) || id != "" && id != rec.ID {
			continue
		}
		one, e := o.clearRecords(rec.ID)
		if e != nil {
			return done, e
		}
		done.Cleared = true
		if one.Org != "" {
			done.Org = one.Org
		}
		done.Stay += one.Stay
	}
	if id != "" && !done.Cleared {
		return done, client.Problemf(http.StatusNotFound, "There is no such AI session.")
	}
	return done, nil
}
func (o *nodeOps) clearRecords(id string) (client.ClearedSessions, error) {
	none := client.ClearedSessions{}
	if id != "" && !reveal.ValidID(id) {
		return none, client.Problemf(http.StatusNotFound, "There is no such AI session.")
	}
	if err := reveal.Clear(o.directory, id); err != nil {
		return none, err
	}
	done := client.ClearedSessions{Cleared: true}
	stay, env, err := o.waitingRecords(id, &done)
	if err != nil {
		return none, err
	}
	if len(stay) == 0 {
		return done, sessions.Delete(o.directory, id)
	}
	all, err := sessions.List(o.directory, env, time.Time{}, math.MaxInt)
	if err != nil {
		return none, err
	}
	for _, s := range all {
		switch {
		case id != "" && s.ID != id:
			continue
		case stay[s.ID]:
			err = sessions.ForgetWords(o.directory, env, s.ID)
		default:
			err = sessions.Delete(o.directory, s.ID)
		}
		if err != nil {
			return none, err
		}
	}
	return done, nil
}

// waitingRecords are the records, of session id or of all, that the organisation collects and doesn't
// have yet: they stay until it does. done says how many and whose.
func (o *nodeOps) waitingRecords(id string, done *client.ClearedSessions) (map[string]bool, *secrets.Envelope, error) {
	set, err := o.collected()
	since, _, on := set.Earliest()
	if err != nil || !on {
		return nil, nil, err
	}
	env, _, _, _, err := o.keptSessions()
	if err != nil || env == nil {
		return nil, nil, err
	}
	list, err := sessions.List(o.directory, env, since, math.MaxInt)
	if err != nil {
		return nil, nil, err
	}
	stay := map[string]bool{}
	for i := range list {
		s := &list[i]
		if id != "" && s.ID != id {
			continue
		}
		sent, err := sessions.LoadSent(o.directory, env, s.ID)
		if err != nil {
			return nil, nil, err
		}
		if set.Waits(s, sent, o.clock()) {
			t, _ := set.Collects(s)
			stay[s.ID], done.Org = true, t.OrgName
		}
	}
	done.Stay = len(stay)
	return stay, env, nil
}
