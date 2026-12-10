// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// TranslationsLanguage is the declarative language version a module with translations needs.
const TranslationsLanguage = 4

var (
	translationLang        = regexp.MustCompile(`^[a-z]{2,3}$`)
	translationPlaceholder = regexp.MustCompile(`\{[a-z_]+\}`)
)

// Texts are the module's texts a person reads in the Client, each once, in the module's order:
// the ones its translations translate. The name (a brand), the action descriptions and the
// schemas are not among them: the AI model reads those.
func (m *Module) Texts() []string {
	var out []string
	seen := map[string]bool{}
	add := func(s ...string) {
		for _, t := range s {
			if t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	add(m.Description)
	c := m.Connection
	for _, f := range c.Fields {
		add(f.Label, f.Help, f.Where, f.Placeholder)
		if f.Link != nil {
			add(f.Link.Label)
		}
		for _, o := range f.Options {
			add(o.Label)
		}
	}
	add(c.Setup...)
	for _, kind := range slices.Sorted(maps.Keys(c.Problems)) {
		add(c.Problems[kind].Title, c.Problems[kind].Fix)
	}
	if c.SignIn != nil {
		add(c.SignIn.Label)
	}
	for _, ctl := range m.Privacy.Controls {
		add(ctl.Title, ctl.Help)
	}
	for _, r := range m.Recommendations {
		add(r.Message, r.Action)
	}
	for _, t := range m.Tasks {
		add(t.Title, t.Request)
	}
	for _, op := range m.Operations() {
		add(op.Action.Title, op.Action.UndoNote)
	}
	return out
}

// T is text in the language lang when the module translates it, and text itself otherwise. text
// is one of the module's Texts, in English.
func (m *Module) T(lang, text string) string {
	if m == nil {
		return text
	}
	if s := m.Translations[lang][text]; s != "" {
		return s
	}
	return text
}

// checkTranslations checks the module's translations on their own. A translation of a text the
// module no longer has is not an error, so a module keeps loading when its English changes.
func checkTranslations(m Module) error {
	if len(m.Translations) > 0 && m.TheKind() == KindWasm {
		return errors.New("translations are for declarative and built-in modules")
	}
	for _, lang := range slices.Sorted(maps.Keys(m.Translations)) {
		switch {
		case !translationLang.MatchString(lang):
			return fmt.Errorf("translations: %q is not a language code (two or three lower-case letters, such as \"ro\")", lang)
		case lang == "en":
			return errors.New("translations: the module's own text is English, so there is no \"en\" catalog")
		}
		catalog := m.Translations[lang]
		for _, key := range slices.Sorted(maps.Keys(catalog)) {
			val := catalog[key]
			switch {
			case key == "":
				return fmt.Errorf("translations %s: a text is empty", lang)
			case val == "":
				return fmt.Errorf("translations %s: %q has an empty translation", lang, key)
			case !slices.Equal(placeholders(key), placeholders(val)):
				return fmt.Errorf("translations %s: %q must keep the placeholders of %q", lang, val, key)
			}
		}
	}
	return nil
}

func placeholders(s string) []string {
	p := translationPlaceholder.FindAllString(s, -1)
	slices.Sort(p)
	return slices.Compact(p)
}
