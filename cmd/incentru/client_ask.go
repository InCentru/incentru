// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/rules"
)

const (
	// askTime is how long each system has to answer when it is asked for a name.
	askTime = 8 * time.Second
	// askGrace is how much longer a system's connector has to hand over what it got by then.
	askGrace = 500 * time.Millisecond
	// askWait is the longest a request waits for the next answer of a system.
	askWait = 20 * time.Second
	// askKept is how long the answers are kept once all are in.
	askKept = 10 * time.Minute
	// minAsk and maxAsk bound how many characters a system is asked for.
	minAsk, maxAsk = 2, 100
)

// systemAsk is one name asked of the systems at once.
type systemAsk struct {
	id, person, query, systems string
	cancel                     context.CancelFunc
	over                       chan struct{} // closed when no system is asked any more

	mu      sync.Mutex
	steps   []askStep
	left    int // systems that have not answered
	rev     int
	changed chan struct{} // closed at the next change
	ended   time.Time
}

type askStep struct {
	system, connector, name string
	state                   string
	got                     index.Asked
	problem                 string // one of problemTexts, when something went wrong
	took                    time.Duration
	read                    time.Time
}

func (a *systemAsk) done() bool { return a.left == 0 }

// set ends the i-th step.
func (a *systemAsk) set(i int, change func(*askStep)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	change(&a.steps[i])
	a.left--
	if a.done() {
		a.ended = time.Now()
	}
	a.rev++
	close(a.changed)
	a.changed = make(chan struct{})
}

func (a *systemAsk) view(ctx context.Context) client.FindAsk {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := client.FindAsk{ID: a.id, Query: a.query, Done: a.done(), Revision: strconv.Itoa(a.rev), Systems: []client.FindAsked{}}
	for _, s := range a.steps {
		x := client.FindAsked{System: s.system, Connector: s.connector, State: s.state, Found: s.got.Found, New: s.got.New, Read: s.read}
		if s.state == client.AskCannot {
			x.Says = i18n.Tc(ctx, "%s can't be asked for a name. Only its list was searched.", s.system)
			v.Systems = append(v.Systems, x)
			continue
		}
		x.What = i18n.Tc(ctx, "Asking %s for “%s”", s.system, a.query)
		if s.state != client.AskAsking {
			took := s.took.Milliseconds()
			x.TookMS = &took
		}
		switch s.state {
		case client.AskFound:
			x.Says = i18n.Nc(ctx, s.got.Found, "Found %d", "Found %d")
		case client.AskNone:
			x.Says = i18n.Tc(ctx, "Found nothing.")
		}
		if s.problem != "" {
			x.Problem = askProblem(ctx, s)
		}
		v.Found, v.New = v.Found+s.got.Found, v.New+s.got.New
		v.Systems = append(v.Systems, x)
	}
	return v
}

// askProblem says why a system did not answer, with its name.
func askProblem(ctx context.Context, s askStep) string {
	switch s.problem {
	case "timeout":
		return i18n.Tc(ctx, "%s did not answer in time. Try again in a minute.", s.system)
	case "stopped":
		return i18n.Tc(ctx, "%s was not asked to the end, because you stopped it.", s.system)
	case "failed", "not_found", "invalid":
		return i18n.Tc(ctx, "%s could not look for this name. Its list was searched.", s.system)
	}
	title, fix := problemText(i18n.From(ctx), s.problem, nil)
	return s.system + ": " + strings.TrimSpace(title+" "+fix)
}

// AskSystems asks every system the person in ctx may see for the name in q, all at the same time,
// and returns at once. Without systems, all of them are asked.
func (o *nodeOps) AskSystems(ctx context.Context, q string, systems []string) (client.FindAsk, error) {
	q = o.nameIn(ctx, q)
	if n := utf8.RuneCountInString(q); n < minAsk || n > maxAsk {
		return client.FindAsk{}, client.Problemf(http.StatusBadRequest, "Type a name of %d to %d characters.", minAsk, maxAsk)
	}
	who := rules.From(ctx).Person
	wanted := strings.Join(slices.Sorted(slices.Values(systems)), "\x00")
	o.asksMu.Lock()
	defer o.asksMu.Unlock()
	for id, a := range o.asks {
		a.mu.Lock()
		done, ended := a.done(), a.ended
		a.mu.Unlock()
		switch {
		case !done && a.person == who && a.query == q && a.systems == wanted:
			return a.view(ctx), nil // asked twice, as by two windows
		case done && time.Since(ended) > askKept:
			delete(o.asks, id)
		}
	}

	r, err := newRefresher(o.directory, o.locksFile, o.getenv, o.log)
	if err != nil {
		return client.FindAsk{}, err
	}
	// A system's schema is read with its lists: here it would take time from the answer.
	r.Read = indexRead(o.directory, o.locksFile, o.getenv, func(*contract.Index) time.Duration { return -1 })
	conns, err := r.Conns()
	if err != nil {
		return client.FindAsk{}, err
	}
	sees, err := seenKinds(ctx, o.ruleSource(), o.allConns)
	if err != nil {
		return client.FindAsk{}, err
	}
	stats := r.Store.Statuses()
	a := &systemAsk{id: rand.Text(), person: who, query: q, systems: wanted, changed: make(chan struct{}), over: make(chan struct{})}
	type question struct {
		conn index.Conn
		sees func(*contract.IndexKind) bool
		step int
	}
	var asks []question
	for _, c := range conns {
		// A system kept out of the list is not looked in at all.
		if c.Spec == nil || len(c.Spec.Kinds) == 0 || c.Off || len(systems) > 0 && !slices.Contains(systems, c.Name) {
			continue
		}
		kinds, ok := sees(c.ID)
		if !ok {
			continue
		}
		seesKind := func(k *contract.IndexKind) bool { return kinds == nil || kinds[index.KindKey(k.Kind, k.Label)] }
		if !slices.ContainsFunc(c.Spec.Kinds, func(k contract.IndexKind) bool { return seesKind(&k) }) {
			continue
		}
		step := askStep{system: c.Name, connector: c.Connector, state: client.AskCannot, read: stats[c.ID].Last}
		if slices.ContainsFunc(c.Spec.Kinds, func(k contract.IndexKind) bool { return k.Find != nil && seesKind(&k) }) {
			step.state = client.AskAsking
			asks = append(asks, question{c, seesKind, len(a.steps)})
		}
		a.steps = append(a.steps, step)
	}
	a.left = len(asks)
	if a.done() {
		a.ended = time.Now()
	}
	// The systems are asked to the end when the page that wanted it is closed.
	run, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	a.cancel = func() { cancel(doing.ErrStopped) }
	if o.asks == nil {
		o.asks = map[string]*systemAsk{}
	}
	o.asks[a.id] = a
	limit := cmp.Or(o.askTime, askTime)
	var all sync.WaitGroup
	for _, x := range asks {
		all.Go(func() { o.askSystem(run, r, a, x.step, x.conn, x.sees, limit) })
	}
	go func() {
		all.Wait()
		cancel(nil)
		close(a.over)
	}()
	return a.view(ctx), nil
}

// askSystem asks one system, and notes what it answered or that it did not within limit.
func (o *nodeOps) askSystem(ctx context.Context, r *index.Refresher, a *systemAsk, step int, c index.Conn,
	sees func(*contract.IndexKind) bool, limit time.Duration) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Ask, System: c.Name, Query: a.query})
	defer job.End()
	type answer struct {
		got index.Asked
		err error
	}
	// A connector that does not notice that its time is up holds up nothing.
	answers := make(chan answer, 1)
	go func() {
		got, err := r.Ask(ctx, c, a.query, sees)
		answers <- answer{got, err}
	}()
	var got answer
	select {
	case got = <-answers:
	case <-ctx.Done():
		// One of its lists may have answered before the time was up.
		select {
		case got = <-answers:
		case <-time.After(askGrace):
			got.err = context.Cause(ctx)
		}
	}
	a.set(step, func(s *askStep) {
		s.took, s.got = time.Since(start), got.got
		switch {
		case got.got.Found > 0:
			s.state = client.AskFound
		case got.err != nil:
			s.state = client.AskFailed
		default:
			s.state = client.AskNone
		}
		if got.err != nil {
			s.problem = askTrouble(got.err)
		}
	})
	if got.err != nil && o.log != nil {
		o.log.Debug("a system could not be asked for a name", "connection", c.Name, "error", got.err)
	}
}

func askTrouble(err error) string {
	var e *connector.Error
	switch {
	case errors.Is(err, doing.ErrStopped):
		return "stopped"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &e):
		return classifyFailure(e.Code, e.Message)
	}
	return "failed"
}

// nameIn is the name q asks for, without the words that say what else has to be true: a system is
// asked for "ana popescu", not for "who is ana popescu". Without a name, it is all of q.
func (o *nodeOps) nameIn(ctx context.Context, q string) string {
	q = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, q)), " ")
	s, registry, err := o.searcher(ctx)
	if err != nil || s == nil || q == "" {
		return q
	}
	var name []string
	for _, c := range s.AskContext(ctx, q, index.Options{Words: findWords(ctx, registry), Limit: 1, Exact: true}).Conditions {
		if c.What == index.WhatName || c.What == index.WhatOf {
			name = append(name, c.From)
		}
	}
	return cmp.Or(strings.Join(name, " "), q)
}

// asked is the question called id when the person in ctx asked it.
func (o *nodeOps) asked(ctx context.Context, id string) (*systemAsk, error) {
	o.asksMu.Lock()
	defer o.asksMu.Unlock()
	a := o.asks[id]
	if a == nil || a.person != rules.From(ctx).Person {
		return nil, client.Problemf(http.StatusNotFound, "This search is no longer kept. Search again.")
	}
	return a, nil
}

func (o *nodeOps) SystemsAsked(ctx context.Context, id, after string) (client.FindAsk, error) {
	a, err := o.asked(ctx, id)
	if err != nil {
		return client.FindAsk{}, err
	}
	a.mu.Lock()
	changed, wait := a.changed, after == strconv.Itoa(a.rev) && !a.done()
	a.mu.Unlock()
	if wait {
		limit := time.NewTimer(askWait)
		defer limit.Stop()
		select {
		case <-changed:
		case <-limit.C:
		case <-ctx.Done():
			return client.FindAsk{}, ctx.Err()
		}
	}
	return a.view(ctx), nil
}

func (o *nodeOps) StopAsking(ctx context.Context, id string) (client.FindAsk, error) {
	a, err := o.asked(ctx, id)
	if err != nil {
		return client.FindAsk{}, err
	}
	a.cancel()
	<-a.over // within askGrace: nobody waits longer for a system after the stop
	return a.view(ctx), nil
}
