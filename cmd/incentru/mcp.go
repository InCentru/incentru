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

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/mcp"
	"github.com/InCentru/incentru/internal/oversight"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/sessions"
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
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	h := &mcpHost{ctx: ctx, dir: directory, locksFile: *l.locksFile, getenv: getenv, log: log, explicit: *l.dir != "" || getenv("INCENTRU_STATE_DIR") != "", once: true}
	base, err := h.load()
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	defer base.agent.StopFieldClassification()
	cfg, err := h.session(base, nil, "")
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	cfg.Rows, cfg.Tools = *rows, *tools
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
