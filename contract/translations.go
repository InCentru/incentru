// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"cel.dev/cel-go/common"
	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/parser"
)

// TranslationsLanguage is the declarative language version a module with translations needs.
const TranslationsLanguage = 4

var (
	translationLang        = regexp.MustCompile(`^[a-z]{2,3}$`)
	translationPlaceholder = regexp.MustCompile(`\{[a-z_]+\}`)
)

// Texts are the module's texts a person reads in the Client, each once, in the module's order:
// the ones its translations translate. The name (a brand) is not among them, and neither are the
// texts written for AI models, though a person sees some of those too (AlsoShown).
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
		add(c.SignIn.Label, c.SignIn.Note)
	}
	for _, ctl := range m.Privacy.Controls {
		add(ctl.Title, ctl.Help)
	}
	for _, r := range m.Recommendations {
		add(r.Message, r.Action)
	}
	for _, t := range m.Tasks {
		add(t.Title, t.Description, t.Request)
		for _, in := range t.Inputs {
			add(in.Label, in.Help)
			for _, o := range in.Options {
				add(o.Label)
			}
		}
		for _, s := range t.Steps {
			add(s.Title)
			if s.Show != nil {
				add(s.Show.Label)
				for _, c := range s.Show.Columns {
					add(c.Label)
				}
			}
		}
	}
	for _, op := range m.Operations() {
		add(op.Action.Title, op.Action.UndoNote)
		for _, s := range op.Action.Says {
			add(s.Text)
		}
		add(op.Action.PropertyTexts()...)
		if op.Action.Preview != nil {
			add(previewWords(op.Action.Preview.Rows)...)
		}
	}
	add(m.Index.texts()...)
	for _, w := range m.Watches {
		add(w.Title, w.Says)
		if w.Quiet != nil {
			add(w.Quiet.One, w.Quiet.Many)
		}
	}
	for _, s := range m.ScriptSigns {
		add(s.Is)
	}
	if r := m.Recognise; r != nil {
		add(r.Is, r.With)
	}
	return out
}

// AlsoShown are the other texts a person can see: the ones written for AI models that the Client
// shows as well (each action's description, and the description of an input that has no x-help),
// and the words of the checks the connection test reports. A translation of one is used, and none
// has to be there.
func (m *Module) AlsoShown() []string {
	var out []string
	for _, k := range m.ActionKeys() {
		a := m.Actions[k]
		out = append(out, a.Description)
		for _, in := range a.InputKeys() {
			p := a.InputProperty(in)
			if h, _ := p[WordHelp].(string); h == "" {
				out = append(out, PropertyHelp(p))
			}
		}
	}
	if t := m.Test; t != nil {
		out = append(out, checkWords(t.Output)...)
	}
	slices.Sort(out)
	return slices.DeleteFunc(slices.Compact(out), func(s string) bool { return s == "" })
}

// previewWords are the words a preview's rows can show as written: the string literals a row's
// field, before or after can be, directly, as an item of a list, or as a branch of a ?: choice.
// Values read from the input or the system are not among them.
func previewWords(rows string) []string {
	a, errs := parser.Parse(common.NewTextSource(rows))
	if a == nil || (errs != nil && len(errs.GetErrors()) > 0) {
		return nil
	}
	var out []string
	ast.PreOrderVisit(a.Expr(), ast.NewExprVisitor(func(e ast.Expr) {
		if e.Kind() == ast.MapKind {
			for _, entry := range e.AsMap().Entries() {
				out = append(out, literals(entry.AsMapEntry().Value())...)
			}
		}
	}))
	return out
}

// checkWords are the words the checks of a connection test's output show as written: the string
// literals a check's title, detail or fix can be, in a map or as an argument of probe. A text
// joined from parts is not among them.
func checkWords(output string) []string {
	p, err := parser.NewParser(parser.Macros(parser.AllMacros...), parser.EnableOptionalSyntax(true))
	if err != nil {
		return nil
	}
	a, errs := p.Parse(common.NewTextSource(output))
	if a == nil || (errs != nil && len(errs.GetErrors()) > 0) {
		return nil
	}
	var out []string
	ast.PreOrderVisit(a.Expr(), ast.NewExprVisitor(func(e ast.Expr) {
		switch e.Kind() {
		case ast.MapKind:
			for _, entry := range e.AsMap().Entries() {
				switch k := entry.AsMapEntry().Key(); {
				case k.Kind() != ast.LiteralKind:
				case slices.Contains([]string{"title", "detail", "fix"}, fmt.Sprint(k.AsLiteral().Value())):
					out = append(out, literals(entry.AsMapEntry().Value())...)
				}
			}
		case ast.CallKind:
			// probe(key, ok, yes, no, fix, actions)
			if c := e.AsCall(); c.FunctionName() == "probe" && len(c.Args()) == 6 {
				for _, arg := range c.Args()[2:5] {
					out = append(out, literals(arg)...)
				}
			}
		}
	}))
	return out
}

// literals are the strings e can be as written: directly, as an item of a list, or as a branch
// of a ?: choice.
func literals(e ast.Expr) []string {
	var out []string
	switch e.Kind() {
	case ast.LiteralKind:
		if s, ok := e.AsLiteral().(types.String); ok {
			out = append(out, string(s))
		}
	case ast.ListKind:
		for _, el := range e.AsList().Elements() {
			out = append(out, literals(el)...)
		}
	case ast.CallKind:
		if c := e.AsCall(); c.FunctionName() == operators.Conditional && len(c.Args()) == 3 {
			out = append(literals(c.Args()[1]), literals(c.Args()[2])...)
		}
	}
	return out
}

// T is text in the language lang when the module translates it, and text itself otherwise. text
// is one of the module's Texts or AlsoShown, in English.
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
