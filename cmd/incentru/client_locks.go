// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/locks"
)

// lockInfo is how the Client shows one lock: its name, its title and effect in plain words, its
// value in a set of locks ("" when off), and whether a user may add it for themselves.
type lockInfo struct {
	name, title, effect string
	value               func(locks.Locks) string
	user                bool
}

func on(b bool) string {
	if b {
		return "on"
	}
	return ""
}

func list(l *[]string) string {
	switch {
	case l == nil:
		return ""
	case len(*l) == 0:
		return "none"
	}
	return strings.Join(*l, ", ")
}

var lockInfos = []lockInfo{
	{locks.ReadOnly, i18n.T(i18n.English, "Reads only"), i18n.T(i18n.English, "AI tools can read your systems but never change them. Dry runs still work."),
		func(l locks.Locks) string { return on(l.ReadOnly) }, true},
	{locks.ApproveChanges, i18n.T(i18n.English, "Approve every change"), i18n.T(i18n.English, "Every change an AI tool asks for waits until you approve it in this Client. Reads and dry runs run at once."),
		func(l locks.Locks) string { return on(l.ApproveChanges) }, true},
	{locks.Connectors, i18n.T(i18n.English, "Only these integrations"), i18n.T(i18n.English, "incentru runs only the integrations listed."),
		func(l locks.Locks) string { return list(l.Connectors) }, true},
	{locks.PublicEgressOnly, i18n.T(i18n.English, "Public addresses only"), i18n.T(i18n.English, "Actions reach public internet addresses only, never this machine's network."),
		func(l locks.Locks) string { return on(l.Egress.PublicOnly) }, true},
	{locks.EgressAllow, i18n.T(i18n.English, "Only these places"), i18n.T(i18n.English, "Actions reach only these host names, *.suffix names, IPs and CIDRs."),
		func(l locks.Locks) string {
			if l.Egress.Allow == nil {
				return ""
			}
			return list(&l.Egress.Allow)
		}, true},
	{locks.NoSecretExposure, i18n.T(i18n.English, "Secrets never shown"), i18n.T(i18n.English, "What a system returns is always hidden from the AI, even where it could hold a secret."),
		func(l locks.Locks) string { return on(l.NoSecretExposure) }, true},
	{locks.OrgKey, i18n.T(i18n.English, "Organisation key"), i18n.T(i18n.English, "This computer either keeps the organisation's key and never passes it to another computer, or never holds it."),
		func(l locks.Locks) string { return l.OrgKey }, true},
	{locks.RunData, i18n.T(i18n.English, "Encrypted runs only"), i18n.T(i18n.English, "Workflow steps run here only when their data goes to the organisation encrypted, never as plain text."),
		func(l locks.Locks) string { return l.RunData }, true},
	{locks.ApproveUpdates, i18n.T(i18n.English, "No automatic updates"), i18n.T(i18n.English, "This machine refuses every update its organisation offers."),
		func(l locks.Locks) string { return on(l.ApproveUpdates) }, true},
	{locks.MaskingFloor, i18n.T(i18n.English, "Least that is hidden"), i18n.T(i18n.English, "What the AI can see is never wider than this, whatever Privacy says."),
		func(l locks.Locks) string { return l.MaskingFloor }, false},
	{locks.NoReveal, i18n.T(i18n.English, "No real values in the Client"), i18n.T(i18n.English, "Nothing is kept for AI sessions, and the Client shows no real values."),
		func(l locks.Locks) string { return on(l.NoReveal) }, false},
	{locks.PinnedVersion, i18n.T(i18n.English, "Pinned version"), i18n.T(i18n.English, "incentru runs only this version and never updates to another."),
		func(l locks.Locks) string { return l.PinnedVersion }, false},
}

func (o *nodeOps) Locks(ctx context.Context) (client.LocksView, error) {
	// Each source is read on its own, so the view says who set what.
	path, required := lockFile(o.locksFile, o.getenv)
	machine, err := locks.LoadNamed(path, required)
	if err != nil {
		return client.LocksView{}, err
	}
	env, err := locks.FromEnv(o.getenv)
	if err != nil {
		return client.LocksView{}, err
	}
	key, err := locks.LoadAdded(o.directory)
	if err != nil {
		return client.LocksView{}, err
	}
	mine, err := locks.LoadUser(o.directory)
	if err != nil {
		return client.LocksView{}, err
	}
	inForce := machine.Merge(env).Merge(key).Merge(mine)
	v := client.LocksView{MachineFile: path, UserFile: filepath.Join(o.directory, locks.UserFile),
		Mine: userLocksView(mine), Connectors: []string{}}
	for _, d := range knownConnectors(o.directory, nil).Declared() {
		v.Connectors = append(v.Connectors, d.GetKey())
	}
	slices.Sort(v.Connectors)
	for _, info := range lockInfos {
		lv := client.LockView{Name: info.name, Title: i18n.Tc(ctx, info.title), Effect: i18n.Tc(ctx, info.effect), Value: info.value(inForce),
			Sources: []string{}, Editable: info.user}
		var fixed []string
		if info.value(machine) != "" {
			lv.Sources = append(lv.Sources, i18n.Tc(ctx, "this computer"))
			fixed = append(fixed, i18n.Tc(ctx, "set on this computer in %s; only its administrator can change it", path))
		}
		if info.value(env) != "" {
			lv.Sources = append(lv.Sources, i18n.Tc(ctx, "the environment"))
			fixed = append(fixed, i18n.Tc(ctx, "set by an INCENTRU_ environment variable of the program that runs incentru"))
		}
		if info.value(key) != "" {
			lv.Sources = append(lv.Sources, i18n.Tc(ctx, "the setup key"))
			fixed = append(fixed, i18n.Tc(ctx, "added by the setup key this computer joined its organisation with"))
		}
		if info.value(mine) != "" {
			lv.Sources = append(lv.Sources, i18n.Tc(ctx, "you"))
		}
		if len(fixed) > 0 {
			text := []rune(strings.Join(fixed, "; "))
			lv.Fixed = strings.ToUpper(string(text[:1])) + string(text[1:]) + "."
		}
		v.Locks = append(v.Locks, lv)
	}
	return v, nil
}

func userLocksView(l locks.Locks) client.UserLocks {
	u := client.UserLocks{ReadOnly: l.ReadOnly, NoSecretExposure: l.NoSecretExposure, ApproveUpdates: l.ApproveUpdates,
		ApproveChanges: l.ApproveChanges, PublicEgressOnly: l.Egress.PublicOnly, OrgKey: l.OrgKey, Connectors: l.Connectors, RunData: l.RunData}
	if l.Egress.Allow != nil {
		allow := slices.Clone(l.Egress.Allow)
		u.EgressAllow = &allow
	}
	return u
}

func (o *nodeOps) SetLocks(ctx context.Context, mine client.UserLocks) (client.LocksView, error) {
	parsed, err := parseUserLocks(mine)
	if err != nil {
		return client.LocksView{}, err
	}
	if err := os.MkdirAll(o.directory, 0o700); err != nil {
		return client.LocksView{}, err
	}
	if err := locks.SaveUser(o.directory, parsed); err != nil {
		return client.LocksView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	return o.Locks(ctx)
}

// parseUserLocks makes the locks the Client's form asks for. They are read like any lock file:
// through Parse, which checks every value.
func parseUserLocks(mine client.UserLocks) (locks.Locks, error) {
	l := locks.Locks{ReadOnly: mine.ReadOnly, NoSecretExposure: mine.NoSecretExposure, ApproveUpdates: mine.ApproveUpdates,
		ApproveChanges: mine.ApproveChanges, OrgKey: mine.OrgKey, Connectors: mine.Connectors, RunData: mine.RunData}
	l.Egress.PublicOnly = mine.PublicEgressOnly
	if mine.EgressAllow != nil {
		l.Egress.Allow = *mine.EgressAllow
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return locks.Locks{}, err
	}
	parsed, err := locks.Parse(raw)
	if err == nil {
		err = parsed.ForUser()
	}
	if err != nil {
		return locks.Locks{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	return parsed, nil
}
