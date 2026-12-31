// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/update"
)

func TestAdminCommandUsesInstalledPath(t *testing.T) {
	programs := machinePrograms
	t.Cleanup(func() { machinePrograms = programs })
	machinePrograms = nil
	if got := adminCommand("/usr/bin/incentru", "incentru server install"); got != "sudo incentru server install" {
		t.Fatal(got)
	}
	for _, tc := range []struct{ path, want string }{
		{"/usr/bin/incentru", "sudo incentru update"},
		{"/usr/local/bin/incentru", machineCommand("incentru update")},
		{"/home/alex/.local/bin/incentru", "sudo /home/alex/.local/bin/incentru update"},
		{"/opt/Alex's tools/incentru", "sudo '/opt/Alex'\\''s tools/incentru' update"},
	} {
		if got := adminCommand(tc.path, "incentru update"); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.path, got, tc.want)
		}
	}
	// The machine's own program comes before one in a personal folder.
	machine := filepath.Join(t.TempDir(), "incentru")
	if err := os.WriteFile(machine, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	machinePrograms = []string{machine}
	if got := adminCommand("/home/alex/.local/bin/incentru", "incentru update"); got != "sudo "+machine+" update" {
		t.Errorf("beside the machine's own program: got %q", got)
	}
}

func TestServiceInstallFromPersonalFolder(t *testing.T) {
	t.Setenv("INCENTRU_CONTAINER", "")
	dir := t.TempDir()
	program := filepath.Join(dir, "incentru")
	if err := os.WriteFile(program, nil, 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(program, 0777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(program, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv(update.BaseEnv, link)
	want := "curl -fsSL https://get.incentru.com | sudo sh\n" + machineCommand("incentru server install")
	if got := asAdmin("incentru server install --setup-key '<setup key>'"); got != want+" --setup-key '<setup key>'" {
		t.Fatal(got)
	}
	if got := headlessText(false); !strings.Contains(got, strings.ReplaceAll(want, "\n", "\n  ")) || !strings.Contains(got, machineCommand("incentru server pair")) {
		t.Fatal(got)
	}
	var errs bytes.Buffer
	if code := serverInstall(nil, io.Discard, &errs, os.Getenv); code != 2 || !strings.Contains(errs.String(), want) {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
}
