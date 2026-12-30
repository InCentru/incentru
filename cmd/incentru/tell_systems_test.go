// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/service"
)

func TestOnlyTheServersOwnFolderSharesSystemsByDefault(t *testing.T) {
	own := t.TempDir()
	dir := service.StateDirFor(runtime.GOOS)
	getenv := func(string) string { return "" }
	container := func(key string) string {
		if key == "INCENTRU_CONTAINER" {
			return "1"
		}
		return ""
	}
	if !isServer(own, container) {
		t.Error("a container is a server")
	}
	was, wasUnit := systemService, packagedUnit
	t.Cleanup(func() { systemService, packagedUnit = was, wasUnit })
	packagedUnit = filepath.Join(own, "incentru.service")
	for _, installed := range []bool{false, true} {
		systemService = func() (bool, bool) { return installed, false }
		if isServer(own, getenv) {
			t.Error("a personal folder is private")
		}
		if runtime.GOOS == "linux" && isServer(dir, getenv) != installed {
			t.Errorf("service installed: %t", installed)
		}
	}
	systemService = func() (bool, bool) { return false, false }
	if err := os.WriteFile(packagedUnit, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if isServer(own, getenv) {
		t.Error("a personal folder is private next to an installed package")
	}
	if runtime.GOOS == "linux" && !isServer(dir, getenv) {
		t.Error("the packaged service's folder is a server's")
	}
	cfg := systemsConfig(own, false, locks.Locks{Connectors: &[]string{"echo"}})
	if cfg.Apps != nil || cfg.Told(local.Data{}, "org") {
		t.Fatal("personal computer shared by default")
	}
	if _, ok := cfg.Installed().Get("http"); ok {
		t.Error("reported a locked integration")
	}
	server := systemsConfig(own, true, locks.Locks{})
	if server.Apps == nil || !server.Told(local.Data{}, "org") {
		t.Fatal("server default off")
	}
	data := local.Data{}
	data.Settings.TellSystems = &local.TellSystems{Org: "other", On: true}
	if cfg.Told(data, "org") || !cfg.Told(data, "other") {
		t.Fatal("choice crossed organisations")
	}
	data.Settings.TellSystems.On = false
	if !server.Told(data, "org") || server.Told(data, "other") {
		t.Fatal("server ignored the organisation choice")
	}
}

func TestOrganisationSystemsSetting(t *testing.T) {
	if code, _, errOut := invoke(t, standaloneEnv(t), "settings", "organisation-systems", "on"); code == 0 || !strings.Contains(errOut, "Join an organisation first") {
		t.Fatal(code, errOut)
	}
	ops, env := enrolledOps(t)
	check := func(want string, args ...string) {
		t.Helper()
		code, out, errOut := invoke(t, env, append([]string{"settings"}, args...)...)
		if code != 0 || !strings.Contains(out, "organisation-systems: "+want+"\n") {
			t.Fatal(code, out, errOut)
		}
	}
	check("off", "organisation-systems")
	check("on", "organisation-systems", "on")
	check("on")
	if v, err := ops.Node(t.Context()); err != nil || !v.SystemsTold {
		t.Fatal(v, err)
	}
	if v, err := ops.SetNodeSystems(t.Context(), false); err != nil || v.SystemsTold {
		t.Fatal(v, err)
	}
	check("off", "organisation-systems")
	env["INCENTRU_CONTAINER"] = "1"
	check("off", "organisation-systems", "off")
	check("off", "organisation-systems")
}
