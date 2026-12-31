// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// withActions gives a registry with an action that is not kept beside the others, for a trial of it.
// Nil leaves the registry as it is.
type withActions func(*connector.Registry) (*connector.Registry, error)

func (w withActions) apply(reg *connector.Registry) (*connector.Registry, error) {
	if w == nil {
		return reg, nil
	}
	return w(reg)
}

// taskRunner runs a task's calls on this machine through an agent built as `incentru mcp`
// builds one, under the owner's locks as they are now: it builds the agent again when it is
// more than half a minute old, or when an action was added to an integration or removed since.
type taskRunner struct {
	directory, locksFile string
	getenv               func(string) string
	log                  *slog.Logger
	with                 withActions

	mu      sync.Mutex
	a       *agent.Agent
	inForce locks.Locks
	built   time.Time
	own     string // the added actions the agent was built with
}

func (r *taskRunner) agent() (*agent.Agent, locks.Locks, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	own := ownActionsNow(r.directory)
	if r.a != nil && own == r.own && time.Since(r.built) < 30*time.Second {
		return r.a, r.inForce, nil
	}
	store, err := local.Open(r.directory)
	if err != nil {
		return nil, locks.Locks{}, err
	}
	data, err := store.Load()
	if err != nil {
		return nil, locks.Locks{}, err
	}
	inForce, registry, err := nodeLocks(r.directory, r.locksFile, r.getenv)
	if err != nil {
		return nil, locks.Locks{}, err
	}
	if registry, err = r.with.apply(registry); err != nil {
		return nil, locks.Locks{}, err
	}
	cfg := agent.Config{
		Registry: registry, Log: r.log, Locks: inForce, Recorder: locks.NewRecorder(r.directory, quietLog()),
		Secrets:    agent.LocalSecrets(r.getenv, r.getenv("INCENTRU_SECRETS_DIR")),
		LocalStore: store, Masking: data.Settings.Masking.Proto(), FieldClassesDir: r.directory,
		Changed: noteIndexChange(r.directory, r.log), Rules: rules.NewSource(r.directory),
	}
	if store.HasKey() {
		if cfg.Local, err = store.Key(); err != nil {
			return nil, locks.Locks{}, err
		}
	}
	a := agent.New(cfg)
	declareFieldClasses(a, data)
	connector.SetRefusalHook(a.RecordRefusal)
	r.a, r.inForce, r.built, r.own = a, inForce, time.Now(), own
	return a, inForce, nil
}

func (r *taskRunner) run(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	result, detail, _ := r.runParts(ctx, t, nil)
	return result, detail
}

func (r *taskRunner) runParts(ctx context.Context, t *agentv2.Task, each func(part []byte) error) (*agentv2.Result, string, bool) {
	a, _, err := r.agent()
	if err != nil {
		return cannotRun(err), "", false
	}
	return a.RunLocalParts(ctx, t, each)
}

// cannotRun is the answer when the machine cannot be read, so nothing was run.
func cannotRun(err error) *agentv2.Result {
	return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{NoSideEffects: true, Error: &agentv2.TaskError{
		Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: err.Error()}}}}
}

// changesSince gives the changes in the activity log from since on. all says the log still goes
// back that far.
func changesSince(directory string, since time.Time) (made []activity.Entry, all bool) {
	entries, err := activity.Read(directory, time.Time{})
	if err != nil {
		return nil, false
	}
	_, err = os.Stat(filepath.Join(directory, activity.File+".1"))
	all = errors.Is(err, fs.ErrNotExist) || len(entries) > 0 && entries[0].Time.Before(since)
	for _, x := range entries {
		if x.Change && !x.Time.Before(since) {
			made = append(made, x)
		}
	}
	return made, all
}

// newTaskEngine is the engine that runs tasks on this machine for the Client, `incentru up` and
// `incentru tasks`. Without a local key nothing is indexed and runs are not kept, so a run
// cannot be scheduled. made, when set, keeps the passwords runs make, for the person to see once.
// cache, when set, is the index the caller has open already. with, when set, adds the action the
// engine is there to try.
func newTaskEngine(directory, locksFile string, getenv func(string) string, log *slog.Logger, finished func(*tasks.Run), made *tasks.MadePasswords, cache *index.Cache, with withActions) (*tasks.Engine, error) {
	store, err := local.Open(directory)
	if err != nil {
		return nil, err
	}
	runner := &taskRunner{directory: directory, locksFile: locksFile, getenv: getenv, log: log, with: with}
	inRules := rules.NewSource(directory)
	cfg := tasks.Config{
		Conns:    func() ([]tasks.Conn, error) { return taskConns(store, directory, locksFile, getenv, with) },
		Run:      runner.run,
		RunParts: runner.runParts,
		Activity: func(e activity.Entry) {
			if err := (&activity.Recorder{Dir: directory}).Record(e); err != nil {
				log.Warn("the activity log cannot be written", "error", err)
			}
		},
		Changes: func(since time.Time) ([]activity.Entry, bool) { return changesSince(directory, since) },
		ReadOnly: func() bool {
			_, inForce, err := runner.agent()
			return err == nil && inForce.ReadOnly
		},
		Finished: finished,
		Ended:    recordRunEnds(directory, store, log),
		Own:      ownTasks(directory, locksFile),
		Made:     made,
		Rules:    inRules,
		Log:      log,
	}
	if store.HasKey() {
		env, err := store.Key()
		if err != nil {
			return nil, err
		}
		if cache == nil {
			cache = &index.Cache{Store: index.NewStore(directory, env)}
		}
		cfg.Index = func(ctx context.Context) (*index.Searcher, error) {
			return seenIndex(ctx, cache, inRules, cfg.Conns)
		}
		cfg.Events = cache.Store.AllEvents
		comparing(&cfg, cache.Store, directory, locksFile, getenv, log)
		cfg.Store = tasks.NewStore(directory, env)
		cfg.Written = tasks.NewWrittenStore(directory, env)
		cfg.Written.NoValues = func() bool {
			inForce, _, err := nodeLocks(directory, locksFile, getenv)
			return err != nil || inForce.NoReveal
		}
	}
	cfg.Watches = routines.TaskWatches(cache)
	cfg.ModelHere = modelRunsHere
	cfg.ModelView = taskModelView(store, directory, locksFile, getenv, cache)
	return tasks.New(cfg), nil
}

// taskConns are the local connections whose connector the owner's locks leave, without the
// secret store.
func taskConns(store *local.Store, directory, locksFile string, getenv func(string) string, with withActions) ([]tasks.Conn, error) {
	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	_, registry, err := nodeLocks(directory, locksFile, getenv)
	if err != nil {
		return nil, err
	}
	if registry, err = with.apply(registry); err != nil {
		return nil, err
	}
	var out []tasks.Conn
	for _, c := range data.Connections {
		if cn, ok := registry.Get(c.Connector); ok && c.Connector != "secret" {
			out = append(out, tasks.Conn{Connection: c, C: cn})
		}
	}
	return out, nil
}

// seenIndex is the searcher over what the person in ctx may see of the index, by the rules in force.
func seenIndex(ctx context.Context, cache *index.Cache, in *rules.Source, conns func() ([]tasks.Conn, error)) (*index.Searcher, error) {
	sees, err := seenKinds(ctx, in, conns)
	if err != nil {
		return nil, err
	}
	if ctx.Value(typingKey{}) != nil {
		s, _, err := cache.Recent(sees)
		return s, err
	}
	return cache.SearcherOf(sees)
}

type typingKey struct{}

// whileTyping marks what is done for somebody who is typing: a list from a moment ago does for it,
// and nothing waits for the change of one to be taken in.
func whileTyping(ctx context.Context) context.Context {
	return context.WithValue(ctx, typingKey{}, true)
}

// seenKinds tells which lists of a connection the person in ctx may see, and false when they may
// not know of it.
func seenKinds(ctx context.Context, in *rules.Source, conns func() ([]tasks.Conn, error)) (func(id string) (index.Kinds, bool), error) {
	set := in.Current()
	if set == nil {
		return func(string) (index.Kinds, bool) { return nil, true }, nil
	}
	cs, err := conns()
	if err != nil {
		return nil, err
	}
	who, now := rules.From(ctx), time.Now()
	return func(id string) (index.Kinds, bool) {
		i := slices.IndexFunc(cs, func(c tasks.Conn) bool { return c.ID == id })
		if i < 0 {
			return nil, who.Machine || who.Itself // kept from a connection that is gone
		}
		return set.Kinds(who, id, cs[i].Module(), now)
	}, nil
}

// runDue starts the tasks whose time has come, every minute and soon after the computer wakes,
// until ctx ends. It looks at the wall clock, which moves on while the computer sleeps.
func runDue(ctx context.Context, e *tasks.Engine, log *slog.Logger) {
	var last time.Time
	for {
		if now := time.Now().Round(0); now.Sub(last) >= time.Minute {
			last = now
			if err := e.Due(ctx); err != nil {
				log.Warn("the due tasks could not be started", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}
