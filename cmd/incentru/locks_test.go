// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A lock the agent cannot apply stops it before it enrols: the setup key's control plane is never
// contacted.
func TestBadLocksStopTheAgentBeforeItEnrols(t *testing.T) {
	dir := t.TempDir()
	file := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for name, c := range map[string]struct {
		env  map[string]string
		args []string
		want string
	}{
		"bad floor":   {map[string]string{"INCENTRU_MASKING_FLOOR": "bogus"}, nil, "INCENTRU_MASKING_FLOOR"},
		"unknown key": {nil, []string{"--locks-file", file("unknown.json", `{"loosen":true}`)}, "unknown field"},
		"missing":     {map[string]string{"INCENTRU_LOCKS_FILE": filepath.Join(dir, "nonesuch.json")}, nil, "cannot be read"},
		"pinned":      {nil, []string{"--locks-file", file("pinned.json", `{"pinned_version":"0.0.1-never"}`)}, "pinned version 0.0.1-never"},
	} {
		env := map[string]string{"INCENTRU_SETUP_KEY": plainKey}
		for k, v := range c.env {
			env[k] = v
		}
		args := append([]string{"up", "--state-dir", filepath.Join(dir, name)}, c.args...)
		code, _, errOut := invoke(t, env, args...)
		if code != 1 || !strings.Contains(errOut, c.want) || strings.Contains(errOut, "enrolling") {
			t.Errorf("%s: code %d, stderr %q", name, code, errOut)
		}
	}
}

func TestOwnerLocksMergeTheSources(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "locks.json")
	if err := os.WriteFile(p, []byte(`{"masking_floor":"real","connectors":["http"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"INCENTRU_MASKING_FLOOR": "masked", "INCENTRU_SHARE_ORG_KEY": "false"}
	l, err := ownerLocks(p, dir, func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Summary(); got != "masking_floor=masked org_key=hold connectors=http" {
		t.Errorf("merged %q", got)
	}
}
