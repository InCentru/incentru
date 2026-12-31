// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The AppImage's entry point puts incentru and the app in ~/.local/bin. Shell scripts stand in for
// both programs here.

// standIn writes a program of version v at path. A silent one has no option for its version.
func standIn(t *testing.T, path, v string, silent bool) {
	t.Helper()
	answer := "echo 'incentru " + v + " linux/amd64'"
	if silent {
		answer = "echo 'flag provided but not defined: -version' >&2; exit 2"
	}
	text := "#!/bin/sh\n# " + v + "\ncase ${1:-} in\nversion | --version) " + answer + " ;;\n--check) ;;\n*) echo \"started $0 $*\" ;;\nesac\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestAppRun(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("AppImages run on Linux")
	}
	script, err := filepath.Abs("../../packaging/linux/AppRun")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		incentru, app         string // the versions installed, "" for none
		silent                bool   // the installed app does not say its version
		wantIncentru, wantApp string
		first                 bool
	}{
		"nothing installed":                {"", "", false, "2.0.0", "2.0.0", true},
		"only the command":                 {"2.0.0", "", false, "2.0.0", "2.0.0", true},
		"both older":                       {"1.0.0", "1.0.0", false, "2.0.0", "2.0.0", false},
		"both newer":                       {"3.0.0", "3.0.0", false, "3.0.0", "3.0.0", false},
		"the app updated itself":           {"1.0.0", "3.0.0", false, "2.0.0", "3.0.0", false},
		"the app stayed behind":            {"3.0.0", "1.0.0", false, "3.0.0", "2.0.0", false},
		"a silent app, incentru older":     {"1.0.0", "1.0.0", true, "2.0.0", "2.0.0", false},
		"a silent app, the same incentru":  {"2.0.0", "1.0.0", true, "2.0.0", "2.0.0", false},
		"a silent app, incentru newer":     {"3.0.0", "1.0.0", true, "3.0.0", "1.0.0", false},
		"a pre-release of the same number": {"2.0.0-rc.1", "2.0.0-rc.1", false, "2.0.0", "2.0.0", false},
	} {
		t.Run(name, func(t *testing.T) {
			image, home := t.TempDir(), t.TempDir()
			for _, p := range []string{"incentru", "incentru-tray"} {
				standIn(t, filepath.Join(image, "usr", "bin", p), "2.0.0", false)
			}
			bin := filepath.Join(home, ".local", "bin")
			if c.incentru != "" {
				standIn(t, filepath.Join(bin, "incentru"), c.incentru, false)
			}
			if c.app != "" {
				standIn(t, filepath.Join(bin, "incentru-tray"), c.app, c.silent)
			}
			cmd := exec.Command("sh", script, "--page", "tasks")
			cmd.Env = append(os.Environ(), "HOME="+home, "APPDIR="+image)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			for p, want := range map[string]string{"incentru": c.wantIncentru, "incentru-tray": c.wantApp} {
				raw, _ := os.ReadFile(filepath.Join(bin, p))
				if !strings.Contains(string(raw), "\n# "+want+"\n") {
					t.Errorf("%s is not version %s", p, want)
				}
			}
			want := "started " + filepath.Join(bin, "incentru-tray") + " --page tasks\n"
			if c.first {
				want = "started " + filepath.Join(bin, "incentru-tray") + " --installed --page tasks\n"
			}
			if string(out) != want {
				t.Errorf("it said %q, not %q", out, want)
			}
		})
	}
}
