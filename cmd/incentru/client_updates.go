// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
)

const (
	// pressWait is how long fetching the index may take once somebody asked for the updates.
	pressWait = time.Minute
	// indexRetry is how long the app waits after the marketplace did not answer before it asks
	// again by itself.
	indexRetry = time.Hour
	// runShown is how long a run that is done is still told of.
	runShown = time.Hour
)

// integrationUpdates is the run that updates the integrations, going on or done.
type integrationUpdates struct {
	mu       sync.Mutex
	run      client.UpdateRun
	failed   map[string]error // why each of run.Failed failed
	problem  error            // why nothing could be updated
	finished time.Time
	// tried is when the marketplace last did not answer the app's own look for new versions.
	tried time.Time
}

// IntegrationUpdates lists what can be updated. By itself it fetches the marketplace index at most
// once a day, and not at all when the person turned off looking for updates.
func (o *nodeOps) IntegrationUpdates(ctx context.Context, refresh bool) (client.UpdatesView, error) {
	v := client.UpdatesView{Offers: []client.UpdateOffer{}, Stays: []client.UpdateStay{}}
	_, data, err := o.open()
	if err != nil {
		return v, err
	}
	v.Run, _ = o.UpdateRun(ctx)
	src := marketSource(o.directory, o.getenv)
	ix := keptIndex(o.directory)
	busy := v.Run.State != "" && v.Run.State != client.UpdateDone
	if !busy && (refresh || o.mayLook(src, data.Settings.UpdateCheckOff)) {
		ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Check, Automatic: !refresh})
		defer job.End()
		fetch, cancel := context.WithTimeout(ctx, refreshWait)
		got, st, err := src.Index(fetch)
		cancel()
		if err != nil || st.Cached {
			o.updates.mu.Lock()
			o.updates.tried = time.Now()
			o.updates.mu.Unlock()
			if refresh {
				v.Problem = i18n.Tc(ctx, indexProblem(err))
			}
		}
		if err == nil {
			ix = got
		}
	}
	if ix == nil {
		return v, nil
	}
	installed, _ := installedByKey(o.directory)
	updates, stay := updatesOn(ix, installed)
	for _, s := range updates {
		var systems []string
		for _, c := range data.Connections {
			if c.Connector == s.Key {
				systems = append(systems, c.Name)
			}
		}
		v.Offers = append(v.Offers, client.UpdateOffer{Key: s.Key, Name: s.Name, From: s.Current, To: s.Offered, Systems: systems})
	}
	for _, s := range stay {
		one := client.UpdateStay{Key: s.Key, Name: s.Name, Version: s.Current, Why: client.StaysWithdrawn, Reason: s.Withdrawn}
		switch {
		case s.Offered != "":
			one.Why, one.Newer = client.StaysChosen, s.Offered
		case s.NeedsNewer != "":
			one.Why, one.Newer = client.StaysNeedsNewer, s.NeedsNewer
		}
		v.Stays = append(v.Stays, one)
	}
	slices.SortFunc(v.Offers, func(a, b client.UpdateOffer) int { return byName(a.Name, b.Name) })
	slices.SortFunc(v.Stays, func(a, b client.UpdateStay) int { return byName(a.Name, b.Name) })
	return v, nil
}

func byName(a, b string) int {
	return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
}

// mayLook reports whether the app may fetch the marketplace index by itself now.
func (o *nodeOps) mayLook(src *integrations.Source, off bool) bool {
	o.updates.mu.Lock()
	defer o.updates.mu.Unlock()
	return !off && time.Since(src.KeptAt()) > indexKept && time.Since(o.updates.tried) > indexRetry
}

// indexProblem says why the marketplace's index could not be fetched. Without an error, the one
// kept here was used because the marketplace did not answer with a good one.
func indexProblem(err error) string {
	if errors.Is(err, integrations.ErrNotVerified) {
		return installNotVerified
	}
	return installUnreachable
}

// UpdateRun is the run going on or the last one, in the language of ctx.
func (o *nodeOps) UpdateRun(ctx context.Context) (client.UpdateRun, error) {
	u := &o.updates
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.run.State == client.UpdateDone && time.Since(u.finished) > runShown {
		u.run = client.UpdateRun{}
	}
	r := u.run
	// Never null, for the app, and never the lists the run still adds to.
	r.Done = append([]client.UpdateOffer{}, r.Done...)
	r.Failed = append([]client.UpdateFailed{}, r.Failed...)
	r.Broken = append([]string{}, r.Broken...)
	for i := range r.Failed {
		err := u.failed[r.Failed[i].Key]
		r.Failed[i].Message, r.Failed[i].Detail = i18n.Tc(ctx, installProblem(err)), err.Error()
	}
	if r.State == client.UpdateDone && u.problem != nil {
		r.Problem = i18n.Tc(ctx, installProblem(u.problem))
	}
	return r, nil
}

func (o *nodeOps) ForgetUpdateRun(context.Context) error {
	o.updates.mu.Lock()
	defer o.updates.mu.Unlock()
	if o.updates.run.State == client.UpdateDone {
		o.updates.run = client.UpdateRun{}
	}
	return nil
}

// UpdateIntegrations starts the run. It goes on when the window that asked for it closes.
func (o *nodeOps) UpdateIntegrations(ctx context.Context, key string) (client.UpdateRun, error) {
	if key != "" && !integrations.ValidKey(key) {
		return client.UpdateRun{}, client.Problemf(http.StatusBadRequest, "%q is not a known integration.", key)
	}
	u := &o.updates
	u.mu.Lock()
	if u.run.State == "" || u.run.State == client.UpdateDone {
		last := u.run
		u.run, u.problem = client.UpdateRun{State: client.UpdateRunning}, nil
		if key == "" || last.State == "" {
			u.failed = map[string]error{}
		} else {
			// Trying one again adds to what the run before it came to.
			u.run.Done, u.run.Failed, u.run.Broken = last.Done, last.Failed, last.Broken
		}
		go o.updateAll(i18n.WithLang(o.runCtx(ctx), i18n.From(ctx)), key)
	}
	u.mu.Unlock()
	return o.UpdateRun(ctx)
}

// updateAll updates every integration with a newer version, or only the one named, then tests the
// systems that use what changed.
func (o *nodeOps) updateAll(ctx context.Context, only string) {
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Integrations})
	defer job.End()

	u := &o.updates
	edit := func(f func(r *client.UpdateRun)) {
		u.mu.Lock()
		defer u.mu.Unlock()
		f(&u.run)
	}
	defer edit(func(r *client.UpdateRun) {
		r.State, r.At, r.Of, r.Name = client.UpdateDone, 0, 0, ""
		u.finished = time.Now()
	})
	src := marketSource(o.directory, o.getenv)
	fetch, cancel := context.WithTimeout(ctx, pressWait)
	ix, st, err := src.Index(fetch)
	cancel()
	if err == nil && st.Unreachable {
		// The releases are where the index is: each would only wait and fail the same way.
		err = integrations.ErrUnreachable
	}
	if err != nil {
		edit(func(*client.UpdateRun) {
			if u.failed[only] != nil {
				u.failed[only] = err // it stays among those that failed, to be tried again
				return
			}
			u.problem = err
		})
		return
	}
	edit(func(r *client.UpdateRun) {
		r.Failed = slices.DeleteFunc(slices.Clone(r.Failed), func(f client.UpdateFailed) bool { return f.Key == only })
		delete(u.failed, only)
	})
	installed, _ := installedByKey(o.directory)
	list, _ := updatesOn(ix, installed)
	if only != "" {
		list = slices.DeleteFunc(list, func(s integrations.Standing) bool { return s.Key != only })
	}
	slices.SortFunc(list, func(a, b integrations.Standing) int { return byName(a.Name, b.Name) })
	changed := map[string]bool{}
	for i, s := range list {
		if ctx.Err() != nil {
			return
		}
		job.Step(s.Name, "", i+1, len(list))
		edit(func(r *client.UpdateRun) { r.At, r.Of, r.Name = i+1, len(list), s.Name })
		one := client.UpdateOffer{Key: s.Key, Name: s.Name, From: s.Current, To: s.Offered}
		updated, err := o.updateOne(ctx, src, ix, s)
		edit(func(r *client.UpdateRun) {
			if err != nil {
				u.failed[s.Key] = err
				r.Failed = append(r.Failed, client.UpdateFailed{UpdateOffer: one})
				return
			}
			if updated {
				changed[s.Key] = true
				r.Done = append(r.Done, one)
			}
		})
	}
	if len(changed) > 0 {
		edit(func(r *client.UpdateRun) { r.State = client.UpdateTesting })
		job.Step("", "", 0, 0)
		broken := o.testUsing(ctx, changed)
		edit(func(r *client.UpdateRun) {
			r.Broken = append(slices.Clone(r.Broken), broken...)
			slices.Sort(r.Broken)
			r.Broken = slices.Compact(r.Broken)
		})
	}
}

// updateOne installs the update on offer for s, unless somebody changed the integration since the
// run began. It reports whether it did.
func (o *nodeOps) updateOne(ctx context.Context, src *integrations.Source, ix *marketplace.Index, s integrations.Standing) (bool, error) {
	o.installMu.Lock()
	defer o.installMu.Unlock()
	installed, _ := installedByKey(o.directory)
	if now := standing(ix, s.Key, installed, connector.Builtin()); !now.Updates() {
		return false, nil
	}
	_, err := integrations.InstallNewest(ctx, src, ix, integrations.Dir(o.directory), s.Key)
	return err == nil, err
}

// testUsing tests, once, each connected system whose integration is one of keys, and gives the
// names of those that did not pass.
func (o *nodeOps) testUsing(ctx context.Context, keys map[string]bool) []string {
	_, data, err := o.open()
	if err != nil {
		o.log.Warn("the systems could not be tested after an update", "error", err)
		return nil
	}
	var mu sync.Mutex
	var broken []string
	var wg sync.WaitGroup
	slots := make(chan struct{}, healthTests)
	for _, c := range data.Connections {
		if !keys[c.Connector] {
			continue
		}
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			tctx, cancel := context.WithTimeout(ctx, healthTestWait)
			defer cancel()
			r, err := o.TestConnection(tctx, name)
			if err != nil {
				o.log.Warn("a system could not be tested after an update", "system", name, "error", err)
				return
			}
			if !r.Works {
				mu.Lock()
				broken = append(broken, name)
				mu.Unlock()
			}
		}(c.Name)
	}
	wg.Wait()
	return broken
}
