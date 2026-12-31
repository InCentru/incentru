// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

const (
	// readAgainFor is how long the changed systems may take to be read again, and readAgainWait how
	// long to wait for another reading of the lists to end.
	readAgainFor  = 10 * time.Minute
	readAgainWait = 2 * time.Second
)

// changedAt is when a task here last made a system agree with another, by the connection's id.
var changedAt sync.Map

// readingAgain says the list of the connection, read at read, is from before such a change and that
// it is still being read again.
func readingAgain(conn string, read time.Time) bool {
	at, _ := changedAt.Load(conn)
	t, ok := at.(time.Time)
	return ok && read.Before(t) && time.Since(t) < readAgainFor
}

// comparing gives the engine what it needs to make systems agree: the answers of people about what
// is the same, a way to ask a system for one thing, and to read the systems again once they changed.
func comparing(cfg *tasks.Config, store *index.Store, directory, locksFile string, getenv func(string) string, log *slog.Logger) {
	cfg.Pairs = store.Pairs
	cfg.Scheduled = scheduledTasks(directory, locksFile)
	cfg.Again = func(ctx context.Context, conn string, thing index.Side) (index.Side, error) {
		r, err := newRefresher(directory, locksFile, getenv, log)
		if err != nil {
			return thing, err
		}
		// A system's schema is read with its lists: here it would only take time.
		r.Read = indexRead(directory, locksFile, getenv, func(*contract.Index) time.Duration { return -1 })
		conns, err := r.Conns()
		if err != nil {
			return thing, err
		}
		i := slices.IndexFunc(conns, func(c index.Conn) bool { return c.ID == conn })
		if i < 0 || conns[i].Off {
			return thing, index.ErrNoFind
		}
		return r.Again(ctx, conns[i], thing)
	}
	ended := cfg.Ended
	cfg.Ended = func(r *tasks.Run, undone bool, app string) {
		if ended != nil {
			ended(r, undone, app)
		}
		if systems := r.Plan.MadeToMatch(); len(systems) > 0 {
			for _, c := range systems {
				changedAt.Store(c.ID, time.Now())
			}
			go readAgain(directory, locksFile, getenv, log, systems)
		}
	}
}

// scheduledTasks gives the tasks of the routines that are on and run at set times.
func scheduledTasks(directory, locksFile string) func() ([]tasks.Scheduled, error) {
	return func() ([]tasks.Scheduled, error) {
		kept := routines.New(routines.Config{State: directory, Files: routineFiles(directory, locksFile)})
		all, err := kept.List()
		if err != nil {
			return nil, err
		}
		var out []tasks.Scheduled
		for _, r := range all {
			if !r.On || r.When.Schedule == nil {
				continue
			}
			next := r.Next
			if next.IsZero() {
				next = routines.Next(*r.When.Schedule, time.Now())
			}
			runs, since := kept.TaskRuns(r.ID)
			for _, do := range r.Do {
				if do.Task != nil {
					out = append(out, tasks.Scheduled{Name: r.Name, Task: do.Task.ID, Next: next.Local(), Runs: runs, Since: since})
				}
			}
		}
		return out, nil
	}
}

// readAgain reads the lists of the systems again, so that the pages show what a task changed there.
func readAgain(directory, locksFile string, getenv func(string) string, log *slog.Logger, systems []local.Connection) {
	ctx, cancel := context.WithTimeout(context.Background(), readAgainFor)
	defer cancel()
	r, err := newRefresher(directory, locksFile, getenv, log)
	if err != nil {
		log.Debug("the changed systems are not read again", "error", err)
		return
	}
	for _, c := range systems {
		for {
			if err = r.Refresh(ctx, c.Name); !errors.Is(err, index.ErrBusy) {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(readAgainWait):
			}
		}
		if err != nil {
			changedAt.Delete(c.ID) // nothing is on its way
			log.Debug("a changed system could not be read again", "connection", c.Name, "error", err)
		}
	}
}
