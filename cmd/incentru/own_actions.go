// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/integrations"
)

// withOwnActions is reg with the actions the user added to integrations on this computer. A
// computer enrolled in an organisation uses none: what its integrations can do is the
// organisation's choice.
func withOwnActions(directory string, reg *connector.Registry, log *slog.Logger) *connector.Registry {
	if enrolled(directory) {
		return reg
	}
	reg, bad := extras.Apply(reg, directory)
	if log != nil {
		for _, p := range bad {
			log.Warn("an action you added is left out", "problem", p)
		}
	}
	return reg
}

// ownActionsNow changes when the added actions in use do.
func ownActionsNow(directory string) string {
	if enrolled(directory) {
		return ""
	}
	return extras.Store{Dir: directory}.Signature()
}

// refreshOwnActions puts added actions that were kept, changed or removed since the last call in
// use in registry.
func refreshOwnActions(directory, locksFile string, getenv func(string) string, registry *connector.Registry, log *slog.Logger) func() {
	last := ownActionsNow(directory)
	return func() {
		now := ownActionsNow(directory)
		if now == last {
			return
		}
		_, reg, err := nodeLocks(directory, locksFile, getenv)
		if err != nil {
			log.Warn("the actions added to integrations cannot be read again", "error", err)
			return
		}
		registry.Replace(reg)
		last = now
	}
}

// forgetMissing drops what AI tools said they needed of a connection that is gone.
func forgetMissing(directory, connection string) error {
	return extras.MissingStore{Dir: directory}.Remove(func(conn, _ string) bool { return conn == connection })
}

// setupAction is an action added to an integration, as a setup file carries it.
type setupAction struct {
	Integration string `json:"integration"`
	Key         string `json:"key"`
	// Action is the action as it was written.
	Action []byte `json:"action"`
}

// setupActions are the actions added to the integrations in used.
func setupActions(directory string, used map[string]bool) []setupAction {
	var out []setupAction
	list, _ := extras.Store{Dir: directory}.List()
	for _, e := range list {
		if used[e.Integration] {
			out = append(out, setupAction{e.Integration, e.Key, e.Raw})
		}
	}
	return out
}

// importActions keeps the actions of a setup file that are not here yet and gives the titles of
// those added, of those already here and of those that can't be used here. With preview it keeps
// nothing.
func importActions(directory string, list []setupAction, needed map[string]bool, preview bool) (added, kept, left []string) {
	added, kept, left = []string{}, []string{}, []string{}
	store := extras.Store{Dir: directory}
	for _, x := range list {
		if !needed[x.Integration] {
			continue
		}
		a, err := contract.ParseAction(x.Action)
		if err != nil {
			left = append(left, x.Key+" ("+x.Integration+")")
			continue
		}
		name := a.Title + " (" + x.Integration + ")"
		if _, err := store.Get(x.Integration, x.Key); err == nil {
			kept = append(kept, name)
		} else if !errors.Is(err, extras.ErrNone) || enrolled(directory) || !preview && store.Save(x.Integration, x.Key, x.Action) != nil {
			left = append(left, name)
		} else {
			added = append(added, name)
		}
	}
	return added, kept, left
}

// listOwnActions prints the actions the user added to integrations, and those left out with why.
func listOwnActions(directory string, stdout, stderr io.Writer) {
	list, _ := extras.Store{Dir: directory}.List()
	reg, bad := extras.Apply(knownConnectors(directory, nil), directory)
	if len(list) == 0 && len(bad) == 0 {
		return
	}
	if enrolled(directory) {
		fmt.Fprintf(stdout, "\nThe %d actions you added aren't used: this computer belongs to an organisation.\n", len(list))
		return
	}
	fmt.Fprintf(stdout, "\nActions you added, not checked by incentru:\n%-24s %-24s %-8s %s\n", "INTEGRATION", "ACTION", "KIND", "TITLE")
	for _, e := range list {
		m := reg.Module(e.Integration)
		if m == nil || m.Actions[e.Name()] == nil {
			continue
		}
		kind := "changes"
		if e.Action.ReadOnly {
			kind = "reads"
		}
		title := e.Action.Title
		if connector.Same(m, e.Key, e.Action) != "" {
			title += " (the integration can do this itself now)"
		}
		fmt.Fprintf(stdout, "%-24s %-24s %-8s %s\n", e.Integration, e.Key, kind, title)
	}
	for _, p := range bad {
		fmt.Fprintf(stderr, "left out: %v\n", p)
	}
}

func integrationsRemoveAction(directory, integration, key string, stdout, stderr io.Writer) int {
	key = strings.TrimPrefix(key, contract.OwnPrefix)
	if !integrations.ValidKey(integration) || !connector.OwnKey(key) {
		return complain(stderr, 2, "usage: incentru integrations remove-action <integration> <action>")
	}
	switch err := (extras.Store{Dir: directory}).Remove(integration, key); {
	case errors.Is(err, extras.ErrNone):
		return complain(stderr, 1, "no action %s was added to %s: see incentru integrations list", key, integration)
	case err != nil:
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "Removed the action %s from %s.\n", key, integration)
	return 0
}
