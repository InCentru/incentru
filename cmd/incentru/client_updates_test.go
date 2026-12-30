// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/integrations/testmarket"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/marketplace"
)

const bundledModules = "../../internal/connector/modules/"

func updateOps(t *testing.T, m *testmarket.Market) (*nodeOps, func(string) string) {
	getenv := useMarket(t, m)
	return &nodeOps{directory: getenv("INCENTRU_STATE_DIR"), explicitDir: true, getenv: getenv, log: quietLog()}, getenv
}

// finished waits for the run to be done.
func finished(t *testing.T, ops *nodeOps) client.UpdateRun {
	t.Helper()
	for range 600 {
		if r, _ := ops.UpdateRun(context.Background()); r.State == client.UpdateDone {
			return r
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the run does not end")
	return client.UpdateRun{}
}

func keysOf(list []client.UpdateOffer) string {
	var out []string
	for _, o := range list {
		out = append(out, o.Key+" "+o.To)
	}
	return strings.Join(out, ", ")
}

func TestUpdateEverything(t *testing.T) {
	m := testmarket.New(t)
	bundled := func(key, version string) testmarket.Published {
		return m.Publish(t, testmarket.Module(t, bundledModules+key, version))
	}
	ntfy, gitea, matrix := bundled("ntfy", "9.0.0"), bundled("gitea", "9.1.0"), bundled("matrix", "9.2.0")
	jira := m.PublishWith(t, testmarket.Module(t, bundledModules+"jira", "9.3.0"), func(r *marketplace.Release) { r.Language = contract.LanguageVersion + 1 })
	oldRedmine, redmine := bundled("redmine", "9.4.0"), bundled("redmine", "9.5.0")
	helpdesk := m.Publish(t, testmarket.Module(t, helpdeskModule, "1.0.0"))
	folder := testmarket.Module(t, helpdeskModule, "0.1.0")
	folder["connector.json"].Data = []byte(strings.Replace(string(folder["connector.json"].Data), `"example_helpdesk"`, `"example_folder"`, 1))
	newFolder := testmarket.Module(t, helpdeskModule, "9.6.0")
	newFolder["connector.json"].Data = []byte(strings.Replace(string(newFolder["connector.json"].Data), `"example_helpdesk"`, `"example_folder"`, 1))
	inMarket := m.Publish(t, newFolder)
	all := []testmarket.Published{ntfy, gitea, matrix, jira, redmine, oldRedmine, helpdesk, inMarket}
	m.PublishIndex(1, nil, all...)
	ops, getenv := updateOps(t, m)
	ctx := t.Context()

	dev := t.TempDir()
	for name, f := range folder {
		if err := os.WriteFile(filepath.Join(dev, name), f.Data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"example_helpdesk"}, {"redmine@9.4.0"}, {"--dev", dev}} {
		if out, errs, code := integrationsCmd(t, getenv, append([]string{"install"}, args...)...); code != 0 {
			t.Fatalf("install %v: %s %s", args, out, errs)
		}
	}
	// A system that uses one of them, and one that uses another.
	var tests atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		tests.Add(1)
		http.Error(w, "out of order", http.StatusInternalServerError)
	}))
	defer target.Close()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "alerts", Connector: "ntfy", Set: map[string]any{"base_url": target.URL}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "echo", Connector: "echo"}); err != nil {
		t.Fatal(err)
	}
	tests.Store(0)

	// The installed helpdesk is withdrawn, and what the market serves for matrix is not what it signed.
	m.PublishIndex(2, map[string]string{"1.0.0": "It posted comments twice."}, all...)
	m.Lock()
	m.Bundles[matrix.Release.Bundle.Name] = ntfy.Bundle
	m.Unlock()
	v, err := ops.IntegrationUpdates(ctx, true)
	uses := func(key string) local.Data { return local.Data{Connections: []local.Connection{{Connector: key}}} }
	if w := withdrawnInUse(ops.directory, uses("example_helpdesk")); len(w) != 1 || w[0].Version != "1.0.0" || w[0].Reason != "It posted comments twice." {
		t.Errorf("withdrawn: %+v", w)
	}
	if w := withdrawnInUse(ops.directory, uses("jira")); len(w) != 0 {
		t.Errorf("withdrawn, but no system uses it: %+v", w)
	}
	if err != nil || keysOf(v.Offers) != "gitea 9.1.0, matrix 9.2.0, ntfy 9.0.0" || strings.Join(v.Offers[2].Systems, " ") != "alerts" {
		t.Fatalf("offers: %+v %v", v, err)
	}
	why := map[string]string{}
	for _, s := range v.Stays {
		why[s.Key] = s.Why + " " + s.Newer + s.Reason
	}
	if len(why) != 3 || why["jira"] != "needs_newer 9.3.0" || why["redmine"] != "chosen 9.5.0" || why["example_helpdesk"] != "withdrawn It posted comments twice." {
		t.Fatalf("stays: %v", why)
	}

	// The window closes as soon as it has asked, and a second press starts nothing.
	window, closeWindow := context.WithCancel(ctx)
	if r, err := ops.UpdateIntegrations(window, ""); err != nil || r.State != client.UpdateRunning {
		t.Fatalf("start: %+v %v", r, err)
	}
	closeWindow()
	if r, err := ops.UpdateIntegrations(ctx, "ntfy"); err != nil || r.State == client.UpdateDone {
		t.Fatalf("a second press: %+v %v", r, err)
	}
	r := finished(t, ops)
	if keysOf(r.Done) != "gitea 9.1.0, ntfy 9.0.0" || len(r.Failed) != 1 || r.Failed[0].Key != "matrix" || r.Failed[0].Message != installNotVerified || r.Failed[0].Detail == "" {
		t.Fatalf("run: %+v", r)
	}
	if strings.Join(r.Broken, " ") != "alerts" || ops.tests["alerts"].Works || ops.tests["echo"].Works {
		t.Fatalf("tested: %+v %+v", r.Broken, ops.tests)
	}
	if n := tests.Load(); n == 0 {
		t.Fatal("the system was not tested")
	}
	reg := knownConnectors(ops.directory, nil)
	for key, want := range map[string]string{"ntfy": "9.0.0", "gitea": "9.1.0", "redmine": "9.4.0", "example_folder": "0.1.0",
		"matrix": connector.Builtin().Module("matrix").Version, "jira": connector.Builtin().Module("jira").Version} {
		if got := reg.Module(key).Version; got != want {
			t.Errorf("%s: %s is used, want %s", key, got, want)
		}
	}

	// Trying it again without a connection leaves it among those that failed.
	m.Lock()
	m.Down = true
	m.Unlock()
	if _, err := ops.UpdateIntegrations(ctx, "matrix"); err != nil {
		t.Fatal(err)
	}
	if r := finished(t, ops); len(r.Done) != 2 || len(r.Failed) != 1 || r.Failed[0].Message != installUnreachable || r.Problem != "" {
		t.Fatalf("again without a connection: %+v", r)
	}

	// Trying the one that failed again keeps what was done.
	m.Lock()
	m.Down = false
	m.Bundles[matrix.Release.Bundle.Name] = matrix.Bundle
	m.Unlock()
	if _, err := ops.UpdateIntegrations(ctx, "matrix"); err != nil {
		t.Fatal(err)
	}
	if r := finished(t, ops); keysOf(r.Done) != "gitea 9.1.0, ntfy 9.0.0, matrix 9.2.0" || len(r.Failed) != 0 {
		t.Fatalf("again: %+v", r)
	}
	if v, _ := ops.IntegrationUpdates(ctx, false); len(v.Offers) != 0 {
		t.Fatalf("still on offer: %+v", v.Offers)
	}
	_ = ops.ForgetUpdateRun(ctx)
	if r, _ := ops.UpdateRun(ctx); r.State != "" {
		t.Fatalf("not forgotten: %+v", r)
	}
}

// With no connection nothing changes, and it is said once.
func TestUpdateEverythingWithoutTheMarketplace(t *testing.T) {
	m := testmarket.New(t)
	m.PublishIndex(1, nil, m.Publish(t, testmarket.Module(t, bundledModules+"ntfy", "9.0.0")))
	ops, _ := updateOps(t, m)
	if v, err := ops.IntegrationUpdates(t.Context(), false); err != nil || len(v.Offers) != 1 {
		t.Fatalf("offers: %+v %v", v, err)
	}
	m.Lock()
	m.Down = true
	m.Unlock()
	if v, err := ops.IntegrationUpdates(t.Context(), true); err != nil || v.Problem != installUnreachable || len(v.Offers) != 1 {
		t.Fatalf("offers without a connection: %+v %v", v, err)
	}
	if _, err := ops.UpdateIntegrations(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if r := finished(t, ops); r.Problem != installUnreachable || len(r.Failed) != 0 || len(r.Done) != 0 {
		t.Fatalf("run: %+v", r)
	}
}

// An update of incentru may ship a newer or an older copy than the installed one: the newer is used,
// except for a version asked for by its number, and never one that was withdrawn.
func TestTheNewerOfInstalledAndBundledIsUsed(t *testing.T) {
	ships := connector.Builtin().Module("ntfy").Version
	for name, c := range map[string]struct {
		install, version string
		withdrawn        bool
		used, list       string
	}{
		"ships newer":      {"ntfy", "0.9.0", false, ships, "not used: the " + ships + " that ships with incentru is newer"},
		"ships older":      {"ntfy", "9.0.0", false, "9.0.0", "used: newer than the " + ships + " that ships with incentru"},
		"by its number":    {"ntfy@0.9.0", "0.9.0", false, "0.9.0", "because you asked for this version"},
		"withdrawn":        {"ntfy", "9.0.0", true, ships, "withdrawn: It failed.; not used"},
		"asked, withdrawn": {"ntfy@9.0.0", "9.0.0", true, ships, "withdrawn: It failed.; not used"},
	} {
		t.Run(name, func(t *testing.T) {
			m := testmarket.New(t)
			p := m.Publish(t, testmarket.Module(t, bundledModules+"ntfy", c.version))
			m.PublishIndex(1, nil, p)
			ops, getenv := updateOps(t, m)
			if _, errs, code := integrationsCmd(t, getenv, "install", c.install); code != 0 {
				t.Fatal(errs)
			}
			if c.withdrawn {
				m.PublishIndex(2, map[string]string{c.version: "It failed."}, p)
				if _, _, err := marketSource(ops.directory, getenv).Index(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if got := knownConnectors(ops.directory, nil).Module("ntfy").Version; got != c.used {
				t.Errorf("%s is used, want %s", got, c.used)
			}
			if out, _, _ := integrationsCmd(t, getenv, "list"); !strings.Contains(out, c.list) {
				t.Errorf("list: %s", out)
			}
			v, err := ops.Integrations(t.Context(), false)
			if err != nil || v.Entries[0].Current != c.used || !strings.Contains(v.Entries[0].Why, c.used) || v.Entries[0].Withdrawn != "" {
				t.Errorf("the app: %+v %v", v.Entries, err)
			}
			if got := withdrawnAdvice(ops.directory); len(got) != 0 {
				t.Errorf("advice about a version that is not used: %v", got)
			}
		})
	}
}

// The command updates what it lists, also what ships with incentru, and names what stays.
func TestUpdateAllTakesWhatUpdateLists(t *testing.T) {
	m := testmarket.New(t)
	ntfy := m.Publish(t, testmarket.Module(t, bundledModules+"ntfy", "9.0.0"))
	gitea := m.Publish(t, testmarket.Module(t, bundledModules+"gitea", "9.1.0"))
	next := m.PublishWith(t, testmarket.Module(t, bundledModules+"jira", "9.3.0"), func(r *marketplace.Release) { r.Contract = contract.Version + 1 })
	m.PublishIndex(1, nil, ntfy, gitea, next)
	getenv := useMarket(t, m)
	const stays = "9.3.0 needs a newer incentru"
	out, errs, code := integrationsCmd(t, getenv, "update")
	if code != 0 || !strings.Contains(out, "9.0.0") || !strings.Contains(out, "9.1.0") || !strings.Contains(out, stays) {
		t.Fatalf("update: %d %s %s", code, out, errs)
	}
	m.Lock()
	m.Bundles[gitea.Release.Bundle.Name] = ntfy.Bundle
	m.Unlock()
	out, errs, code = integrationsCmd(t, getenv, "update", "--all")
	if code != 1 || !strings.Contains(out, "Installed ntfy 9.0.0") || !strings.Contains(errs, "gitea") || !strings.Contains(out, stays) || strings.Count(out, "Restart a running node") != 1 {
		t.Fatalf("update --all: %d %s %s", code, out, errs)
	}
	if _, ok := integrations.Read(integrations.Dir(getenv("INCENTRU_STATE_DIR")), "gitea"); ok {
		t.Fatal("an integration that failed its checks was installed")
	}
}

// Asking by its number for the version that is installed already puts it in use again, and says what
// picks that up.
func TestAskingForTheInstalledVersionByItsNumber(t *testing.T) {
	m := testmarket.New(t)
	m.PublishIndex(1, nil, m.Publish(t, testmarket.Module(t, bundledModules+"ntfy", "0.9.0")))
	ops, getenv := updateOps(t, m)
	ships := connector.Builtin().Module("ntfy").Version
	for _, c := range []struct {
		args         string
		used, says   string
		needsRestart bool
	}{
		{"install ntfy", ships, "It is not used", false},
		{"install ntfy@0.9.0", "0.9.0", "already installed. It stays", true},
		{"install ntfy@0.9.0", "0.9.0", "already installed. It stays", false},
		{"update ntfy", ships, "already installed. It is not used", true},
	} {
		out, errs, code := integrationsCmd(t, getenv, strings.Fields(c.args)...)
		if code != 0 || !strings.Contains(out, c.says) || strings.Contains(out, "Restart a running node") != c.needsRestart {
			t.Errorf("%s: %d %s %s", c.args, code, out, errs)
		}
		if got := knownConnectors(ops.directory, nil).Module("ntfy").Version; got != c.used {
			t.Errorf("%s: %s is used, want %s", c.args, got, c.used)
		}
	}
}
