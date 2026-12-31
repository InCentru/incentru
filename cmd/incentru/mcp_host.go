// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aiaddress"
	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/mcp"
	"github.com/InCentru/incentru/internal/oversight"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/tasks"
)

// mcpHost shares a machine's connectors and task engine. Every conversation
// gets its own links, record, privacy state and table of values.
type mcpHost struct {
	ctx            context.Context
	dir, locksFile string
	explicit, org  bool
	getenv         func(string) string
	log            *slog.Logger
	// once says the machine is read once, at start, as this computer's own process does.
	once    bool
	mu      sync.Mutex
	current *machine
}
type machine struct {
	cfg mcp.Config
	// keyed says there was a local key, without which nothing is indexed and no run is kept.
	keyed    bool
	agent    *agent.Agent
	store    *local.Store
	built    time.Time
	actions  string
	settings local.Settings
	changed  func() bool
}

// build reads the machine. What sessions have in hand stays: the task engine holds their plans,
// checks and runs, and the index takes a while to open. h.mu is held.
func (h *mcpHost) build() (*machine, error) {
	directory, getenv, log, ctx := h.dir, h.getenv, h.log, h.ctx
	changed := agent.SystemsChanged(directory)
	store, err := local.Open(directory)
	if err != nil {
		return nil, err
	}
	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	inForce, registry, err := nodeLocks(directory, h.locksFile, getenv)
	if err != nil {
		return nil, err
	}
	var env *secrets.Envelope
	if store.HasKey() {
		if env, err = store.Key(); err != nil {
			return nil, fmt.Errorf("the local key cannot be read: %w", err)
		}
	}
	settings, err := mcpMasking(directory, data)
	if err != nil {
		return nil, err
	}
	summarizer, err := localSummarizer(data, env)
	if err != nil {
		return nil, err
	}

	inRules := rules.NewSource(directory)
	if h.org {
		inRules = rules.Required(directory)
	}
	a := agent.New(agent.Config{
		Registry: registry, Log: log, Locks: inForce, Recorder: locks.NewRecorder(directory, quietLog()),
		Secrets: agent.LocalSecrets(getenv, getenv("INCENTRU_SECRETS_DIR")),
		Local:   env, LocalStore: store, Masking: settings, Summarizer: summarizer, FieldModel: fieldModel(summarizer),
		FieldClassesDir: directory, Changed: noteIndexChange(directory, log), Rules: inRules,
	})

	declareFieldClasses(a, data)
	connector.SetRefusalHook(a.RecordRefusal)
	recorder := &activity.Recorder{Dir: directory}
	cfg := mcp.Config{
		StateDir: directory,
		Load:     store.Load, Registry: registry, Locks: inForce, Run: a.RunLocalDetail,
		Masking: a.Masking(), Log: log,
		Org: workflowsClient(directory, store),
		Open: func(blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
			return control.Open(filepath.Join(directory, control.SocketFile), blobs)
		},
		Seal: func(values map[string][]byte) (map[string]*agentv2.SealedData, error) {
			return control.Seal(filepath.Join(directory, control.SocketFile), values)
		},
		Rules:       inRules,
		Trust:       func() (roster.File, error) { return roster.Load(directory) },
		Initialized: func() { confirmStandalone(directory, log) },
		Paused:      func() bool { return statedir.Paused(directory) },
		Activity: func(e activity.Entry) {
			if err := recorder.Record(e); err != nil {
				log.Warn("the activity log cannot be written", "error", err)
			}
		},
		Jobs: func(c repeats.Call) {
			if err := repeats.Record(directory, c); err != nil {
				log.Warn("a call cannot be kept for noticing repeated jobs", "error", err)
			}
		},
	}
	if h.current != nil && h.current.keyed == (env != nil) {
		cfg.Tasks, cfg.Index, cfg.Files = h.current.cfg.Tasks, h.current.cfg.Index, h.current.cfg.Files
	} else {
		h.engine(&cfg, store, env, inRules)
	}
	cfg.UsualJobs = func() []repeats.Job {
		jobs, err := usualJobs(ctx, directory, cfg.Tasks)
		if err != nil {
			log.Warn("the repeated jobs cannot be read", "error", err)
		}
		return jobs
	}
	if id, ok := enrolledID(directory); ok {
		// The organisation's rule for changes made by AI tools, as `incentru up` last saved it.
		cfg.NodeID = id
		cfg.AIChanges = func() (*agentv2.AiChanges, error) { return agent.LoadAIChangesInForce(directory) }
	}
	// Changes wait for approval with the approve_changes lock on, and once the session reads text
	// from a connection holding outside content. Without a store, the server refuses every change
	// that would wait: none runs unasked.
	if st, err := approvalStore(directory, store); err != nil {
		if inForce.ApproveChanges {
			log.Warn("changes cannot be kept for approval, so every change is refused", "error", err)
		} else {
			log.Debug("changes cannot be kept for approval, so a change that would wait is refused", "error", err)
		}
	} else {
		cfg.Approvals = st
	}

	return &machine{cfg: cfg, keyed: env != nil, agent: a, store: store, built: time.Now(), actions: ownActionsNow(directory), settings: data.Settings, changed: changed}, nil
}

// engine gives cfg the task engine, the index and the files. They follow the machine as it is at
// each call. h.mu is held, so nothing here may ask for the machine yet.
func (h *mcpHost) engine(cfg *mcp.Config, store *local.Store, env *secrets.Envelope, inRules *rules.Source) {
	directory, getenv, log := h.dir, h.getenv, h.log
	taskCfg := tasks.Config{
		Conns: func() ([]tasks.Conn, error) { return taskConns(store, directory, h.locksFile, getenv, nil) },
		Run: func(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
			m, err := h.load()
			if err != nil {
				return cannotRun(err), ""
			}
			return m.agent.RunLocalDetail(ctx, t)
		},
		RunParts: func(ctx context.Context, t *agentv2.Task, each func(part []byte) error) (*agentv2.Result, string, bool) {
			m, err := h.load()
			if err != nil {
				return cannotRun(err), "", false
			}
			return m.agent.RunLocalParts(ctx, t, each)
		},
		Activity: cfg.Activity,
		ReadOnly: func() bool { m, err := h.load(); return err != nil || m.cfg.Locks.ReadOnly },
		Own:      ownTasks(directory, h.locksFile),
		Rules:    inRules,
		Log:      log,
		Ended:    recordRunEnds(directory, store, log),
	}
	if env != nil {
		// Without a local key, nothing was ever indexed here, and runs are not kept.
		// Tasks, previews and searches without a running app need a searcher here. It takes much
		// memory with a large directory and about a second to build, so it stays between calls
		// that follow each other and goes when the session is left alone.
		cfg.Index = &index.Cache{Store: index.NewStore(directory, env), Idle: time.Minute}
		taskCfg.Index = func(ctx context.Context) (*index.Searcher, error) {
			return seenIndex(ctx, cfg.Index, inRules, taskCfg.Conns)
		}
		taskCfg.Events = cfg.Index.Store.AllEvents
		comparing(&taskCfg, cfg.Index.Store, directory, h.locksFile, getenv, log)
		taskCfg.Store = tasks.NewStore(directory, env)
	}
	if key, err := store.Key(); err == nil {
		taskCfg.Written = tasks.NewWrittenStore(directory, key)
		noReveal := cfg.Locks.NoReveal
		taskCfg.Written.NoValues = func() bool { return noReveal }
		taskCfg.Written.Sweep()
		taskCfg.Written.NoValues = func() bool { m, err := h.load(); return err != nil || m.cfg.Locks.NoReveal }
		cfg.Files = files.New(directory, key)
	} else {
		log.Debug("a job an AI tool writes cannot be kept, so none runs", "error", err)
	}
	taskCfg.Watches = routines.TaskWatches(cfg.Index)
	cfg.Tasks = tasks.New(taskCfg)
}

// load gives the machine as it is now.
func (h *mcpHost) load() (*machine, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.current
	if m != nil && h.once {
		return m, nil
	}
	if m != nil && time.Since(m.built) < 30*time.Second && m.actions == ownActionsNow(h.dir) && !m.changed() {
		l, e := ownerLocks(h.locksFile, h.dir, h.getenv)
		if e != nil {
			return nil, e
		}
		if reflect.DeepEqual(l, m.cfg.Locks) {
			return m, nil
		}
	}
	next, e := h.build()
	if e != nil {
		return nil, e
	}
	h.current = next
	if m != nil {
		go m.agent.StopFieldClassification()
	}
	return next, nil
}
func (h *mcpHost) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current != nil {
		h.current.agent.StopFieldClassification()
	}
}

func (h *mcpHost) network(who aiaddress.Principal) (mcp.Config, error) {
	base, err := h.load()
	if err != nil {
		return mcp.Config{}, err
	}
	return h.session(base, &rules.Caller{Person: who.Person}, who.App)
}

// session gives the set-up of one conversation. Only this computer's own process has no caller; app
// is the paired app that signed the caller in, if one did.
func (h *mcpHost) session(base *machine, caller *rules.Caller, app string) (mcp.Config, error) {
	directory, getenv, log, ctx := h.dir, h.getenv, h.log, h.ctx
	cfg, store, a := base.cfg, base.store, base.agent
	inForce, registry := cfg.Locks, cfg.Registry
	data, err := store.Load()
	if err != nil {
		return mcp.Config{}, err
	}
	keeper, err := revealWriter(directory, store, data.Settings, inForce)
	if err != nil {
		log.Warn("this session cannot be kept for the Client", "error", err)
	}
	var once sync.Once
	// startClient starts the Client in the background if it is not running, so a link opens.
	startClient := func() {
		if h.explicit {
			return
		}
		once.Do(func() {
			go func() {
				if _, err := ensureClient(ctx, directory, false, io.Discard); err != nil {
					log.Debug("the Client is not running", "error", err)
				}
			}()
		})
	}
	links := appLinks{dir: directory, startClient: startClient}

	if caller != nil {
		links.person = caller.Person
		links.app, links.remote = app, true
		cfg.Caller = caller
		cfg.Refresh = refreshMasking(directory, store, a, log)
		cfg.Machine = func(c *mcp.Config) error {
			m, err := h.load()
			if err != nil {
				return err
			}
			if h.org && !m.cfg.Rules.Current().HasPerson(caller.Person) || !h.org && m.cfg.Rules.Current() != nil {
				return errors.New("access ended")
			}
			if base != m {
				base = m
				c.Registry, c.Run, c.Locks, c.Masking, c.Tasks, c.Index = m.cfg.Registry, m.cfg.Run, m.cfg.Locks, m.cfg.Masking, m.cfg.Tasks, m.cfg.Index
				c.Refresh = refreshMasking(directory, store, m.agent, log)
				if c.Locks.NoReveal || local.RevealKeep(m.settings) <= 0 {
					c.NoWords = true
					c.Reveal = nil
					c.Link = nil
					if err := reveal.Clear(directory, ""); err != nil {
						return err
					}
				}
			}
			return nil
		}
	} else {
		refreshPrivacy := refreshMasking(directory, store, a, log)
		refreshActions := refreshOwnActions(directory, h.locksFile, getenv, registry, log)
		cfg.Refresh = func() (masking.Settings, bool) {
			refreshActions()
			return refreshPrivacy()
		}

	}
	if cfg.Approvals != nil {
		cfg.ApprovalLink = func(id string) string { return links.to("approvals/" + id) }
	}
	if caller == nil && !enrolled(directory) {
		cfg.AddActions = addActions(directory, store, inForce, log)
		suggestions := suggest.Store{Dir: directory}
		if !inForce.NoReveal {
			suggestions.Key, _ = store.Key()
		}
		cfg.Suggest = func(e suggest.Entry) {
			if err := suggestions.Record(e); err != nil {
				log.Warn("cannot save a privacy suggestion", "error", err)
			}
		}
		cfg.Needed = neededFields(directory, h.locksFile, registry)
		cfg.ShowField = func(system, field string) string {
			if _, server := links.server(); server {
				return "incentru settings masking --exception " + field + "=real@" + system
			}
			route := "privacy/" + system
			if _, err := applink.ParseRoute(route + ":" + field); err == nil {
				route += ":" + field
			}
			return links.to(route)
		}
	}
	cfg.TaskLink = func(id string) string { return links.to("task/" + id) }
	cfg.Place = links.place
	if keeper != nil {
		cfg.Reveal = keeper
		cfg.Link = func(n int) string {
			return links.to(fmt.Sprintf("sessions/%s/%d", keeper.ID(), n))
		}
	}
	if rec, err := sessionRecord(directory, store, keeper); err != nil {
		log.Warn("there will be no record of this session", "error", err)
	} else {
		cfg.Record, cfg.NoWords = rec, inForce.NoReveal || local.RevealKeep(data.Settings) <= 0
		collected := oversight.NewSource(directory)
		cfg.Oversight = func() (oversight.Terms, bool) {
			if caller != nil {
				if base.cfg.Locks.OrgKeyAtLeast(locks.OrgKeyNever) {
					return oversight.Terms{}, false
				}
				return collected.Current().Terms(caller.Person)
			}
			return collectedHere(collected, inForce)
		}
	}

	return cfg, nil
}
