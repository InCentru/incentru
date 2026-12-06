// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/masking"
)

// moduleSchemas classes the fields of a directory connection and a Jira connection as their
// bundled modules say.
type moduleSchemas struct{ reg *connector.Registry }

func (m moduleSchemas) Classes(conn string) map[string]masking.Classed {
	return ConnectionClasses(m.reg, map[string]string{"dir": "ldap", "issues": "jira", "api": "http"}[conn])
}

// A module's privacy defaults apply on its own connections only; incentru's defaults apply on all.
func TestModuleClassesApplyOnTheirOwnConnections(t *testing.T) {
	s := masking.Default("")
	s.Schemas = moduleSchemas{connector.Builtin()}
	for _, c := range []struct {
		field, conn string
		want        masking.Class
	}{
		{"ou", "dir", masking.Organisational},
		{"ou", "issues", masking.Personal},
		{"info", "dir", masking.FreeText},
		{"info", "issues", masking.Personal},
		{"description", "issues", masking.FreeText},
		{"description", "api", masking.FreeText},
		{"unicodepwd", "dir", masking.Credential},
		{"db_pwd", "api", masking.Credential},
		{"status", "api", masking.Organisational},
	} {
		if got := s.Class(c.field, c.conn).Class; got != c.want {
			t.Errorf("%s on %s: %s, want %s", c.field, c.conn, got, c.want)
		}
	}
	if got := s.Class("pwdlastset", "dir").Class; got == masking.Credential {
		t.Error("pwdLastSet is taken for a secret")
	}
}

// A module names the placeholder kind of its own fields; elsewhere the field's name decides.
func TestModulePlaceholderKinds(t *testing.T) {
	s := masking.Default("")
	s.Schemas = moduleSchemas{connector.Builtin()}
	tb := masking.NewTable()
	got := masking.Mask(map[string]any{"cn": "Ada Example", "uid": "ada"}, tb, s, "dir", "", 0).(map[string]any)
	if got["cn"] != "[name 1]" || got["uid"] != "[name 2]" {
		t.Errorf("on the directory: %v", got)
	}
	got = masking.Mask(map[string]any{"cn": "Ben Example", "uid": "4021"}, tb, s, "api", "", 0).(map[string]any)
	if got["cn"] != "[value 1]" || got["uid"] != "[id 1]" {
		t.Errorf("elsewhere: %v", got)
	}
}
