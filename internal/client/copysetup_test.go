// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/pairing"
)

// setupOps is a node whose setup is copied, or that takes one.
type setupOps struct {
	fakeOps
	file       string
	passphrase string
	imports    int
	on         bool // the import was asked to turn routines on
	refuse     error
	onImport   func()
	off        []string // the routines turned off
}

func (o *setupOps) ExportSetup(_ context.Context, passphrase string) (SetupFile, error) {
	o.passphrase = passphrase
	return SetupFile{Name: "x", Text: o.file}, nil
}

func (o *setupOps) ImportSetup(_ context.Context, file, passphrase string, preview, routinesOn bool) (ImportResult, error) {
	if o.refuse != nil {
		return ImportResult{}, o.refuse
	}
	o.imports++
	if o.onImport != nil {
		o.onImport()
	}
	o.file, o.passphrase, o.on = file, passphrase, routinesOn
	return ImportResult{SystemsAdded: []string{"crm"}, RoutinesKept: []string{"Weekly"}, RoutinesAdded: []ImportedRoutine{
		{ID: "morning", Name: "Morning", WasOn: true, On: true}, {ID: "stuck", Name: "Stuck", WasOn: true, On: true}, {ID: "monthly", Name: "Monthly"}}}, nil
}

func (o *setupOps) SetRoutineOn(_ context.Context, id string, on bool) (RoutineSummary, error) {
	if on || id == "stuck" {
		return RoutineSummary{}, errors.New("no")
	}
	o.off = append(o.off, id)
	return RoutineSummary{}, nil
}

func TestCopyingTheSetupToAServer(t *testing.T) {
	there, here := &setupOps{}, &setupOps{file: "sealed"}
	server, app := serverAndAppWith(t, there)
	app.s.ops = here
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	p := pair(t, server, app, full)
	copySetup := func(body string) (int, CopySetupResult, string) {
		w := app.do("POST", "/api/servers/"+p.ID+"/copy-setup", body, full)
		var res CopySetupResult
		_ = json.Unmarshal(w.Body.Bytes(), &res)
		return w.Code, res, w.Body.String()
	}

	code, res, text := copySetup(`{"stop_here":false}`)
	if code != 200 || there.imports != 1 || !there.on || there.file != "sealed" || !slices.Equal(res.SystemsAdded, []string{"crm"}) {
		t.Fatalf("copy: %d %s, server %+v", code, text, there)
	}
	if len(here.passphrase) < 40 || there.passphrase != here.passphrase || strings.Contains(text, here.passphrase) {
		t.Fatal("the passphrase is short, differs or reached the page")
	}
	if len(here.off) != 0 {
		t.Fatalf("turned off here without being asked: %v", here.off)
	}
	last := here.passphrase
	if code, res, text = copySetup(`{"stop_here":true}`); code != 200 || !slices.Equal(here.off, []string{"morning"}) ||
		!slices.Equal(res.Stopped, []string{"Morning"}) || !slices.Equal(res.NotStopped, []string{"Stuck"}) {
		t.Fatalf("copy and stop: %d %s, off %v", code, text, here.off)
	}
	if here.passphrase == last {
		t.Fatal("two copies used one passphrase")
	}

	// The page that asked closes while the server takes the setup: the routines still stop here.
	here.off = nil
	ctx, gone := context.WithCancel(t.Context())
	there.onImport = gone
	r := httptest.NewRequestWithContext(ctx, "POST", "/api/servers/"+p.ID+"/copy-setup", strings.NewReader(`{"stop_here":true}`))
	r.Host = app.host
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", full["Authorization"])
	app.s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	if !slices.Equal(here.off, []string{"morning"}) {
		t.Fatalf("the page closed during the copy: off %v", here.off)
	}
	there.onImport = nil

	// When the server takes nothing, nothing changes here.
	here.off = nil
	there.refuse = Problemf(http.StatusConflict, "no room")
	if code, _, text = copySetup(`{"stop_here":true}`); code != http.StatusBadGateway || !strings.Contains(text, "no room") || len(here.off) != 0 {
		t.Fatalf("a refused copy: %d %s, off %v", code, text, here.off)
	}
	there.refuse = nil
	here.file = strings.Repeat("a", maxImportBody)
	if code, _, _ = copySetup(`{"stop_here":true}`); code != http.StatusRequestEntityTooLarge || len(here.off) != 0 {
		t.Fatalf("a setup too large: %d", code)
	}
	here.file = "sealed"

	// An app that may only approve changes copies nothing, whatever this computer believes.
	imports := there.imports
	if _, err := server.pair.SetRights("Alex's laptop", pairing.RightsApprove); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the first answer tells the app of its rights
		if code, _, text = copySetup(`{"stop_here":true}`); code < 400 || there.imports != imports || len(here.off) != 0 {
			t.Fatalf("with approve-only rights: %d %s", code, text)
		}
	}
	if code != http.StatusForbidden {
		t.Fatalf("the app did not learn of its rights: %d %s", code, text)
	}
}

func TestWhatAPairedAppMayDoWithTheServersData(t *testing.T) {
	for route, want := range map[string]bool{"import": true, "export": false, "delete": false} {
		if got := allows(ScopeDevice, "POST", "/api/data/"+route); got != want {
			t.Errorf("a paired app: %s allowed %v", route, got)
		}
		if allows(ScopeDeviceApprovals, "POST", "/api/data/"+route) {
			t.Errorf("an app that only approves may %s", route)
		}
	}
	if allows(ScopeDevice, "POST", "/api/servers/x/copy-setup") {
		t.Error("a paired app may copy the server's setup on")
	}
}
