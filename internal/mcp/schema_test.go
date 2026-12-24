// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
)

// An AI tool pays for every word of a schema, so what is only for a person's form is not in it.
func TestToolSchemasLeaveOutTheFormsWords(t *testing.T) {
	var walk func(where string, v any, names bool)
	walk = func(where string, v any, names bool) {
		switch x := v.(type) {
		case map[string]any:
			for k, inner := range x {
				if !names && (k == "title" || strings.HasPrefix(k, "x-")) {
					t.Errorf("%s has %q", where, k)
				}
				walk(where+"."+k, inner, !names && k == "properties")
			}
		case []any:
			for _, inner := range x {
				walk(where, inner, false)
			}
		}
	}
	for _, key := range []string{"ldap", "mailbox", "smtp", "http"} {
		c := connector.CompiledConnector(key)
		for _, a := range c.Manifest().Actions {
			tl := actionTool("tool", "", "", &local.Connection{Name: "sys", Connector: key}, c, a)
			walk(key+"."+a.Key, tl.schema, false)
		}
	}
	m := connector.ModuleOf(connector.CompiledConnector("ldap"))
	if m.Actions["unlock"].InputProperty("dn")["title"] == nil {
		t.Error("the module's own schema lost its words")
	}
}
