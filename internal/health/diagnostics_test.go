// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package health

import (
	"strings"
	"testing"
	"time"
)

func TestDiagnostics(t *testing.T) {
	s := fine()
	s.Systems[1] = System{Name: "Example Wiki", Tested: true, Problem: "denied"}
	out := string(Diagnostics(DiagState{
		Version: "1.4.0", OS: "linux", Arch: "amd64", Created: time.Unix(0, 0), Service: "none",
		ClockKnown: true, Clock: 90 * time.Second, Locks: []string{"approve-changes"},
		Tools:   []DiagTool{{ID: "cursor", Found: true, Entry: EntryCurrent}},
		Systems: []DiagSystem{{Connector: "ldap", Integration: "example-directory", IntegrationVersion: "1.0.0", Tested: true, Problem: "denied"}},
		Update:  s.Update, View: Evaluate(s),
	}))
	for _, want := range []string{DiagnosticsIntro, "version:", "1.4.0", "clock offset:", "90s", "system 1", "problem denied", "cursor", "system-signin (problem)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "Example Wiki") {
		t.Errorf("connection name in diagnostics:\n%s", out)
	}
}
