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

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/mcp"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// runMCP serves this node's local connections to AI tools over MCP on stdin and stdout, under
// the locks `up` applies. Stdout carries the protocol only; everything else goes to stderr.
func runMCP(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("mcp", stderr)
	rows := l.flags.Int("rows", mcp.DefaultRows, "how many items of a list a client sees; a longer list is sent as a count, its fields and the first rows")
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
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	a := agent.New(agent.Config{
		Registry: registry, Log: log, Locks: inForce, Recorder: locks.NewRecorder(directory, quietLog()),
		Secrets: agent.LocalSecrets(getenv, getenv("INCENTRU_SECRETS_DIR")),
		Local:   env, Masking: settings,
	})
	connector.SetRefusalHook(a.RecordRefusal)
	recorder := &activity.Recorder{Dir: directory}
	err = mcp.Serve(ctx, stdin, stdout, mcp.Config{
		Load: store.Load, Registry: registry, Locks: inForce, Run: a.RunLocal,
		Masking: a.Masking(), Rows: *rows, Log: log,
		Activity: func(e activity.Entry) {
			if err := recorder.Record(e); err != nil {
				log.Warn("the activity log cannot be written", "error", err)
			}
		},
	})
	if err != nil {
		return complain(stderr, 1, "mcp: %v", err)
	}
	return 0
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
	store, err := identity.Open(directory)
	if err != nil {
		return false
	}
	state, err := store.Load()
	return err == nil && state.Enrolled()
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
	bin, err := os.Executable()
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
