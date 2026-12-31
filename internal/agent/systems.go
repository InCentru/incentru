// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/pairing"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// SystemsConfig lets a node that declares "rules" report its local systems.
// Installed reads the integrations on disk, including updates since startup.
type SystemsConfig struct {
	Told      func(local.Data, string) bool
	Installed func() *connector.Registry
	Apps      func() []pairing.App // nil on a personal computer
}

func systemLabel(s string) string {
	r := []rune(strings.ToValidUTF8(s, "�"))
	return string(r[:min(len(r), 200)])
}

// nodeSystems copies only the identifiers and names needed to write rules. Field names
// come from the module alone. A connection's own schema can contain customer data.
func nodeSystems(data local.Data, reg *connector.Registry, apps []pairing.App) *agentv2.NodeSystems {
	m := &agentv2.NodeSystems{Told: true}
	for _, c := range data.Connections {
		m.Systems = append(m.Systems, &agentv2.NodeSystem{Id: c.ID, Name: systemLabel(c.Name), Integration: c.Connector})
	}
	slices.SortFunc(m.Systems, func(a, b *agentv2.NodeSystem) int { return cmp.Compare(a.Id, b.Id) })
	m.Systems = m.Systems[:min(len(m.Systems), 2000)]
	keys := map[string]bool{}
	for _, s := range m.Systems {
		keys[s.Integration] = true
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		c, ok := reg.Get(key)
		if !ok {
			continue
		}
		man, mod := c.Manifest(), reg.Module(key)
		in := &agentv2.SystemIntegration{Key: key, Version: man.Version, Fields: slices.Sorted(maps.Keys(connector.ModuleFields(mod)))}
		for _, act := range man.Actions {
			does := contract.DoesChange
			if act.ReadOnly {
				does = contract.DoesLook
			} else if connector.EitherWay(c, act) {
				does = contract.DoesBoth
			}
			var title string
			if mod != nil && mod.Actions[act.Key] != nil {
				title = mod.Actions[act.Key].Title
			}
			in.Actions = append(in.Actions, &agentv2.SystemAction{Key: act.Key, Title: systemLabel(title), Does: string(does)})
		}
		slices.SortFunc(in.Actions, func(a, b *agentv2.SystemAction) int { return cmp.Compare(a.Key, b.Key) })
		m.Integrations = append(m.Integrations, in)
	}
	for _, app := range apps {
		m.Apps = append(m.Apps, &agentv2.PairedApp{Fingerprint: app.Fingerprint, Name: systemLabel(app.Name)})
	}
	slices.SortFunc(m.Apps, func(a, b *agentv2.PairedApp) int { return cmp.Compare(a.Fingerprint, b.Fingerprint) })
	m.Apps = m.Apps[:min(len(m.Apps), 500)]
	return m
}

type systemsTracker struct {
	checked, built, sent time.Time
	seen                 map[string]fileStamp
	last                 []byte
}

// SystemsChanged reports whether the machine's integrations, connections or apps
// have changed since the caller took this snapshot.
func SystemsChanged(dir string) func() bool {
	before := systemsStamps(dir)
	return func() bool { return !maps.Equal(before, systemsStamps(dir)) }
}

func systemsStamps(dir string) map[string]fileStamp {
	seen := map[string]fileStamp{}
	watch := func(path string) { seen[path] = stamp(path) }
	watch(filepath.Join(dir, local.DataFile))
	watch(filepath.Join(dir, pairing.ServerDir, "apps.json"))
	watch(filepath.Join(dir, pairing.ServerDir, "name"))
	watch(integrations.CacheDir(dir))
	base := integrations.Dir(dir)
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		if e.IsDir() {
			path := filepath.Join(base, e.Name())
			watch(path)
			watch(filepath.Join(path, integrations.InstalledFile))
		}
	}
	return seen
}

// maybeSendSystems replaces the list on every Welcome. Between Welcomes it checks
// for changes every ten seconds and rechecks even unchanged files once an hour.
func (a *Agent) maybeSendSystems(now time.Time, force bool) {
	cfg, dir := a.cfg.Systems, a.cfg.StateDir
	if cfg == nil || dir == "" {
		return
	}
	t := &a.systems
	if force {
		*t = systemsTracker{}
	}
	if !force && now.Sub(t.checked) < 10*time.Second {
		return
	}
	t.checked = now
	seen := systemsStamps(dir)
	if maps.Equal(t.seen, seen) && now.Sub(t.built) < time.Hour {
		return
	}
	a.mu.Lock()
	org := a.state.OrgID
	a.mu.Unlock()
	store, err := local.Open(dir)
	if err != nil {
		a.log.Warn("cannot open the local systems", "error", err)
		return
	}
	data, err := store.Load()
	if err != nil {
		a.log.Warn("cannot read the local systems", "error", err)
		return
	}
	m := &agentv2.NodeSystems{}
	if org != "" && cfg.Told(data, org) {
		if !t.sent.IsZero() && now.Sub(t.sent) < time.Minute {
			return
		}
		var apps []pairing.App
		if cfg.Apps != nil {
			apps = cfg.Apps()
		}
		m = nodeSystems(data, cfg.Installed(), apps)
		// Verifying installed integrations can take time. If the owner changed
		// their choice in the meantime, read it again before sharing any names.
		if stamp(store.Path()) != seen[store.Path()] {
			return
		}
		omitted := 0
		if proto.Size(m) > 3<<20 {
			for _, in := range m.Integrations {
				omitted += len(in.Fields)
				in.Fields = nil
			}
		}
		if omitted > 0 || len(data.Connections) > len(m.Systems) || len(apps) > len(m.Apps) {
			a.log.Warn("the list of local systems leaves some items out", "systems", len(data.Connections)-len(m.Systems), "apps", len(apps)-len(m.Apps), "fields", omitted)
		}
	}
	msg := &agentv2.AgentMessage{Kind: &agentv2.AgentMessage_NodeSystems{NodeSystems: m}}
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(msg)
	if err != nil || len(raw) > 4<<20 {
		a.log.Warn("cannot encode the list of local systems", "bytes", len(raw), "error", err)
		return
	}
	if !bytes.Equal(raw, t.last) {
		if !a.send(msg) {
			return
		}
		t.last, t.sent = raw, now
	}
	t.seen, t.built = seen, now
}
