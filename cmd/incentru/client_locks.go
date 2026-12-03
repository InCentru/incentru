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
	"github.com/InCentru/incentru/internal/connector"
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
	{locks.ReadOnly, "Reads only", "AI tools can read your systems but never change them. Dry runs still work.",
		func(l locks.Locks) string { return on(l.ReadOnly) }, true},
	{locks.ApproveChanges, "Approve every change", "Every change an AI tool asks for waits until you approve it in this Client. Reads and dry runs run at once.",
		func(l locks.Locks) string { return on(l.ApproveChanges) }, true},
	{locks.Connectors, "Only these connectors", "incentru runs only the connectors listed.",
		func(l locks.Locks) string { return list(l.Connectors) }, true},
	{locks.PublicEgressOnly, "Public addresses only", "Actions reach public internet addresses only, never this machine's network.",
		func(l locks.Locks) string { return on(l.Egress.PublicOnly) }, true},
	{locks.EgressAllow, "Only these places", "Actions reach only these host names, *.suffix names, IPs and CIDRs.",
		func(l locks.Locks) string {
			if l.Egress.Allow == nil {
				return ""
			}
			return list(&l.Egress.Allow)
		}, true},
	{locks.NoSecretExposure, "Secrets never shown", "What a connection returns is always masked, even where it could hold a secret.",
		func(l locks.Locks) string { return on(l.NoSecretExposure) }, true},
	{locks.OrgKey, "Organisation key", "hold: this machine keeps the organisation's key but never passes it to another; never: it never holds it.",
		func(l locks.Locks) string { return l.OrgKey }, true},
	{locks.RunData, "Encrypted runs only", "sealed_only: workflow steps run here only when their data goes to the organisation encrypted, never in clear.",
		func(l locks.Locks) string { return l.RunData }, true},
	{locks.ApproveUpdates, "No automatic updates", "This machine refuses every update its organisation offers.",
		func(l locks.Locks) string { return on(l.ApproveUpdates) }, true},
	{locks.MaskingFloor, "Least that is hidden", "Masking is never looser than this, whatever What AI sees says.",
		func(l locks.Locks) string { return l.MaskingFloor }, false},
	{locks.NoReveal, "No real values in the Client", "Nothing is kept for AI sessions, and the Client shows no real values.",
		func(l locks.Locks) string { return on(l.NoReveal) }, false},
	{locks.PinnedVersion, "Pinned version", "incentru runs only this version and never updates to another.",
		func(l locks.Locks) string { return l.PinnedVersion }, false},
}

func (o *nodeOps) Locks(ctx context.Context) (client.LocksView, error) {
	// Each source is read on its own, so the view says who set what.
	path, required := lockFile(o.locksFile, o.getenv)
	machine, err := locks.Load(path, required)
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
	for _, d := range connector.Builtin().Declared() {
		v.Connectors = append(v.Connectors, d.GetKey())
	}
	slices.Sort(v.Connectors)
	for _, info := range lockInfos {
		lv := client.LockView{Name: info.name, Title: info.title, Effect: info.effect, Value: info.value(inForce),
			Sources: []string{}, Editable: info.user}
		var fixed []string
		if info.value(machine) != "" {
			lv.Sources = append(lv.Sources, "this machine")
			fixed = append(fixed, "set on this machine in "+path+"; only its administrator can change it")
		}
		if info.value(env) != "" {
			lv.Sources = append(lv.Sources, "the environment")
			fixed = append(fixed, "set by an INCENTRU_ environment variable of the process that runs incentru")
		}
		if info.value(key) != "" {
			lv.Sources = append(lv.Sources, "the setup key")
			fixed = append(fixed, "added by the setup key this machine joined its organisation with")
		}
		if info.value(mine) != "" {
			lv.Sources = append(lv.Sources, "you")
		}
		if len(fixed) > 0 {
			lv.Fixed = strings.ToUpper(fixed[0][:1]) + strings.Join(fixed, "; ")[1:] + "."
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
