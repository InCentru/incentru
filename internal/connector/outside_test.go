// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import "testing"

// Connectors to systems where people outside an AI session write text say so; the others do not.
func TestManifestsSayWhetherTheyHoldOutsideContent(t *testing.T) {
	r := Builtin()
	for key, want := range map[string]bool{"zendesk": true, "jira": true, "gitlab": true, "slack": true,
		"confluence": true, "ldap": false, "http": false, "okta": false} {
		c, ok := r.Get(key)
		if !ok {
			t.Fatalf("no connector %s", key)
		}
		if got := c.Manifest().OutsideContent; got != want {
			t.Errorf("%s: outside_content %v, want %v", key, got, want)
		}
	}
}
