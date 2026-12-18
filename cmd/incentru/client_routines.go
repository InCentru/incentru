// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/routines"
)

// routineEngine is the Client's routine engine, made on first use with the Client's task
// engine. notify is how it tells the person; it is set once the Client starts its loop.
func (o *nodeOps) routineEngine() (*routines.Engine, error) {
	o.tasksMu.Lock()
	r := o.routines
	o.tasksMu.Unlock()
	if r != nil {
		return r, nil
	}
	te, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	r, err = newRoutineEngine(o.directory, o.locksFile, o.getenv, o.log, te, func(n routines.Notice) {
		o.tasksMu.Lock()
		notify := o.notify
		o.tasksMu.Unlock()
		if notify != nil {
			if err := notify(client.Notice{ID: n.ID, Title: n.Title, Body: n.Body, Route: "tasks"}); err != nil {
				o.log.Warn("the desktop notification could not be shown", "error", err)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	o.tasksMu.Lock()
	defer o.tasksMu.Unlock()
	if o.routines == nil {
		o.routines = r
	}
	return o.routines, nil
}

// runRoutines runs the routines while the Client runs, telling the person with notify.
func (o *nodeOps) runRoutines(ctx context.Context, notify func(client.Notice) error) {
	o.tasksMu.Lock()
	o.notify = notify
	o.tasksMu.Unlock()
	e, err := o.routineEngine()
	if err != nil {
		o.log.Warn("routines cannot run here", "error", err)
		return
	}
	e.Loop(ctx)
}

// kickRoutines makes the routines look again soon, such as after a change they asked for
// was decided.
func (o *nodeOps) kickRoutines() {
	o.tasksMu.Lock()
	r := o.routines
	o.tasksMu.Unlock()
	if r != nil {
		r.Kick()
	}
}
