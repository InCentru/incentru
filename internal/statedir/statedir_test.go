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
	real := ownUser
	t.Cleanup(func() { system, ownUser = System, real })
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
		ownUser      bool
		beside       bool
	}{
		"no service directory":                     {filepath.Join(home, "none"), own, true, false},
		"a service directory of another user":      {closed, own, true, true},
		"the service's own user":                   {open, open, true, false},
		"a person the service runs as":             {open, own, false, true},
		"a person beside another person's service": {closed, own, false, true},
		"a person on a computer without a service": {filepath.Join(home, "none"), own, false, false},
	} {
		system, ownUser = c.system, c.ownUser
		if got := Find("", none); got != c.want {
			t.Errorf("%s: Find = %q, want %q", name, got, c.want)
		}
		if got := Beside(); got != c.beside {
			t.Errorf("%s: Beside = %v, want %v", name, got, c.beside)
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

// Root works in the service's directory. Where there is none yet, root goes on with the one Linux
// has when that is there.
func TestRootFindsTheServicesFolder(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	real := ownUser
	t.Cleanup(func() { system, linux, ownUser = System, Linux, real })
	there, other, none := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "none")
	for name, c := range map[string]struct{ system, linux, want string }{
		"the service's directory":                  {there, none, there},
		"both directories":                         {there, other, there},
		"no service, and state where Linux has it": {none, other, other},
		"nothing yet":                              {none, none + "2", none},
	} {
		system, linux = c.system, c.linux
		for _, ownUser = range []bool{true, false} {
			if got := Find("", func(string) string { return "" }); got != c.want {
				t.Errorf("%s: Find = %q, want %q", name, got, c.want)
			}
			if Beside() {
				t.Errorf("%s: root is told of another incentru", name)
			}
		}
	}
}
