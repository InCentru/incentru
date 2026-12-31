// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/identity"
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
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/tasks"
	"github.com/InCentru/incentru/internal/update"
)

// runMCP serves this node's local connections to AI tools over MCP on stdin and stdout, under
// the locks `up` applies. Stdout carries the protocol only; everything else goes to stderr.
func runMCP(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("mcp", stderr)
	rows := l.flags.Int("rows", mcp.DefaultRows, "how many items of a list a client gets at first; a longer list is sent as a count, its fields and the first rows, and read_more gives the rest")
	tools := l.flags.String("tools", mcp.ToolsAuto, "the tools a client gets: all (one for each action), short (general tools that run any action) or auto (short when there are many actions)")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "mcp takes no arguments")
	}
	if *rows < 1 {
		return complain(stderr, 2, "--rows must be at least 1")
	}
	if !slices.Contains([]string{mcp.ToolsAuto, mcp.ToolsAll, mcp.ToolsShort}, *tools) {
		return complain(stderr, 2, "--tools is auto, all or short")
	}
	directory := stateDir(*l.dir, getenv)
	store, err := local.Open(directory)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	data, err := store.Load()
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	inForce, registry, err := nodeLocks(directory, *l.locksFile, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	var env *secrets.Envelope
	if store.HasKey() {
		if env, err = store.Key(); err != nil {
			return complain(stderr, 1, "the local key cannot be read: %v", err)
		}
	}
	settings, err := mcpMasking(directory, data)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	summarizer, err := localSummarizer(data, env)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	inRules := rules.NewSource(directory)
	a := agent.New(agent.Config{
		Registry: registry, Log: log, Locks: inForce, Recorder: locks.NewRecorder(directory, quietLog()),
		Secrets: agent.LocalSecrets(getenv, getenv("INCENTRU_SECRETS_DIR")),
		Local:   env, LocalStore: store, Masking: settings, Summarizer: summarizer, FieldModel: fieldModel(summarizer),
		FieldClassesDir: directory, Changed: noteIndexChange(directory, log), Rules: inRules,
	})
	defer a.StopFieldClassification()
	declareFieldClasses(a, data)
	connector.SetRefusalHook(a.RecordRefusal)
	recorder := &activity.Recorder{Dir: directory}
	keeper, err := revealWriter(directory, store, data.Settings, inForce)
	if err != nil {
		log.Warn("this session cannot be kept for the Client", "error", err)
	}
	cfg := mcp.Config{
		StateDir: directory,

		Load: store.Load, Registry: registry, Locks: inForce, Run: a.RunLocalDetail,
		Masking: a.Masking(), Rows: *rows, Tools: *tools, Log: log,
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
	taskCfg := tasks.Config{
		Conns:    func() ([]tasks.Conn, error) { return taskConns(store, directory, *l.locksFile, getenv, nil) },
		Run:      a.RunLocalDetail,
		RunParts: a.RunLocalParts,
		Activity: cfg.Activity,
		ReadOnly: func() bool { return inForce.ReadOnly },
		Own:      ownTasks(directory, *l.locksFile),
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
		comparing(&taskCfg, cfg.Index.Store, directory, *l.locksFile, getenv, log)
		taskCfg.Store = tasks.NewStore(directory, env)
	}
	if key, err := store.Key(); err == nil {
		taskCfg.Written = tasks.NewWrittenStore(directory, key)
		taskCfg.Written.NoValues = func() bool { return inForce.NoReveal }
		taskCfg.Written.Sweep()
		cfg.Files = files.New(directory, key)
	} else {
		log.Debug("a job an AI tool writes cannot be kept, so none runs", "error", err)
	}
	taskCfg.Watches = routines.TaskWatches(cfg.Index)
	cfg.Tasks = tasks.New(taskCfg)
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
	explicitDir := *l.dir != "" || getenv("INCENTRU_STATE_DIR") != ""
	var once sync.Once
	// startClient starts the Client in the background if it is not running, so a link opens.
	startClient := func() {
		if explicitDir {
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
	refreshPrivacy := refreshMasking(directory, store, a, log)
	refreshActions := refreshOwnActions(directory, *l.locksFile, getenv, registry, log)
	cfg.Refresh = func() (masking.Settings, bool) {
		refreshActions()
		return refreshPrivacy()
	}
	if !enrolled(directory) {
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
		cfg.Needed = neededFields(directory, *l.locksFile, registry)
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
		cfg.Oversight = func() (oversight.Terms, bool) { return collectedHere(collected, inForce) }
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
		cfg.ApprovalLink = func(id string) string { return links.to("approvals/" + id) }
	}
	err = mcp.Serve(ctx, stdin, stdout, cfg)
	if err != nil {
		return complain(stderr, 1, "mcp: %v", err)
	}
	return 0
}

// approvalStore opens the changes kept for approval under directory, sealed with the machine's
// local key, which it creates when there is none.
func approvalStore(directory string, store *local.Store) (*approval.Store, error) {
	env, err := store.Key()
	if err != nil {
		return nil, err
	}
	return approval.New(directory, env, nil)
}

// sessionRecord starts the plain record of this session, with the id keeper has when it keeps the
// calls with their values.
func sessionRecord(directory string, store *local.Store, keeper *reveal.Writer) (*sessions.Writer, error) {
	env, err := store.Key()
	if err != nil {
		return nil, err
	}
	if err := sessions.Sweep(directory, nil); err != nil {
		return nil, err
	}
	id := approval.NewID()
	if keeper != nil {
		id = keeper.ID()
	}
	return sessions.New(directory, env, id, nil)
}

// collectedHere are the terms the organisation collects the AI sessions of this computer's person
// under. With the owner's lock on the organisation's key nothing can be sealed for it, so nothing is
// collected.
func collectedHere(src *oversight.Source, inForce locks.Locks) (oversight.Terms, bool) {
	if inForce.OrgKeyAtLeast(locks.OrgKeyNever) {
		return oversight.Terms{}, false
	}
	return src.Here()
}

// revealWriter starts the session the Client shows with the real values, or returns nil when
// reveals are off: by the owner's no_reveal lock, which also deletes what was kept, or by a keep
// time of zero.
func revealWriter(directory string, store *local.Store, settings local.Settings, inForce locks.Locks) (*reveal.Writer, error) {
	keep := local.RevealKeep(settings)
	if inForce.NoReveal || keep <= 0 {
		return nil, reveal.Clear(directory, "")
	}
	env, err := store.Key()
	if err != nil {
		return nil, err
	}
	if err := reveal.Sweep(directory, keep, nil); err != nil {
		return nil, err
	}
	return reveal.New(directory, env, keep, nil)
}

// mcpMasking is the masking an MCP client gets: on an enrolled node, what the control plane last
// sent; otherwise, or before it sent any, the node's own settings. The owner's masking floor
// applies on top in agent.New.
func mcpMasking(directory string, data local.Data) (*agentv2.Masking, error) {
	if enrolled(directory) {
		m, err := agent.LoadMaskingInForce(directory)
		if err != nil {
			return nil, fmt.Errorf("the masking in force cannot be read: %w", err)
		}
		if m != nil {
			return m, nil
		}
	}
	return data.Settings.Masking.Proto(), nil
}

func enrolled(directory string) bool {
	_, ok := enrolledID(directory)
	return ok
}

// enrolledID returns the node's id in its organisation, and whether it is enrolled in one.
func enrolledID(directory string) (string, bool) {
	store, err := identity.Open(directory)
	if err != nil {
		return "", false
	}
	state, err := store.Load()
	if err != nil || !state.Enrolled() {
		return "", false
	}
	return state.AgentID, true
}

// mcpServer is the command an AI tool starts to reach this node: the binary by its absolute path,
// since desktop apps have no PATH, then `mcp`, with --state-dir only when the state directory was
// chosen and --locks-file only when the lock file was. command, when given, replaces the binary.
func mcpServer(directory string, explicitDir bool, locksFile, command string) (aitools.Server, error) {
	bin := command
	if bin == "" {
		var err error
		if bin, err = binaryPath(); err != nil {
			return aitools.Server{}, err
		}
	}
	args := []string{"mcp"}
	if explicitDir {
		if abs, err := filepath.Abs(directory); err == nil {
			directory = abs
		}
		args = append(args, "--state-dir", directory)
	}
	if locksFile != "" {
		if abs, err := filepath.Abs(locksFile); err == nil {
			locksFile = abs
		}
		args = append(args, "--locks-file", locksFile)
	}
	return aitools.Server{Command: bin, Args: args}, nil
}

// binaryPath is this program's absolute path. When `incentru` on the PATH is this same file, that
// path is used as it is, so a link a package manager keeps (Homebrew's, say) still works after an
// upgrade; otherwise the program's own path, with links resolved.
func binaryPath() (string, error) {
	bin, err := update.Base(os.Getenv) // the installed program, also when a staged release runs
	if err != nil {
		return "", fmt.Errorf("this program's path cannot be found: %w", err)
	}
	if onPath, err := exec.LookPath("incentru"); err == nil {
		if abs, err := filepath.Abs(onPath); err == nil {
			a, errA := os.Stat(abs)
			b, errB := os.Stat(bin)
			if errA == nil && errB == nil && os.SameFile(a, b) {
				return abs, nil
			}
		}
	}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil {
		bin = resolved
	}
	return bin, nil
}

// declareFieldClasses tells a the connector of each local connection and the classes its own
// settings carry, so its fields are classed before its first task.
func declareFieldClasses(a *agent.Agent, data local.Data) {
	for _, c := range data.Connections {
		a.DeclareFieldClasses(c.ID, c.Connector, connectionSchema(c))
	}
}

// connectionSchema is the fields a local connection's settings list, as a connector gives them.
func connectionSchema(c local.Connection) map[string]connector.FieldClass {
	out := make(map[string]connector.FieldClass, len(c.Classes))
	for field, fc := range c.Classes {
		out[field] = connector.FieldClass{Class: fc.Class, Why: fc.Why, Kind: fc.Kind, Type: fc.Type, Description: fc.Description}
	}
	return out
}

// refreshMasking notices an atomic replacement even on a filesystem with coarse timestamps.
func refreshMasking(dir string, store *local.Store, a *agent.Agent, log *slog.Logger) func() (masking.Settings, bool) {
	var previous os.FileInfo
	return func() (masking.Settings, bool) {
		path := store.Path()
		if enrolled(dir) {
			path = filepath.Join(dir, agent.MaskingInForceFile)
		}
		info, err := os.Stat(path)
		if err == nil && previous != nil && os.SameFile(info, previous) && info.Size() == previous.Size() && info.ModTime() == previous.ModTime() {
			return masking.Settings{}, false
		}
		var data local.Data
		var m *agentv2.Masking
		if err == nil {
			data, err = store.Load()
		}
		if err == nil {
			m, err = mcpMasking(dir, data)
		}
		if err != nil {
			if !os.IsNotExist(err) || previous != nil {
				log.Warn("keeping the privacy settings in force", "error", err)
			}
			return masking.Settings{}, false
		}
		declareFieldClasses(a, data)
		a.SetMasking(m)
		previous = info
		return a.Masking(), true
	}
}

// shareIndex opens the cache on demand, even when the first connection
// is added after startup.
func (o *nodeOps) shareIndex(ctx context.Context, log *slog.Logger) {
	if err := mcp.ServeFind(ctx, o.directory, o.index); err != nil && ctx.Err() == nil {
		log.Warn("MCP sessions will search the index separately", "error", err)
	}
}
