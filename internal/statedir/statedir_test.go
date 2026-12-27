// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package statedir

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFind(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a user whom permissions stop")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(config, "incentru")
	t.Cleanup(func() { system = System })
	none := func(string) string { return "" }

	closed := filepath.Join(t.TempDir(), "incentru")
	if err := os.Mkdir(closed, 0o700); err != nil {
		t.Fatal(err)
	}
	open := t.TempDir()
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })

	for name, c := range map[string]struct {
		system, want string
		closed       bool
	}{
		"no service directory":                {filepath.Join(home, "none"), own, false},
		"a service directory of another user": {closed, own, true},
		"the service's own user":              {open, open, false},
	} {
		system = c.system
		if got := Find("", none); got != c.want {
			t.Errorf("%s: Find = %q, want %q", name, got, c.want)
		}
		if got := Closed(); got != c.closed {
			t.Errorf("%s: Closed = %v, want %v", name, got, c.closed)
		}
	}

	system = open
	env := func(k string) string { return map[string]string{"INCENTRU_STATE_DIR": "/env"}[k] }
	if got := Find("", env); got != "/env" {
		t.Errorf("with INCENTRU_STATE_DIR: %q", got)
	}
	if got := Find("/given", env); got != "/given" {
		t.Errorf("with a directory given: %q", got)
	}
}
