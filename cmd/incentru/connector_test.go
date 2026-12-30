// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const modulesDir = "../../internal/connector/testdata/modules/"

func TestConnectorCheck(t *testing.T) {
	code, out, _ := invoke(t, nil, "connector", "check", modulesDir+"example_helpdesk")
	if code != 0 || strings.TrimSpace(out) != "ok example_helpdesk" {
		t.Fatalf("example: %d %q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check", modulesDir+"broken")
	if code != 1 || !strings.Contains(out, "error: ") || strings.Contains(out, "ok broken") {
		t.Fatalf("broken: %d %q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check", modulesDir+"newer_language")
	if code != 1 || !strings.Contains(out, "written in declarative language 99, and this incentru reads declarative languages 1 to 26: update incentru to run it (this is incentru ") {
		t.Fatalf("newer language: %d %q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check", modulesDir+"language_too_low")
	if code != 1 || !strings.Contains(out, `paginate needs "language": 2`) {
		t.Fatalf("language too low: %d %q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check")
	if code != 0 || strings.Count(out, "\nok ")+1 < 38 || strings.Count(out, "warning") != strings.Count(out, "have no title")+strings.Count(out, ".undo: warning: ")+
		strings.Count(out, "reads like a person's detail") {
		t.Fatalf("bundled: %d %.2000q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check", "--strict", "../../internal/connector/modules/ldap")
	if code != 0 || strings.TrimSpace(out) != "ok ../../internal/connector/modules/ldap" && strings.TrimSpace(out) != "ok ldap" {
		t.Fatalf("strict, no warnings: %d %q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check", "--strict", "../../internal/connector/modules/discord")
	if warned := strings.Contains(out, "warning"); warned != (code == 1) {
		t.Fatalf("strict, with a warning: %d %q", code, out)
	}
}

func TestConnectorSchema(t *testing.T) {
	code, out, _ := invoke(t, nil, "connector", "schema")
	if code != 0 || !strings.Contains(out, `"$defs"`) || !strings.Contains(out, `"paginate"`) {
		t.Fatalf("schema: %d %.200q", code, out)
	}
}

func TestConnectorList(t *testing.T) {
	code, out, _ := invoke(t, nil, "connector", "list")
	if code != 0 || !strings.Contains(out, "ldap") || !strings.Contains(out, "LDAP") || !strings.Contains(out, "builtin") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestConnectorTest(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"connector.json", "logo.svg"} {
		b, err := os.ReadFile(modulesDir + "example_helpdesk/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Mkdir(filepath.Join(dir, "tests"), 0o755)
	fixture := `{"action": "list_tickets", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
	  "responses": [{"path": "/api/tickets", "body": {"tickets": [{"id": 7}]}}], "expect": {"output": {"/tickets/0/id": "7"}}}`
	if err := os.WriteFile(filepath.Join(dir, "tests", "list.json"), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := invoke(t, nil, "connector", "test", "--json", dir)
	var r testReport
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 0 {
		t.Fatalf("%d %v %s", code, err, out)
	}
	if r.Key != "example_helpdesk" || !r.Passed || len(r.Fixtures) != 1 || !r.Fixtures[0].OK ||
		!slices.Equal(r.Coverage.Covered, []string{"list_tickets"}) || !slices.Equal(r.Coverage.Missing, []string{"test", "add_comment"}) {
		t.Fatalf("%+v", r)
	}
	code, out, _ = invoke(t, nil, "connector", "test", "--require-coverage", dir)
	if code != 1 || !strings.Contains(out, "no test calls test, add_comment") || !strings.HasSuffix(out, "FAIL example_helpdesk\n") {
		t.Fatalf("%d %s", code, out)
	}
}
