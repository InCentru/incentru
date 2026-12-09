// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/advice"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/integrations/testmarket"
)

const helpdeskModule = "../../internal/connector/testdata/modules/example_helpdesk"

// useMarket points the integrations commands at a test marketplace and trusts its key.
func useMarket(t *testing.T, m *testmarket.Market) func(string) string {
	saved := integrationKeys
	integrationKeys = m.Keys
	t.Cleanup(func() { integrationKeys = saved })
	state := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{integrations.URLEnv: m.URL(), "INCENTRU_STATE_DIR": state}
	return func(k string) string { return env[k] }
}

func integrationsCmd(t *testing.T, getenv func(string) string, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runIntegrations(args, &out, &errb, getenv)
	return out.String(), errb.String(), code
}

func TestIntegrationsCommands(t *testing.T) {
	m := testmarket.New(t)
	v1 := m.Publish(t, testmarket.Module(t, helpdeskModule, "1.0.0"))
	v2 := m.Publish(t, testmarket.Module(t, helpdeskModule, "1.1.0"))
	m.PublishIndex(1, nil, v1)
	getenv := useMarket(t, m)

	out, errs, code := integrationsCmd(t, getenv, "search", "example_helpdesk")
	if code != 0 || !strings.Contains(out, "example_helpdesk") || !strings.Contains(out, "tested with Example Helpdesk 26.0.4 (pass)") {
		t.Fatalf("search: %d %s %s", code, out, errs)
	}
	out, errs, code = integrationsCmd(t, getenv, "install", "example_helpdesk")
	if code != 0 || !strings.Contains(out, "Installed example_helpdesk 1.0.0 from the marketplace, verified") {
		t.Fatalf("install: %d %s %s", code, out, errs)
	}
	reg := knownConnectors(getenv("INCENTRU_STATE_DIR"), nil)
	if reg.Source("example_helpdesk") != connector.SourceMarketplace || !reg.Verified("example_helpdesk") {
		t.Fatal("the installed integration is not known as verified")
	}

	m.PublishIndex(2, nil, v2, v1)
	out, _, code = integrationsCmd(t, getenv, "update")
	if code != 0 || !strings.Contains(out, "1.1.0") || !strings.Contains(out, "Nothing was changed") {
		t.Fatalf("update offers: %d %s", code, out)
	}
	out, _, _ = integrationsCmd(t, getenv, "list")
	if !strings.Contains(out, "1.0.0") || !strings.Contains(out, "update 1.1.0 on offer") {
		t.Fatalf("list before update: %s", out)
	}
	out, errs, code = integrationsCmd(t, getenv, "update", "--all")
	if code != 0 || !strings.Contains(out, "Installed example_helpdesk 1.1.0") || !strings.Contains(out, "It replaces example_helpdesk 1.0.0") {
		t.Fatalf("update --all: %d %s %s", code, out, errs)
	}
	out, errs, code = integrationsCmd(t, getenv, "install", "example_helpdesk@1.0.0")
	if code != 0 || !strings.Contains(out, "1.0.0") {
		t.Fatalf("install an older version: %d %s %s", code, out, errs)
	}

	// Offline, search uses the index kept on this machine.
	m.Lock()
	m.Down = true
	m.Unlock()
	out, errs, code = integrationsCmd(t, getenv, "search")
	if code != 0 || !strings.Contains(out, "example_helpdesk") || !strings.Contains(errs, "kept on this machine") {
		t.Fatalf("offline search: %d %s %s", code, out, errs)
	}
	out, errs, code = integrationsCmd(t, getenv, "remove", "example_helpdesk")
	if code != 0 || !strings.Contains(out, "Removed example_helpdesk") {
		t.Fatalf("remove: %d %s %s", code, out, errs)
	}
	if out, _, _ := integrationsCmd(t, getenv, "list"); !strings.Contains(out, "No integrations") {
		t.Fatalf("list after remove: %s", out)
	}
}

func TestIntegrationsReplaceBundled(t *testing.T) {
	m := testmarket.New(t)
	m.PublishIndex(1, nil, m.Publish(t, testmarket.Module(t, "../../internal/connector/modules/ntfy", "9.0.0")))
	getenv := useMarket(t, m)
	out, errs, code := integrationsCmd(t, getenv, "install", "ntfy")
	if code != 0 || !strings.Contains(out, "takes the place of the ntfy") {
		t.Fatalf("install: %d %s %s", code, out, errs)
	}
	reg := knownConnectors(getenv("INCENTRU_STATE_DIR"), nil)
	if reg.Module("ntfy").Version != "9.0.0" || !reg.Verified("ntfy") {
		t.Fatal("the bundled ntfy was not replaced")
	}
	out, errs, code = integrationsCmd(t, getenv, "remove", "ntfy")
	if code != 0 || !strings.Contains(out, "that ships with incentru is used again") {
		t.Fatalf("remove: %d %s %s", code, out, errs)
	}
	if reg := knownConnectors(getenv("INCENTRU_STATE_DIR"), nil); reg.Module("ntfy").Version == "9.0.0" {
		t.Fatal("the bundled ntfy is not used again")
	}
}

func TestClientIntegrations(t *testing.T) {
	m := testmarket.New(t)
	v1 := m.Publish(t, testmarket.Module(t, helpdeskModule, "1.0.0"))
	v2 := m.Publish(t, testmarket.Module(t, helpdeskModule, "1.1.0"))
	m.PublishIndex(1, nil, v1)
	getenv := useMarket(t, m)
	ops := &nodeOps{directory: getenv("INCENTRU_STATE_DIR"), getenv: getenv, log: quietLog()}
	ctx := context.Background()

	v, err := ops.Integrations(ctx, false)
	if err != nil || v.Cached || len(v.Entries) != 1 || v.Entries[0].Latest != "1.0.0" || len(v.Entries[0].Tested) != 2 {
		t.Fatalf("view: %+v %v", v, err)
	}
	res, err := ops.InstallIntegration(ctx, "example_helpdesk", "")
	if err != nil || res.Version != "1.0.0" || !strings.HasPrefix(res.Message, "Example Helpdesk is installed and checked.") {
		t.Fatalf("install: %+v %v", res, err)
	}
	if logo, err := ops.IntegrationLogo(ctx, "example_helpdesk"); err != nil || v.Entries[0].Logo != "/api/integrations/example_helpdesk/logo" ||
		!bytes.Contains(logo, []byte("<svg")) {
		t.Fatalf("logo: %q %q %v", v.Entries[0].Logo, logo, err)
	}
	m.PublishIndex(2, nil, v2, v1)
	if v, _ := ops.Integrations(ctx, false); !v.Cached || v.Entries[0].Update != "" {
		t.Fatalf("kept index: %+v", v)
	}
	v, _ = ops.Integrations(ctx, true)
	if v.Serial != 2 || v.Entries[0].Installed != "1.0.0" || v.Entries[0].Update != "1.1.0" || v.Entries[0].Source != "marketplace" {
		t.Fatalf("refreshed: %+v", v)
	}
	infos, err := ops.Connectors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(infos, func(c client.ConnectorInfo) bool { return c.Key == "example_helpdesk" })
	if i < 0 || !infos[i].Verified || infos[i].Source != "marketplace" || infos[i].System != "Example Helpdesk" {
		t.Fatalf("connector info: %+v", infos)
	}
	match := testCompatibility(ops.directory, getenv, "example_helpdesk", []byte(`{"ok":true,"system_version":"26.0.9"}`))
	if line := compatibilityLine(match); !strings.Contains(line, "tested with Example Helpdesk 26.0.4 (pass), the closest") {
		t.Fatalf("compatibility: %s", line)
	}
	if _, err := ops.RemoveIntegration(ctx, "example_helpdesk"); err != nil {
		t.Fatal(err)
	}
}

// An install while the marketplace is down says so in plain words, with the cause as its detail.
func TestClientInstallUnreachable(t *testing.T) {
	m := testmarket.New(t)
	m.PublishIndex(1, nil, m.Publish(t, testmarket.Module(t, helpdeskModule, "1.0.0")))
	m.Down = true
	getenv := useMarket(t, m)
	ops := &nodeOps{directory: getenv("INCENTRU_STATE_DIR"), getenv: getenv, log: quietLog()}
	_, err := ops.InstallIntegration(context.Background(), "example_helpdesk", "")
	var p *client.Problem
	if !errors.As(err, &p) || p.Message != installUnreachable || p.Detail == "" {
		t.Fatalf("install: %#v", err)
	}
}

// An installed version the marketplace withdraws is reported, from the index kept on this
// machine, in the node's log and the Client's recommendations.
func TestWithdrawnInstalled(t *testing.T) {
	m := testmarket.New(t)
	v1 := m.Publish(t, testmarket.Module(t, helpdeskModule, "1.0.0"))
	m.PublishIndex(1, nil, v1)
	getenv := useMarket(t, m)
	state := getenv("INCENTRU_STATE_DIR")
	if _, errs, code := integrationsCmd(t, getenv, "install", "example_helpdesk"); code != 0 {
		t.Fatalf("install: %s", errs)
	}
	if got := withdrawnAdvice(state); len(got) != 0 {
		t.Fatalf("nothing is withdrawn yet: %v", got)
	}
	v2 := m.Publish(t, testmarket.Module(t, helpdeskModule, "1.1.0"))
	m.PublishIndex(2, map[string]string{"1.0.0": "It posted comments twice."}, v2, v1)
	if _, _, code := integrationsCmd(t, getenv, "search"); code != 0 {
		t.Fatal("search failed")
	}
	want := advice.Withdrawn{Key: "example_helpdesk", Name: "Example Helpdesk", Version: "1.0.0", Reason: "It posted comments twice."}
	if got := withdrawnAdvice(state); len(got) != 1 || got[0] != want {
		t.Fatalf("withdrawn: %v", got)
	}
	var logs bytes.Buffer
	knownConnectors(state, slog.New(slog.NewTextHandler(&logs, nil)))
	if !strings.Contains(logs.String(), "an installed integration was withdrawn") ||
		!strings.Contains(logs.String(), `next="incentru integrations update example_helpdesk"`) {
		t.Fatalf("log: %s", logs.String())
	}
}
