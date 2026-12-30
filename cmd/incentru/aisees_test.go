// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"reflect"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

func TestWhatTheAISeesInShort(t *testing.T) {
	hidden := func(change func(*local.Masking)) masking.Settings {
		m := &local.Masking{Level: masking.Masked}
		for _, c := range masking.RuledClasses {
			for _, p := range masking.Presets {
				if p.Key == masking.HideEverything {
					m.ClassRules = append(m.ClassRules, local.ClassRule{Class: string(c), Rule: p.Rules[c]})
				}
			}
		}
		change(m)
		return localSettings(m)
	}
	conns := []string{"helpdesk", "shop"}
	for name, c := range map[string]struct {
		in   masking.Settings
		want client.AISees
	}{
		"nothing": {hidden(func(*local.Masking) {}), client.AISees{None: true}},
		"one field of one system": {hidden(func(m *local.Masking) {
			m.Exceptions = []local.Exception{{Field: "status", ConnectionID: "helpdesk", Rule: masking.Real}}
		}), client.AISees{Fields: []string{"status"}}},
		"a looser system": {hidden(func(m *local.Masking) {
			m.ClassRules = append(m.ClassRules, local.ClassRule{Class: string(masking.Organisational), Rule: masking.Real, ConnectionID: "shop"})
		}), client.AISees{}},
	} {
		if got := aiSees(c.in, conns); got.None != c.want.None || len(got.Fields)+len(c.want.Fields) > 0 && !reflect.DeepEqual(got.Fields, c.want.Fields) {
			t.Errorf("%s: %+v, not %+v", name, got, c.want)
		}
	}
}
