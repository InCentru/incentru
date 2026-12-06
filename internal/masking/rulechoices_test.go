// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"slices"
	"testing"
)

func TestRuleChoices(t *testing.T) {
	cases := []struct {
		name    string
		s       Settings
		field   string
		inForce string
		by      string
		allowed []string
	}{
		{"the level decides", Default(""), "phone", Standin, ByLevel, Rules},
		{"an exception for the connection", Settings{Level: Masked, Plain: plainSet(nil),
			Exceptions: []Exception{{Field: "note", Conn: "c1", Rule: Record}}}, "note", Record, ByConnection, Rules},
		{"an exception for every system is not loosened", Settings{Level: Masked, Plain: plainSet(nil),
			Exceptions: []Exception{{Field: "note", Rule: Never}}}, "note", Never, ByEverySystem, []string{Never}},
		{"the floor forbids real", Settings{Level: Real, Floor: Layout, Plain: plainSet(nil)}, "phone", Standin, ByFloor,
			[]string{Never, Standin}},
		{"a credential is only ever left out", Default(""), "password", Never, ByCredential, []string{Never}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inForce, by, allowed := c.s.RuleChoices(c.field, "c1")
			if inForce != c.inForce || by != c.by || !slices.Equal(allowed, c.allowed) {
				t.Fatalf("got %s by %s, allowed %v; want %s by %s, allowed %v", inForce, by, allowed, c.inForce, c.by, c.allowed)
			}
		})
	}
}
