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
	file, err := a.ExportSetup(ctx, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(file.Name, ".incentru") || strings.Contains(file.Text, "s3cret-value") ||
		strings.Contains(file.Text, "model-key-123") {
		t.Fatalf("setup file %s shows a secret or has the wrong name", file.Name)
	}

	if _, err := b.ImportSetup(ctx, file.Text, "a wrong passphrase", true); err == nil {
		t.Fatal("a wrong passphrase opened the file")
	}
	pre, err := b.ImportSetup(ctx, file.Text, testPassphrase, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pre.SystemsAdded, []string{"crm"}) || !pre.Settings {
		t.Fatalf("preview: %+v", pre)
	}
	if _, data, _ := b.open(); len(data.Connections) != 0 {
		t.Fatal("the preview wrote the connection")
	}

	res, err := b.ImportSetup(ctx, file.Text, testPassphrase, false)
	if err != nil {
		t.Fatal(err)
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
	res, err := b.ImportSetup(ctx, file.Text, testPassphrase, false)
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
	for _, name := range []string{"client.json", "client-sessions.json", "activity.log", "client.log"} {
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
