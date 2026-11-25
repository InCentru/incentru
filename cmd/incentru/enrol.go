// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/InCentru/incentru/internal/enroll"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/setupkey"
)

// enrolInput is what enrolNode needs to enrol a node with a setup key.
type enrolInput struct {
	directory string
	keyText   string // the setup key
	name      string // the node's name; INCENTRU_AGENT_NAME or the hostname when empty
	getenv    func(string) string
	store     *identity.Store
	state     identity.State // the identity kept so far, if any
	info      *agentv2.AgentInfo
	inForce   locks.Locks
	log       *slog.Logger
	// report is told about each attempt that will be retried; nil logs a warning.
	report func(attempt int, problem error, retryIn time.Duration)
}

// enrolNode enrols the node with the control plane the setup key names. It returns the enrolled
// state and the locks in force with those the setup key and the control plane add.
//
// The order of the saves keeps a crash safe: the administrators' pin and the setup key's locks
// first, then the new identity, then the control plane's locks, and the enrolled state last.
func enrolNode(ctx context.Context, in enrolInput) (identity.State, locks.Locks, error) {
	log, state, inForce, store, info, directory := in.log, in.state, in.inForce, in.store, in.info, in.directory
	report := in.report
	if report == nil {
		report = func(attempt int, problem error, retryIn time.Duration) {
			log.Warn("enrolment will be retried", "attempt", attempt, "problem", problem, "retry_in", retryIn.Round(time.Second))
		}
	}
	key, err := setupkey.Parse(in.keyText)
	if err != nil {
		return state, inForce, err
	}
	// The setup key's pin is kept before enrolling, replacing any older trust state (it
	// belonged to an identity this node no longer has).
	if err := roster.Save(directory, roster.File{Pin: key.Admins}); err != nil {
		return state, inForce, fmt.Errorf("the administrators' pin cannot be kept: %v", err)
	}
	if key.Admins != "" {
		log.Info("the setup key pins the administrators' keys", "code", roster.Code(key.Admins))
	} else {
		log.Warn("the setup key pins no administrators' keys: this node will encrypt for no member device " +
			"until its owner runs `incentru trust <fingerprint>`")
	}
	if !key.Locks.Empty() { // kept before enrolling, so no later start runs without them
		if err := locks.SaveAdded(directory, key.Locks); err != nil {
			return state, inForce, fmt.Errorf("the setup key's locks cannot be kept: %v", err)
		}
		inForce = inForce.Merge(key.Locks)
		log.Info("the setup key adds locks", "locks", key.Locks.Summary())
	}
	if state.URL != key.URL { // nothing saved yet, or saved for another control plane
		agentName := in.name
		if agentName == "" {
			agentName = in.getenv("INCENTRU_AGENT_NAME")
		}
		if agentName == "" {
			agentName = info.GetHostname()
		}
		if state, err = identity.New(key.URL, agentName); err != nil {
			return state, inForce, err
		}
		if err := store.Save(state); err != nil {
			return state, inForce, err
		}
	}
	log.Info("enrolling", "control_plane", key.URL, "name", state.Name)
	var lockNames []string
	state, lockNames, err = enroll.Do(ctx, key, state, info, enroll.Options{Report: report})
	if err != nil {
		return state, inForce, err
	}
	// Kept before the state: a crash in between leaves the node unenrolled, and it enrols
	// again with the same request, so these locks are never lost.
	added, unknown := locks.FromNames(lockNames)
	for _, n := range unknown {
		log.Warn("the control plane names a lock this agent does not know; it is ignored", "lock", n)
	}
	if !added.Empty() {
		if err := locks.SaveAdded(directory, added); err != nil {
			return state, inForce, fmt.Errorf("the control plane's locks cannot be kept: %v", err)
		}
		inForce = inForce.Merge(added)
		log.Info("the control plane adds locks", "locks", added.Summary())
	}
	if err := store.Save(state); err != nil {
		return state, inForce, err
	}
	log.Info("enrolled", "agent_id", state.AgentID, "org_id", state.OrgID)
	return state, inForce, nil
}
