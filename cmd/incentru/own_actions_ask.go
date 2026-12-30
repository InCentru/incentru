// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/mcp"
)

// addActions lets AI tools ask the user for an action on this computer. What they say was missing
// is sealed with the store's key, and kept without its words when the owner keeps no values.
func addActions(directory string, store *local.Store, inForce locks.Locks, log *slog.Logger) *mcp.AddActions {
	missing := extras.MissingStore{Dir: directory}
	if !inForce.NoReveal {
		missing.Key, _ = store.Key()
	}
	return &mcp.AddActions{
		Store: extras.Store{Dir: directory},
		Note: func(conn, tool string, said extras.Said) {
			if err := missing.Record(conn, tool, said); err != nil {
				log.Warn("what an AI tool was missing could not be saved", "error", err)
			}
		},
		Met: func(conn, need string) {
			if err := missing.Met(conn, need); err != nil {
				log.Warn("what an AI tool was missing could not be dropped", "error", err)
			}
		},
		Refused: func(lock, what string) {
			locks.NewRecorder(directory, log).Record(locks.Refusal{Lock: lock, What: what})
		},
	}
}

// draftFor is the action that change c asks to add, checked against what this computer has and
// allows now, or nil when c asks for something else. An error leaves the change waiting.
func (o *nodeOps) draftFor(ctx context.Context, c approval.Change, inForce locks.Locks) (*extras.Draft, error) {
	if c.Tool != mcp.ToolAddAction || c.State != approval.Pending {
		return nil, nil
	}
	if err := o.mayAdd(ctx); err != nil {
		return nil, err
	}
	var d extras.Draft
	if err := json.Unmarshal([]byte(c.Input), &d); err != nil {
		return nil, client.Problemf(http.StatusConflict, "This action can't be read. Decline it and ask your AI tool to send it again.")
	}
	if _, err := o.allowDraft(ctx, d, inForce); err != nil {
		return nil, err
	}
	return &d, nil
}

// mayAdd says why the person in ctx can't add an action to this computer.
func (o *nodeOps) mayAdd(ctx context.Context) error {
	if enrolled(o.directory) {
		return client.Problemf(http.StatusForbidden, "Your organisation manages this computer, so actions can't be added here.")
	}
	if !o.manages(ctx) {
		return client.Problemf(http.StatusForbidden, "Only somebody who manages this computer can add an action.")
	}
	return nil
}

// allowDraft checks an action that is to be kept or tried against what this computer has and
// allows now.
func (o *nodeOps) allowDraft(ctx context.Context, d extras.Draft, inForce locks.Locks) (*contract.Action, error) {
	if err := o.mayAdd(ctx); err != nil {
		return nil, err
	}
	what := "adding the action " + contract.OwnPrefix + d.Key + " to " + d.Integration
	refused := func(lock string) {
		locks.NewRecorder(o.directory, o.log).Record(locks.Refusal{Lock: lock, What: what})
	}
	if inForce.Connectors != nil && !slices.Contains(*inForce.Connectors, d.Integration) {
		refused(locks.Connectors)
		return nil, client.Problemf(http.StatusForbidden, "The owner of this computer doesn't allow this integration.")
	}
	registry, err := nodeRegistry(o.directory, inForce, nil)
	if err != nil {
		return nil, err
	}
	a, err := d.Check(registry)
	if err != nil {
		return nil, client.Problemf(http.StatusConflict, "This action can't be added: %s", err.Error())
	}
	if !a.ReadOnly && inForce.ReadOnly {
		refused(locks.ReadOnly)
		return nil, client.Problemf(http.StatusForbidden, "The owner of this computer allows only reads, and this action changes something.")
	}
	return a, nil
}

// keepDraft keeps the action the person said yes to. The approval is then used up, so the AI tool
// needs no second call; when the action can't be saved, the AI tool's next call tries again.
func (o *nodeOps) keepDraft(st *approval.Store, c approval.Change, d *extras.Draft) (approval.Change, error) {
	if err := (extras.Store{Dir: o.directory}).Save(d.Integration, d.Key, d.Action); err != nil {
		o.log.Warn("an approved action could not be kept", "error", err)
		return c, client.Problemf(http.StatusInternalServerError, "The action could not be saved on this computer: %s", err.Error())
	}
	if store, data, err := o.open(); err == nil && store.HasKey() {
		if i := data.Find(d.Connection); i >= 0 {
			key, _ := store.Key()
			if err := (extras.MissingStore{Dir: o.directory, Key: key}).Met(data.Connections[i].ID, c.Why); err != nil {
				o.log.Warn("what an AI tool was missing could not be dropped", "error", err)
			}
		}
	}
	used, err := st.Use(c.Session, c.ID)
	if err != nil {
		o.log.Warn("the approval of an added action stays open", "error", err)
		return c, nil
	}
	return used, nil
}
