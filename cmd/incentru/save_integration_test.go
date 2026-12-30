// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

// TestSaveOwnActions saves the added actions of a connection in the app and with the command, installs
// what came out and connects a system with it.
func TestSaveOwnActions(t *testing.T) {
	r, _ := ownRig(t)
	const secret = "a-secret-nobody-saves"
	r.must("POST", "/api/connections", map[string]any{"name": "example-desk", "connector": "http",
		"set":     map[string]any{"base_url": "https://desk.example.org/api", "auth_type": "api_key"},
		"secrets": map[string]string{"api_key": secret, "api_key_header": "X-Desk-Key"}}, nil)
	r.keep(ticketForm("Close a ticket", "closed", ""), "")
	r.keep(ticketForm("Reopen a ticket", "open", "own_close_a_ticket"), "")

	own := r.own()
	if !own.CanSave || own.KeyHeader {
		t.Errorf("the page of a system without a header's name: %+v", own)
	}
	r.must("GET", "/api/own-actions?system=example-desk", nil, &own)
	if !own.CanSave || !own.KeyHeader {
		t.Errorf("the page of a system with one: %v %v", own.CanSave, own.KeyHeader)
	}

	save := func(keys ...string) map[string]any {
		return map[string]any{"system": "example-desk", "name": "Our Desk", "actions": keys}
	}
	if status, out := r.ask("POST", "/api/own-actions/save", save("reopen_a_ticket"), nil); status != http.StatusBadRequest || !strings.Contains(out, "Close a ticket") {
		t.Errorf("without what the undo needs: %d %s", status, out)
	}
	if status, _ := r.ask("POST", "/api/own-actions/save", save(), nil); status != http.StatusBadRequest {
		t.Errorf("without actions: %d", status)
	}
	var f client.CopyFile
	r.must("POST", "/api/own-actions/save", save("close_a_ticket", "reopen_a_ticket"), &f)
	raw, err := base64.StdEncoding.DecodeString(f.Data)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || f.Name != "our_desk.zip" || len(z.File) != 2 {
		t.Fatalf("%s: %v", f.Name, err)
	}
	var zipped []byte
	for _, x := range z.File {
		in, err := x.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(in)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), secret) || strings.Contains(string(content), "desk.example.org") {
			t.Errorf("%s holds a value of the connection", x.Name)
		}
		if x.Name == "our_desk/connector.json" {
			zipped = content
		}
	}

	getenv := func(name string) string { return r.env[name] }
	run := func(args ...string) (int, string) {
		var out, bad bytes.Buffer
		code := runIntegrations(append(args, "--state-dir", r.dir), &out, &bad, getenv)
		return code, out.String() + bad.String()
	}
	folder := filepath.Join(t.TempDir(), "desk")
	code, said := run("save", "example-desk", folder, "--name", "Our Desk")
	if code != 0 || !strings.Contains(said, "API key header") || !strings.Contains(said, "install --dev") || strings.Contains(said, secret) {
		t.Fatalf("save: %d %s", code, said)
	}
	if saved, err := os.ReadFile(filepath.Join(folder, "connector.json")); err != nil || !bytes.Equal(saved, zipped) {
		t.Errorf("the command and the app save different files: %v", err)
	}
	for _, x := range []struct {
		says string
		args []string
	}{
		{"is not empty", []string{"save", "example-desk", folder}},
		{"needs", []string{"save", "example-desk", folder + "2", "--actions", "own_reopen_a_ticket"}},
		{"no connection", []string{"save", "Nobody", folder + "2"}},
		{"usage", []string{"save", "example-desk"}},
	} {
		if code, said := run(x.args...); code == 0 || !strings.Contains(said, x.says) {
			t.Errorf("%v: %d %s", x.args, code, said)
		}
	}
	if _, err := os.Stat(folder + "2"); err == nil {
		t.Error("a refused save left a folder")
	}
	if code, said := run("install", folder, "--dev"); code != 0 {
		t.Fatalf("install: %s", said)
	}
	r.must("POST", "/api/connections", map[string]any{"name": "desk-again", "connector": "our_desk",
		"set":     map[string]any{"base_url": "https://desk.example.org/api", "auth_type": "api_key"},
		"secrets": map[string]string{"api_key": secret}}, nil)
	own = client.OwnActions{}
	r.must("GET", "/api/own-actions?system=desk-again", nil, &own)
	if !own.Can || own.CanSave || len(own.Actions) != 0 || len(own.Undo) != 2 {
		t.Errorf("a system of the saved integration: %+v", own)
	}
	if status, _ := r.ask("POST", "/api/own-actions/save", map[string]any{"system": "desk-again", "actions": []string{"x"}}, nil); status != http.StatusConflict {
		t.Errorf("saving a system that has its own integration: %d", status)
	}
}
