// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"fmt"
	"strings"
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

// A spreadsheet's cells are masked by their own column: an email address gets a placeholder,
// a price is shown, and a column the module doesn't know is hidden.
func TestSpreadsheetCellsMaskByColumn(t *testing.T) {
	s := masking.Default("")
	s.Schemas = sheetSchemas{connector.Builtin()}
	out := map[string]any{"file": "Team.xlsx", "rows": []any{map[string]any{"row": 2, "values": map[string]any{
		"Email": "ada@example.org", "Price": "24.90", "Notes": "Ada Example called"}}}}
	got := masking.Mask(out, masking.NewTable(), s, "sheets", "", 0).(map[string]any)
	values := got["rows"].([]any)[0].(map[string]any)["values"].(map[string]any)
	if values["Email"] != "[email 1]" {
		t.Errorf("email: %v", values["Email"])
	}
	if !strings.Contains(fmt.Sprint(values["Price"]), "24.90") || !strings.Contains(fmt.Sprint(got["file"]), "Team.xlsx") {
		t.Errorf("price or file hidden: %v", got)
	}
	if strings.Contains(fmt.Sprint(values["Notes"]), "Ada") {
		t.Errorf("an unknown column is shown: %v", values["Notes"])
	}
}

type sheetSchemas struct{ reg *connector.Registry }

func (m sheetSchemas) Classes(string) map[string]masking.Classed {
	return ConnectionClasses(m.reg, "spreadsheet")
}
