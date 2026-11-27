// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recorder struct {
	calls   []string
	missing bool // `id -u incentru` fails: the user does not exist yet
}

func (r *recorder) run(name string, args ...string) error {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	if r.missing && name == "id" {
		return errors.New("no such user")
	}
	return nil
}

func TestInstallWritesTheServiceAndStartsItWithASetupKey(t *testing.T) {
	root := t.TempDir()
	r := &recorder{missing: true}
	started, err := Install(System{Root: root, Run: r.run}, Options{
		Binary:   "/usr/local/bin/incentru",
		SetupKey: "inc_example",
		Name:     "edge-1",
	})
	if err != nil || !started {
		t.Fatalf("Install = %v, %v; want started", started, err)
	}
	unitText, _ := os.ReadFile(filepath.Join(root, UnitPath))
	if !strings.Contains(string(unitText), "ExecStart=/usr/local/bin/incentru up") {
		t.Fatalf("unit does not run the given binary:\n%s", unitText)
	}
	info, _ := os.Stat(filepath.Join(root, EnvPath))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("env file mode = %v, want 0600", info.Mode().Perm())
	}
	env, _ := readEnv(filepath.Join(root, EnvPath))
	if env["INCENTRU_SETUP_KEY"] != "inc_example" || env["INCENTRU_NAME"] != "edge-1" ||
		env["INCENTRU_STATE_DIR"] != StateDir {
		t.Fatalf("env = %v", env)
	}
	joined := strings.Join(r.calls, "\n")
	for _, want := range []string{"useradd --system", "systemctl daemon-reload", "systemctl enable incentru", "systemctl restart incentru"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls missing %q:\n%s", want, joined)
		}
	}
}

func TestInstallWithoutAKeyOrIdentityDoesNotStart(t *testing.T) {
	root := t.TempDir()
	r := &recorder{}
	started, err := Install(System{Root: root, Run: r.run}, Options{Binary: "/usr/bin/incentru"})
	if err != nil || started {
		t.Fatalf("Install = %v, %v; want installed, not started", started, err)
	}
	if strings.Contains(strings.Join(r.calls, "\n"), "enable") {
		t.Fatalf("the service was enabled with nothing to enrol with: %v", r.calls)
	}
	if strings.Contains(strings.Join(r.calls, "\n"), "useradd") {
		t.Fatalf("an existing user was created again: %v", r.calls)
	}
}

func TestTheUnitShippedByPackagesRunsThePackagedBinary(t *testing.T) {
	if !strings.Contains(Unit(""), "ExecStart=/usr/bin/incentru up") {
		t.Fatal("the packaged unit must run /usr/bin/incentru")
	}
}

func TestInstallAsksWhetherTheUserExistsThroughCheck(t *testing.T) {
	r := &recorder{}
	var checked []string
	check := func(name string, args ...string) error {
		checked = append(checked, strings.Join(append([]string{name}, args...), " "))
		return errors.New("no such user")
	}
	if _, err := Install(System{Root: t.TempDir(), Run: r.run, Check: check}, Options{Binary: "/usr/bin/incentru"}); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.calls, "\n")
	if len(checked) != 1 || checked[0] != "id -u incentru" || strings.Contains(joined, "id -u") ||
		!strings.Contains(joined, "useradd --system") {
		t.Fatalf("checked %v, ran %v", checked, r.calls)
	}
}
