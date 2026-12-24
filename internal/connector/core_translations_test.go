// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"slices"
	"testing"

	"github.com/InCentru/incentru/contract"
)

// The modules that are part of incentru carry a Romanian catalogue that covers every
// text a person reads and nothing else, so an edit to the English wording cannot leave
// a translation behind.
func TestCoreModulesHaveRomanianCatalogues(t *testing.T) {
	mods, err := contract.LoadAll(BundledModules(), "modules")
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]*contract.Module{}
	for _, m := range mods {
		byKey[m.Key] = m
	}
	for _, key := range coreModules {
		m := byKey[key]
		if m == nil {
			t.Errorf("the core module %s is not bundled", key)
			continue
		}
		catalog := m.Translations["ro"]
		if len(catalog) == 0 {
			t.Errorf("%s has no Romanian catalogue", key)
			continue
		}
		texts := append(m.Texts(), m.AlsoShown()...)
		for _, text := range texts {
			if catalog[text] == "" {
				t.Errorf("%s: no Romanian translation for %q", key, text)
			}
		}
		for k := range catalog {
			if !slices.Contains(texts, k) {
				t.Errorf("%s: %q in the Romanian catalogue is not a text of the module", key, k)
			}
		}
	}
}
