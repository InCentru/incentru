// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"runtime"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// routineFiles are the folders of routines written as files: routines.d in the state folder,
// and on Linux and macOS routines.d next to the locks file.
func routineFiles(directory, locksFile string) []string {
	return filesDirs(directory, locksFile, routines.FilesDir)
}

// ownTasks is where the tasks people made are kept: those made in the app in the state folder,
// and those written as files in tasks.d, there and next to the locks file.
func ownTasks(directory, locksFile string) *tasks.OwnStore {
	return tasks.NewOwnStore(directory, filesDirs(directory, locksFile, tasks.FilesDir))
}

func filesDirs(directory, locksFile, name string) []string {
	out := []string{filepath.Join(directory, name)}
	if runtime.GOOS != "windows" && locksFile != "" {
		out = append(out, filepath.Join(filepath.Dir(locksFile), name))
	}
	return out
}

// serveRoutines runs the routines on a server, one incentru at a time, with te running their tasks.
// A server has no screen to notify on. Without a local key it waits until there is one, which
// turning a routine on makes, and then runs them with a task engine that has it too.
func serveRoutines(ctx context.Context, directory, locksFile string, getenv func(string) string, log *slog.Logger, te *tasks.Engine) {
	var err error
	if !hasLocalKey(directory) {
		for !hasLocalKey(directory) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
		if te, err = newTaskEngine(directory, locksFile, getenv, log, nil, nil, nil, nil); err != nil {
			log.Warn("routines cannot run here", "error", err)
			return
		}
	}
	r, err := newRoutineEngine(directory, locksFile, getenv, log, te, nil, true)
	if err != nil {
		log.Warn("routines cannot run here", "error", err)
		return
	}
	r.Loop(ctx)
}

// newRoutineEngine is the engine that runs routines on this machine, with te running their
// tasks. notify, when set, shows the person a notification. Without a local key routines are
// listed but do not run. server says it is a server's service, which has no app of its own to open.
func newRoutineEngine(directory, locksFile string, getenv func(string) string, log *slog.Logger, te *tasks.Engine,
	notify func(routines.Notice), server bool) (*routines.Engine, error) {
	cfg, err := routineConfig(directory, locksFile, getenv, log, te, notify, server)
	if err != nil {
		return nil, err
	}
	e := routines.New(cfg)
	te.OnEnded(e.Kick) // a routine can wait for its task's result
	return e, nil
}

func routineConfig(directory, locksFile string, getenv func(string) string, log *slog.Logger, te *tasks.Engine,
	notify func(routines.Notice), server bool) (routines.Config, error) {
	store, err := local.Open(directory)
	if err != nil {
		return routines.Config{}, err
	}
	settings := func() local.Settings {
		data, err := store.Load()
		if err != nil {
			return local.Settings{}
		}
		return data.Settings
	}
	cfg := routines.Config{
		State: directory,
		Files: routineFiles(directory, locksFile),
		Tasks: te,
		Rules: rules.NewSource(directory),
		AskAlways: func() bool {
			inForce, _, err := nodeLocks(directory, locksFile, getenv)
			return err != nil || inForce.ApproveChanges
		},
		NoReveal: func() bool {
			inForce, _, err := nodeLocks(directory, locksFile, getenv)
			return err != nil || inForce.NoReveal
		},
		Clients: func() []local.Customer {
			data, err := store.Load()
			if err != nil {
				return nil
			}
			return data.SortedClients()
		},
		OwnWords: func() []copies.Word {
			data, err := store.Load()
			if err != nil {
				return nil
			}
			return copies.OwnWords(data)
		},
		Test: func(ctx context.Context, conn string) (routines.TestResult, error) {
			return testForCheckUp(ctx, directory, locksFile, getenv, log, conn)
		},
		Notify: notify,
		Reach:  func() local.Reach { return settings().Reaching() },
		Link: func(route string) string {
			if server {
				return applink.ForRoute("server") // the app opens it on the person's computer
			}
			return client.OutsideLink(directory, settings().ClientHost, route)
		},
		Activity: func(e activity.Entry) {
			if err := (&activity.Recorder{Dir: directory}).Record(e); err != nil {
				log.Warn("the activity log cannot be written", "error", err)
			}
		},
		Lang: func() string {
			if l := settings().Language; l != "" {
				return l
			}
			return i18n.System()
		},
		Log: log,
	}
	if store.HasKey() {
		env, err := store.Key()
		if err != nil {
			return cfg, err
		}
		cfg.Env = env
		idx := index.NewStore(directory, env)
		cfg.Index = func() *index.Store { return idx }
		cfg.Mask = routines.StandIns(idx, cfg.OwnWords)
		if cfg.Approvals, err = approval.New(directory, env, nil); err != nil {
			return cfg, err
		}
	}
	cfg.Visible = func(conn, path string, number bool) bool {
		data, err := store.Load()
		if err != nil {
			return false
		}
		s, err := maskingHere(directory, locksFile, getenv, data)
		return err == nil && s.PathVisible(path, conn, number)
	}
	return cfg, nil
}
