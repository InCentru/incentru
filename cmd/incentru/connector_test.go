// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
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
	if code != 1 || !strings.Contains(out, "written in declarative language 99, and this incentru reads declarative languages 1 to 2: update incentru to run it (this is incentru ") {
		t.Fatalf("newer language: %d %q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check", modulesDir+"language_too_low")
	if code != 1 || !strings.Contains(out, `paginate needs "language": 2`) {
		t.Fatalf("language too low: %d %q", code, out)
	}
	code, out, _ = invoke(t, nil, "connector", "check")
	if code != 0 || strings.Count(out, "\nok ")+1 != 33 || strings.Contains(out, "warning") {
		t.Fatalf("bundled: %d %q", code, out)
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
