// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"testing"
)

// A server reads its machine again and again. A check or a run that goes on between two calls of
// an AI tool stays in the same engine, which follows the locks as they are now.
func TestReadingTheMachineAgainKeepsTheTaskEngine(t *testing.T) {
	ops, env := enrolledOps(t)
	h := &mcpHost{ctx: t.Context(), dir: ops.directory, locksFile: env["INCENTRU_LOCKS_FILE"], explicit: true, org: true, getenv: ops.getenv, log: quietLog()}
	t.Cleanup(h.close)
	first, err := h.load()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.locksFile, []byte(`{"read_only":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := h.load()
	if err != nil {
		t.Fatal(err)
	}
	if second == first || !second.cfg.Locks.ReadOnly {
		t.Fatal("the new lock was not read")
	}
	if first.cfg.Index == nil || first.cfg.Files == nil || second.cfg.Tasks != first.cfg.Tasks || second.cfg.Index != first.cfg.Index || second.cfg.Files != first.cfg.Files {
		t.Fatal("what sessions have in hand was dropped")
	}
}
