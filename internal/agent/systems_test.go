// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/pairing"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestNodeSystemsKeepsSettingsPrivate(t *testing.T) {
	c := chosenImport(t, stateDir(t))
	ref := c.Config["prefix"].(map[string]any)["secret_ref"].(string)
	c.Description = "private-description"
	c.Client = "private-client"
	c.Flows = []local.Flow{{To: "private-target"}}
	c.Classes = map[string]local.FieldClass{"private-field": {Description: "private-record"}}
	apps := []pairing.App{{Name: "Work app", Fingerprint: strings.Repeat("a", 52), Rights: "private-right"}}
	data := local.Data{Connections: []local.Connection{c, {ID: "z", Connector: "echo"}, {ID: "a", Connector: "missing"}, {ID: "b", Connector: "http"}}}
	m := nodeSystems(data, connector.Builtin(), apps)
	raw, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"mail.test", "hunter2-password", ref, "secret_ref", "prefix", "org_1", "private-description", "private-client", "private-target", "private-field", "private-record", "private-right"} {
		if bytes.Contains(raw, []byte(value)) {
			t.Errorf("sent a private value (%d bytes)", len(value))
		}
	}
	if !m.Told || len(m.Systems) != 4 || len(m.Integrations) != 2 || len(m.Apps) != 1 || m.Apps[0].Name != "Work app" || m.Apps[0].Fingerprint != apps[0].Fingerprint {
		t.Fatalf("report: %v", m)
	}
	if !slices.ContainsFunc(m.Systems, func(s *agentv2.NodeSystem) bool { return s.Id == c.ID && s.Name == c.Name && s.Integration == "echo" }) ||
		!slices.ContainsFunc(m.Systems, func(s *agentv2.NodeSystem) bool { return s.Id == "a" && s.Integration == "missing" }) {
		t.Fatal(m.Systems)
	}
	echo, http := m.Integrations[0], m.Integrations[1]
	if echo.Key != "echo" || echo.Version == "" || !slices.Equal(echo.Fields, []string{"message"}) || len(echo.Actions) != 1 || echo.Actions[0].Does != "look" || echo.Actions[0].Title != "Echo a message" {
		t.Fatal(echo)
	}
	if http.Key != "http" || len(http.Actions) != 1 || http.Actions[0].Does != "both" {
		t.Fatal(http)
	}
}

func TestNodeSystemsBoundsNamesAndCounts(t *testing.T) {
	data := local.Data{Connections: make([]local.Connection, 2001)}
	data.Connections[0].Name = "\xff" + strings.Repeat("ă", 220)
	m := nodeSystems(data, connector.Builtin(), make([]pairing.App, 501))
	if len(m.Systems) != 2000 || len(m.Apps) != 500 {
		t.Fatal("unexpected list sizes")
	}
	if name := systemLabel(data.Connections[0].Name); !utf8.ValidString(name) || utf8.RuneCountInString(name) != 200 {
		t.Fatal(name)
	}
}

func systemsMessage(t *testing.T, out chan *agentv2.AgentMessage) *agentv2.NodeSystems {
	t.Helper()
	select {
	case msg := <-out:
		if m := msg.GetNodeSystems(); m != nil {
			return m
		}
		t.Fatalf("unexpected message %v", msg)
	default:
		t.Fatal("no systems message")
	}
	return nil
}

func TestNodeSystemsChoiceAndRetry(t *testing.T) {
	dir := stateDir(t)
	c := chosenImport(t, dir)
	store, err := local.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	save := func(on bool, conns ...local.Connection) {
		t.Helper()
		data := local.Data{Connections: conns, Settings: local.Settings{TellSystems: &local.TellSystems{Org: "org_1", On: on}}}
		if err := store.Save(data); err != nil {
			t.Fatal(err)
		}
	}
	builds := 0
	cfg := &SystemsConfig{
		Told: func(d local.Data, org string) bool {
			v := d.Settings.TellSystems
			return v != nil && org == v.Org && v.On
		},
		Installed: func() *connector.Registry { builds++; return connector.Builtin() },
		Apps:      func() []pairing.App { return []pairing.App{{Name: "Secret app"}} },
	}
	a, out := keyHolder(t, "agt_1", Config{StateDir: dir, Systems: cfg})
	a.state.OrgID = "org_1"
	now := time.Now()
	check := func(seconds int, force bool) { a.maybeSendSystems(now.Add(time.Duration(seconds)*time.Second), force) }
	off := func() {
		t.Helper()
		raw, err := proto.Marshal(systemsMessage(t, out))
		if err != nil || len(raw) != 0 {
			t.Fatal("off sent details", err)
		}
	}
	check(0, true)
	off()
	check(10, false)
	if builds != 0 || len(out) != 0 {
		t.Fatal("read or sent details while off")
	}
	save(true, c)
	check(20, false)
	if len(out) != 0 {
		t.Fatal("sent within a minute")
	}
	check(60, false)
	if m := systemsMessage(t, out); !m.Told || len(m.Systems) != 1 {
		t.Fatal(m)
	}
	check(61, true)
	systemsMessage(t, out)
	check(71, false)
	if builds != 2 || len(out) != 0 {
		t.Fatal("unchanged list rebuilt or sent")
	}
	save(false, c)
	check(81, false)
	off()
	save(true, c)
	a.out = nil
	check(141, false)
	a.out = out
	check(151, false)
	systemsMessage(t, out)
	c.Config["hidden"] = "a changed setting"
	save(true, c)
	check(211, false)
	if len(out) != 0 {
		t.Fatal("a settings change sent another list")
	}
	save(true)
	check(221, false)
	if m := systemsMessage(t, out); !m.Told || len(m.Systems)+len(m.Integrations) != 0 {
		t.Fatal(m)
	}
	appDir := filepath.Join(dir, pairing.ServerDir)
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "apps.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Apps = func() []pairing.App { return nil }
	check(281, false)
	if m := systemsMessage(t, out); len(m.Apps) != 0 || !m.Told {
		t.Fatal(m)
	}
	if err := os.WriteFile(store.Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(300, false)
	if len(out) != 0 {
		t.Fatal("unreadable settings replaced the list")
	}

	// A choice changed during a slow integration check takes precedence.
	save(true, c)
	cfg.Installed = func() *connector.Registry {
		save(false, c)
		return connector.Builtin()
	}
	check(360, false)
	if len(out) != 0 {
		t.Fatal("sent names after the owner turned sharing off")
	}
	check(370, false)
	off()
}

func TestNodeSystemsReadsUpdatedIntegration(t *testing.T) {
	dir := stateDir(t)
	store, err := local.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const key = "example_helpdesk"
	if err := store.Save(local.Data{Connections: []local.Connection{{ID: "help", Connector: key}}}); err != nil {
		t.Fatal(err)
	}
	from := filepath.Join("..", "connector", "testdata", "modules", key)
	install := func(version string, add bool) {
		t.Helper()
		src := t.TempDir()
		for _, name := range []string{"connector.json", "logo.svg"} {
			raw, err := os.ReadFile(filepath.Join(from, name))
			if err != nil {
				t.Fatal(err)
			}
			if name == "connector.json" {
				var m map[string]any
				if err := json.Unmarshal(raw, &m); err != nil {
					t.Fatal(err)
				}
				m["version"] = version
				if add {
					actions := m["actions"].(map[string]any)
					actions["more_tickets"] = actions["list_tickets"]
					schema := actions["more_tickets"].(map[string]any)["output_schema"].(map[string]any)
					schema["properties"].(map[string]any)["total"] = map[string]any{"type": "integer"}
				}
				raw, err = json.Marshal(m)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(src, name), raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, problems, err := integrations.InstallDev(integrations.Dir(dir), src); err != nil {
			t.Fatalf("%v: %v", err, problems)
		}
	}
	cfg := &SystemsConfig{
		Told: func(local.Data, string) bool { return true },
		Installed: func() *connector.Registry {
			installed, errs := integrations.Load(integrations.Dir(dir), nil)
			if len(installed) != 1 || len(errs) != 0 {
				t.Fatal(errs)
			}
			r, _ := connector.Builtin().With(installed[0].Connector)
			return r
		},
	}
	install("1.0.0", false)
	a, out := keyHolder(t, "agt_1", Config{StateDir: dir, Systems: cfg})
	a.state.OrgID = "org_1"
	now := time.Now()
	a.maybeSendSystems(now, true)
	first := systemsMessage(t, out).Integrations[0]
	if first.Version != "1.0.0" || !slices.ContainsFunc(first.Actions, func(a *agentv2.SystemAction) bool { return a.Does == "change" }) {
		t.Fatal(first)
	}
	install("1.1.0", true)
	a.maybeSendSystems(now.Add(time.Minute), false)
	next := systemsMessage(t, out).Integrations[0]
	if next.Version != "1.1.0" || !slices.Contains(next.Fields, "total") || len(next.Actions) != len(first.Actions)+1 || !slices.ContainsFunc(next.Actions, func(a *agentv2.SystemAction) bool { return a.Key == "more_tickets" && a.Does == "look" }) {
		t.Fatal(next)
	}
}
