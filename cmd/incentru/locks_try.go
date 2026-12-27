// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/locktrial"
)

// Days a trial looks back by default, and at most.
const (
	tryDays    = 30
	maxTryDays = 365
)

// lockSources are the locks in force, read source by source.
type lockSources struct {
	others locks.Locks // the machine's file, the environment and setup keys
	mine   locks.Locks // the user's own
}

func (o *nodeOps) lockSources() (lockSources, error) {
	path, required := lockFile(o.locksFile, o.getenv)
	machine, err := locks.LoadNamed(path, required)
	if err != nil {
		return lockSources{}, err
	}
	env, err := locks.FromEnv(o.getenv)
	if err != nil {
		return lockSources{}, err
	}
	key, err := locks.LoadAdded(o.directory)
	if err != nil {
		return lockSources{}, err
	}
	mine, err := locks.LoadUser(o.directory)
	if err != nil {
		return lockSources{}, err
	}
	return lockSources{others: machine.Merge(env).Merge(key), mine: mine}, nil
}

// tryLocks replays the AI calls recorded from since on against the locks in force with the
// user's own replaced by mine, and with every flow replaced by flows when it is not nil.
func (o *nodeOps) tryLocks(ctx context.Context, mine locks.Locks, flows *[]client.Flow, since time.Time) (locktrial.Result, error) {
	src, err := o.lockSources()
	if err != nil {
		return locktrial.Result{}, err
	}
	_, data, err := o.open()
	if err != nil {
		return locktrial.Result{}, err
	}
	proposed := data
	if flows != nil {
		if proposed, err = flowsFromEdit(data, *flows); err != nil {
			return locktrial.Result{}, err
		}
	}
	entries, err := activity.Read(o.directory, since)
	if err != nil {
		return locktrial.Result{}, err
	}
	return locktrial.Try(ctx, entries,
		locktrial.Rules{Locks: src.others.Merge(src.mine), Data: data},
		locktrial.Rules{Locks: src.others.Merge(mine), Data: proposed},
		func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}), nil
}

func trialTitles(ctx context.Context) map[string]string {
	t := map[string]string{locktrial.Flow: i18n.Tc(ctx, "Flows between systems")}
	for _, info := range lockInfos {
		t[info.name] = i18n.Tc(ctx, info.title)
	}
	return t
}

func (o *nodeOps) TryLocks(ctx context.Context, try client.TryRequest) (client.TrialView, error) {
	days := try.Days
	if days <= 0 {
		days = tryDays
	}
	days = min(days, maxTryDays)
	src, err := o.lockSources()
	if err != nil {
		return client.TrialView{}, err
	}
	mine := src.mine
	if try.Locks != nil {
		if mine, err = parseUserLocks(*try.Locks); err != nil {
			return client.TrialView{}, err
		}
	}
	r, err := o.tryLocks(ctx, mine, try.Flows, time.Now().AddDate(0, 0, -days))
	if err != nil {
		return client.TrialView{}, err
	}
	return client.TrialView{Titles: trialTitles(ctx), Result: r}, nil
}

func (o *nodeOps) LockTrial(ctx context.Context) (client.TrialView, error) {
	t, err := locks.LoadTrial(o.directory)
	if err != nil || t == nil {
		return client.TrialView{Titles: trialTitles(ctx), Result: locktrial.Result{
			Refused: []locktrial.Call{}, LetThrough: []locktrial.Call{}, ByLock: map[string]int{}, NotJudged: []locktrial.Gap{}}}, err
	}
	src, err := o.lockSources()
	if err != nil {
		return client.TrialView{}, err
	}
	r, err := o.tryLocks(ctx, src.mine.Merge(t.Locks), nil, t.Since)
	if err != nil {
		return client.TrialView{}, err
	}
	trying := userLocksView(t.Locks)
	return client.TrialView{Running: true, Since: t.Since, Trying: &trying, Titles: trialTitles(ctx), Result: r}, nil
}

func (o *nodeOps) StartLockTrial(ctx context.Context, mine client.UserLocks) (client.TrialView, error) {
	l, err := parseUserLocks(mine)
	if err != nil {
		return client.TrialView{}, err
	}
	if l.Empty() {
		return client.TrialView{}, client.Problemf(http.StatusBadRequest, "Choose at least one safety rule to try.")
	}
	if err := os.MkdirAll(o.directory, 0o700); err != nil {
		return client.TrialView{}, err
	}
	if err := locks.SaveTrial(o.directory, locks.Trial{Locks: l, Since: time.Now().UTC()}); err != nil {
		return client.TrialView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	return o.LockTrial(ctx)
}

func (o *nodeOps) EndLockTrial(ctx context.Context, turnOn bool) (client.LocksView, error) {
	t, err := locks.LoadTrial(o.directory)
	if err != nil {
		return client.LocksView{}, err
	}
	if t == nil {
		return client.LocksView{}, client.Problemf(http.StatusNotFound, "No safety rules are being tried.")
	}
	if turnOn {
		mine, err := locks.LoadUser(o.directory)
		if err != nil {
			return client.LocksView{}, err
		}
		if err := locks.SaveUser(o.directory, mine.Merge(t.Locks)); err != nil {
			return client.LocksView{}, client.Problemf(http.StatusBadRequest, "%v", err)
		}
	}
	if err := locks.DropTrial(o.directory); err != nil {
		return client.LocksView{}, err
	}
	return o.Locks(ctx)
}
