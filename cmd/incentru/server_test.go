// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/service"
)

func TestServerCommandsAndTheirMistakes(t *testing.T) {
	if code, _, errOut := invoke(t, nil, "server"); code != 2 || !strings.Contains(errOut, "server <command>") {
		t.Fatalf("no command: %d %q", code, errOut)
	}
	if code, _, errOut := invoke(t, nil, "server", "start"); code != 2 || !strings.Contains(errOut, `unknown server command "start"`) {
		t.Fatalf("unknown command: %d %q", code, errOut)
	}
	if code, _, errOut := invoke(t, nil, "server", "logs", "-n", "0"); code != 2 || !strings.Contains(errOut, "-n must be") {
		t.Fatalf("logs -n 0: %d %q", code, errOut)
	}
	if code, _, errOut := invoke(t, nil, "server", "status", "now"); code != 2 || !strings.Contains(errOut, "options only") {
		t.Fatalf("status now: %d %q", code, errOut)
	}
	if code, _, errOut := invoke(t, nil, "server", "rights", "Front desk"); code != 2 || !strings.Contains(errOut, "approve or full") {
		t.Fatalf("rights without rights: %d %q", code, errOut)
	}
	if code, _, errOut := invoke(t, nil, "server", "rights", "Front", "desk", "admin"); code != 2 || !strings.Contains(errOut, `not "admin"`) {
		t.Fatalf("unknown rights: %d %q", code, errOut)
	}
	if code, _, errOut := invoke(t, nil, "service", "status"); code != 2 || !strings.Contains(errOut, "server <command>") {
		t.Fatalf("service status: %d %q", code, errOut)
	}
	if !isAdmin() {
		if code, _, errOut := invoke(t, nil, "server", "install"); code != 2 || !strings.Contains(errOut, "root") {
			t.Fatalf("install without root: %d %q", code, errOut)
		}
	}
}

func TestServerRunReadsTheServiceSettingsFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, service.SettingsFile),
		[]byte("INCENTRU_NAME=office-server\nINCENTRU_SLOTS=4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"INCENTRU_SLOTS": "2"}
	getenv := withSettings(dir, func(k string) string { return env[k] })
	if getenv("INCENTRU_NAME") != "office-server" || getenv("INCENTRU_SLOTS") != "2" {
		t.Fatalf("name %q, slots %q", getenv("INCENTRU_NAME"), getenv("INCENTRU_SLOTS"))
	}
}

func TestServerLogsShowsTheLastLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\nfour\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := tailFile(context.Background(), path, 2, false, &out); err != nil || out.String() != "three\nfour\n" {
		t.Fatalf("tail = %q, %v", out.String(), err)
	}
}
