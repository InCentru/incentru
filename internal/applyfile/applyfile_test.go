// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package applyfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const yamlFile = `
systems:
  - name: website
    type: http
    settings: {base_url: "https://www.example.org"}
    secrets: {api_key: {env: WEBSITE_TOKEN}}
routines:
  - id: nightly-check
    name: Nightly check
    when: {schedule: {every: day, at: "02:00"}}
    do: [{tell: {summary: true}}]
`

func TestParseYAMLAndJSON(t *testing.T) {
	f, err := Parse([]byte(yamlFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Systems) != 1 || f.Systems[0].Secrets["api_key"].Env != "WEBSITE_TOKEN" ||
		f.Systems[0].Settings["base_url"] != "https://www.example.org" {
		t.Fatalf("systems: %+v", f.Systems)
	}
	if len(f.Routines) != 1 || f.Routines[0].ID != "nightly-check" || f.Routines[0].Body["name"] != "Nightly check" {
		t.Fatalf("routines: %+v", f.Routines)
	}
	j, err := Parse([]byte(`{"systems":[{"name":"crm","type":"http","secrets":{"token":{"file":"/etc/incentru/secrets/crm"}}}]}`))
	if err != nil || j.Systems[0].Secrets["token"].File == "" {
		t.Fatalf("json: %+v %v", j, err)
	}
}

func TestParseRefusesALiteralSecret(t *testing.T) {
	_, err := Parse([]byte("systems:\n  - {name: web, type: http, secrets: {api_key: hunter2}}\n"))
	if err == nil || !strings.Contains(err.Error(), "web") || !strings.Contains(err.Error(), "api_key") {
		t.Fatalf("error: %v", err)
	}
}

func TestReadDirectoryMergesFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.yaml", "systems:\n  - {name: one, type: http}\n")
	write("b.json", `{"systems":[{"name":"two","type":"http"}]}`)
	write("notes.txt", "ignored")
	f, err := ReadPath(dir, nil)
	if err != nil || len(f.Systems) != 2 {
		t.Fatalf("%+v %v", f, err)
	}
	f, err = ReadPath("-", strings.NewReader(yamlFile))
	if err != nil || len(f.Systems) != 1 {
		t.Fatalf("stdin: %+v %v", f, err)
	}
}
