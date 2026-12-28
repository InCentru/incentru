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
	"github.com/InCentru/incentru/internal/version"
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

func TestServiceStatusLabelsInstalledVersionUntilServerAnswers(t *testing.T) {
	st := service.State{Installed: true, Running: true, StateDir: t.TempDir()}
	for _, tc := range []struct{ locale, installed, live string }{
		{"en_US.UTF-8", "Installed program: ", "Version:      "},
		{"ro_RO.UTF-8", "Program instalat: ", "Versiune: "},
	} {
		t.Setenv("LC_ALL", tc.locale)
		var out bytes.Buffer
		code := printServiceStatus(t.Context(), st, false, &out, os.Getenv)
		if code != 0 || !strings.Contains(out.String(), tc.installed+version.Version) || strings.Contains(out.String(), tc.live) {
			t.Fatalf("without a server reply: %d %s", code, out.String())
		}
	}
	t.Setenv("LC_ALL", "en")
	runningClient(t, st.StateDir)
	var out bytes.Buffer
	code := printServiceStatus(t.Context(), st, false, &out, os.Getenv)
	if code != 0 || !strings.Contains(out.String(), "Version:      "+version.Version) || strings.Contains(out.String(), "Installed program:") {
		t.Fatalf("with a server reply: %d %s", code, out.String())
	}
}

func TestServiceStatusWhenSystemdCannotAnswer(t *testing.T) {
	st := service.State{Installed: true, StateDir: t.TempDir()}
	for _, tc := range []struct{ locale, unknown, stopped string }{
		{"en", "Could not ask systemd", "but it is not running"},
		{"ro", "Nu s-a putut afla de la systemd", "dar nu rulează"},
	} {
		t.Setenv("LC_ALL", tc.locale)
		var out bytes.Buffer
		st.RunningUnknown = true
		code := printServiceStatus(t.Context(), st, false, &out, os.Getenv)
		if code != 4 || !strings.Contains(out.String(), tc.unknown) || strings.Contains(out.String(), tc.stopped) || strings.Contains(out.String(), "server logs") {
			t.Fatalf("unknown: %d %s", code, out.String())
		}
		out.Reset()
		st.RunningUnknown = false
		code = printServiceStatus(t.Context(), st, false, &out, os.Getenv)
		if code != 3 || !strings.Contains(out.String(), tc.stopped) || !strings.Contains(out.String(), "server logs") {
			t.Fatalf("stopped: %d %s", code, out.String())
		}
	}
	// A server that answers runs, whatever systemd says.
	t.Setenv("LC_ALL", "en")
	runningClient(t, st.StateDir)
	st.RunningUnknown = true
	var out bytes.Buffer
	code := printServiceStatus(t.Context(), st, false, &out, os.Getenv)
	if code != 0 || !strings.Contains(out.String(), "incentru runs as a service") || strings.Contains(out.String(), "systemd") {
		t.Fatalf("answering: %d %s", code, out.String())
	}
}
