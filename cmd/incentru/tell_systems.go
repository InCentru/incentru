// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/service"
)

// packagedUnit is the unit file the deb and rpm packages install.
var packagedUnit = "/usr/lib/systemd/system/incentru.service"

// isServer reports whether incentru looks after dir as a server: in a container, or as the
// installed system service in its own folder. A personal folder stays private even on a computer that also runs a service.
func isServer(dir string, getenv func(string) string) bool {
	if inContainer(getenv) {
		return true
	}
	if filepath.Clean(dir) != service.StateDirFor(runtime.GOOS) {
		return false
	}
	if runtime.GOOS != "linux" {
		return serverInstalledHere()
	}
	if installed, _ := systemService(); installed {
		return true
	}
	// The packages install their unit on a desktop too, so it only identifies a server
	// together with the service's own folder, checked above.
	_, err := os.Stat(packagedUnit)
	return err == nil
}

// tellsSystems reports whether this machine tells org about its systems: what was chosen for that
// organisation, or else yes for a server only.
func tellsSystems(data local.Data, org string, server bool) bool {
	if org == "" {
		return false
	}
	if choice := data.Settings.TellSystems; choice != nil && choice.Org == org {
		return choice.On
	}
	return server
}

func saveTellSystems(dir, org string, on bool) error {
	store, err := local.Open(dir)
	if err != nil {
		return err
	}
	data, err := store.Load()
	if err != nil {
		return err
	}
	data.Settings.TellSystems = &local.TellSystems{Org: org, On: on}
	return store.Save(data)
}

func systemsConfig(dir string, server bool, inForce locks.Locks) *agent.SystemsConfig {
	cfg := &agent.SystemsConfig{
		Told: func(data local.Data, org string) bool { return tellsSystems(data, org, server) },
		Installed: func() *connector.Registry {
			reg := knownConnectors(dir, nil)
			if inForce.Connectors != nil {
				return reg.Only(*inForce.Connectors)
			}
			return reg
		},
	}
	if server {
		cfg.Apps = func() []pairing.App {
			info, _ := pairing.ReadServer(dir)
			return info.Apps
		}
	}
	return cfg
}

func systemsNotice(on, server bool) string {
	if on && server {
		return "This server sends system names, integration details, and paired app names and key fingerprints to the organisation. To stop, run 'incentru settings organisation-systems off'."
	}
	if on {
		return "This computer sends system names and integration details to the organisation. To stop, run 'incentru settings organisation-systems off'."
	}
	return "Sharing local system names for rules is off. To share them with the organisation, run 'incentru settings organisation-systems on'."
}
