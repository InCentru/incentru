// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
)

const testPassphrase = "correct horse battery"

// setUpComputer gives ops a system with a secret, a masking choice for it, a local model with
// an API key, another address for the Client and a lock of the person's own.
func setUpComputer(t *testing.T, ops *nodeOps) local.Connection {
	t.Helper()
	ctx := context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "crm", Connector: "echo",
		Set: map[string]any{"note": "kept"}, Secrets: map[string]string{"prefix": "s3cret-value:"}}); err != nil {
		t.Fatal(err)
	}
	store, data, err := ops.open()
	if err != nil {
		t.Fatal(err)
	}
	c := data.Connections[0]
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	data.Settings.Masking = &local.Masking{Level: "masked",
		Exceptions: []local.Exception{{Field: "email", ConnectionID: c.ID, Rule: "plain"}}}
	m := &local.LocalModel{URL: "http://127.0.0.1:11434/v1", Model: "example-model"}
	if err := local.SetLocalModelKey(env, m, "model-key-123"); err != nil {
		t.Fatal(err)
	}
	data.Settings.LocalModel, data.Settings.ClientHost = m, "0.0.0.0"
	if err := store.Save(data); err != nil {
		t.Fatal(err)
	}
	if err := locks.SaveUser(ops.directory, locks.Locks{ReadOnly: true, ApproveChanges: true}); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSetupFileMovesTheSetupToAnotherComputer(t *testing.T) {
	ctx := context.Background()
	a, b := testOps(t, nil), testOps(t, nil)
	c := setUpComputer(t, a)
	archive := "activity-until-2026-01-03.log"
	if err := os.WriteFile(filepath.Join(a.directory, archive), []byte("evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := a.ExportSetup(ctx, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(file.Name, ".incentru") || strings.Contains(file.Text, "s3cret-value") ||
		strings.Contains(file.Text, "model-key-123") {
		t.Fatalf("setup file %s shows a secret or has the wrong name", file.Name)
	}

	if _, err := b.ImportSetup(ctx, file.Text, "a wrong passphrase", true, false); err == nil {
		t.Fatal("a wrong passphrase opened the file")
	}
	pre, err := b.ImportSetup(ctx, file.Text, testPassphrase, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pre.SystemsAdded, []string{"crm"}) || !pre.Settings {
		t.Fatalf("preview: %+v", pre)
	}
	if _, data, _ := b.open(); len(data.Connections) != 0 {
		t.Fatal("the preview wrote the connection")
	}

	res, err := b.ImportSetup(ctx, file.Text, testPassphrase, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.directory, archive)); !os.IsNotExist(err) {
		t.Fatal("the setup moved a log")
	}
	if !slices.Equal(res.SystemsAdded, []string{"crm"}) || !res.Settings || !res.SafetyRules {
		t.Fatalf("import: %+v", res)
	}
	store, data, err := b.open()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Connections) != 1 || data.Connections[0].ID != c.ID {
		t.Fatalf("connections: %+v", data.Connections)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	_, value, err := env.Get(data.Connections[0].Config["prefix"].(map[string]any)["secret_ref"].(string))
	if err != nil || value != "s3cret-value:" {
		t.Fatalf("the secret opens to %q, %v", value, err)
	}
	keyA, _ := os.ReadFile(filepath.Join(a.directory, local.KeyFile))
	keyB, _ := os.ReadFile(filepath.Join(b.directory, local.KeyFile))
	if bytes.Equal(keyA, keyB) {
		t.Fatal("the local key moved with the setup")
	}
	s := data.Settings
	if s.Masking == nil || len(s.Masking.Exceptions) != 1 || s.ClientHost != "" || s.FirstRun != "closed" {
		t.Fatalf("settings: %+v", s)
	}
	if key, err := s.LocalModel.Key(env); err != nil || key != "model-key-123" {
		t.Fatalf("local model key %q, %v", key, err)
	}
	if l, err := locks.LoadUser(b.directory); err != nil || !l.ReadOnly {
		t.Fatalf("own locks %+v, %v", l, err)
	}
}

func TestImportLeavesSystemsAlreadyHere(t *testing.T) {
	ctx := context.Background()
	a, b := testOps(t, nil), testOps(t, nil)
	setUpComputer(t, a)
	if _, err := b.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "crm", Connector: "echo",
		Set: map[string]any{"note": "mine"}}); err != nil {
		t.Fatal(err)
	}
	file, err := a.ExportSetup(ctx, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	res, err := b.ImportSetup(ctx, file.Text, testPassphrase, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.SystemsKept, []string{"crm"}) || len(res.SystemsAdded) != 0 || res.Settings {
		t.Fatalf("import: %+v", res)
	}
	if _, data, _ := b.open(); data.Connections[0].Config["note"] != "mine" {
		t.Fatalf("the connection here changed: %+v", data.Connections[0])
	}
}

func TestDeleteEverythingLeavesOnlyTheOpenClient(t *testing.T) {
	ctx := context.Background()
	ops := testOps(t, nil)
	setUpComputer(t, ops)
	for _, name := range []string{"client.json", "client-sessions.json", "activity.log", "activity-until-2026-01-03.log.1", "lock-refusals-until-2026-02-02.jsonl", "client.log"} {
		if err := os.WriteFile(filepath.Join(ops.directory, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ops.DeleteEverything(ctx, false); err == nil {
		t.Fatal("deleted without confirmation")
	}
	if _, err := ops.DeleteEverything(ctx, true); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(ops.directory)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if !slices.Equal(left, []string{"client-sessions.json", "client.json", "client.log"}) {
		t.Fatalf("left %v", left)
	}
	if info, _ := os.Stat(filepath.Join(ops.directory, "client.log")); info.Size() != 0 {
		t.Fatal("the Client's log was not emptied")
	}
}

func TestDeleteEverythingWaitsForLeavingTheOrganisation(t *testing.T) {
	ops := testOps(t, nil)
	ops.directory = enrolledDir(t)
	_, err := ops.DeleteEverything(context.Background(), true)
	wantProblem(t, err, http.StatusConflict)
	if _, err := os.Stat(ops.directory); err != nil {
		t.Fatal(err)
	}
}

func TestDataCommandExportsAndImports(t *testing.T) {
	a, b := testOps(t, nil), testOps(t, nil)
	setUpComputer(t, a)
	tmp := t.TempDir()
	passFile, file := filepath.Join(tmp, "pass"), filepath.Join(tmp, "setup.incentru")
	os.WriteFile(passFile, []byte(testPassphrase+"\n"), 0o600)
	var out, errOut bytes.Buffer
	ctx, none := context.Background(), func(string) string { return "" }
	if code := run(ctx, []string{"data", "export", file, "--passphrase-file", passFile, "--state-dir", a.directory}, &out, &errOut, none); code != 0 {
		t.Fatalf("export: %d %s", code, errOut.String())
	}
	if code := run(ctx, []string{"data", "import", file, "--passphrase-file", passFile, "--state-dir", b.directory}, &out, &errOut, none); code != 0 {
		t.Fatalf("import: %d %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Added: crm") {
		t.Fatalf("output: %s", out.String())
	}
	out.Reset()
	if code := run(ctx, []string{"data", "--state-dir", b.directory}, &out, &errOut, none); code != 0 ||
		!strings.Contains(out.String(), "1 systems") {
		t.Fatalf("show: %d %s %s", code, out.String(), errOut.String())
	}
}

// saveRoutine keeps a routine that reports to the client and runs on that client's systems.
func saveRoutine(t *testing.T, o *nodeOps, id, clientID string, on bool) {
	t.Helper()
	r := contract.Routine{ID: id, Name: "Routine " + id,
		When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "08:00"}},
		Do:   []contract.Do{{Reports: &contract.DoReports{Clients: []string{clientID}}}}}
	if err := setupRoutines(o.directory).Add(t.Context(), r, on); err != nil {
		t.Fatal(err)
	}
}

func TestRoutinesMoveWithTheSetup(t *testing.T) {
	ctx := context.Background()
	a := testOps(t, nil)
	setUpComputer(t, a)
	addClient := func(o *nodeOps, name string) string {
		store, data, err := o.open()
		if err != nil {
			t.Fatal(err)
		}
		c, err := data.AddClient(name, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Save(data); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	there := addClient(a, "Example Org")
	saveRoutine(t, a, "morning", there, true)
	saveRoutine(t, a, "weekly", there, false)
	file, err := a.ExportSetup(ctx, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}

	for _, on := range []bool{false, true} {
		b := testOps(t, nil)
		here := addClient(b, "Example Org") // the same client, under this computer's own id
		pre, err := b.ImportSetup(ctx, file.Text, testPassphrase, true, on)
		if err != nil || len(pre.RoutinesAdded) != 2 {
			t.Fatalf("preview: %+v, %v", pre.RoutinesAdded, err)
		}
		if items, _ := setupRoutines(b.directory).List(); len(items) != 0 {
			t.Fatalf("the preview wrote %+v", items)
		}
		res, err := b.ImportSetup(ctx, file.Text, testPassphrase, false, on)
		if err != nil {
			t.Fatal(err)
		}
		want := []client.ImportedRoutine{{ID: "morning", Name: "Routine morning", WasOn: true, On: on}, {ID: "weekly", Name: "Routine weekly"}}
		if !slices.Equal(res.RoutinesAdded, want) {
			t.Fatalf("with routines on %v: %+v", on, res.RoutinesAdded)
		}
		e := setupRoutines(b.directory)
		m, err := e.Get("morning")
		if err != nil || m.On != on || m.Do[0].Reports.Clients[0] != here || here == there {
			t.Fatalf("morning: %+v, %v", m, err)
		}
		if w, err := e.Get("weekly"); err != nil || w.On {
			t.Fatalf("weekly: %+v, %v", w, err)
		}
		// Again: what is here stays as it is.
		if err := e.SetOn(t.Context(), "morning", !on); err != nil {
			t.Fatal(err)
		}
		if res, err = b.ImportSetup(ctx, file.Text, testPassphrase, false, on); err != nil || len(res.RoutinesAdded) != 0 || len(res.RoutinesKept) != 2 {
			t.Fatalf("again: %+v, %v", res, err)
		}
		if m, _ := e.Get("morning"); m.On == on {
			t.Fatal("importing again changed a routine that was here")
		}
	}
}

func TestClientsOfARoutineAreNamedByTheirIDsHere(t *testing.T) {
	r := contract.Routine{Do: []contract.Do{{Task: &contract.DoTask{Systems: []string{"client:old", "client:Example Org", "conn-1", "input.system"}}}}}
	got := withClients(r, map[string]string{"old": "new", "conn-1": "wrong"})
	if want := []string{"client:new", "client:Example Org", "conn-1", "input.system"}; !slices.Equal(got.Do[0].Task.Systems, want) {
		t.Fatalf("systems: %v", got.Do[0].Task.Systems)
	}
	if r.Do[0].Task.Systems[0] != "client:old" {
		t.Fatal("the routine given was changed")
	}
}
