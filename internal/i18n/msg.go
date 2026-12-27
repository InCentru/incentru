// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package i18n

import "regexp"

// Msg is a text kept in a form any language can be made from. It is one of three things:
//   - with Key empty, Value: text shown as it is, such as a name or a value read from a system;
//   - with Module, Key: a text of a connection's module, which the module's own translations
//     may translate;
//   - otherwise Key: a format of this catalog, with %s holes filled by Args in order.
//
// With One set, Key and One are a catalog text about Count things (see N): One for one thing,
// Key for any other number, each with a %d hole for Count.
type Msg struct {
	Key    string `json:"key,omitempty"`
	Module bool   `json:"module,omitempty"`
	Value  string `json:"value,omitempty"`
	Args   []Msg  `json:"args,omitempty"`
	One    string `json:"one,omitempty"`
	Count  int    `json:"count,omitempty"`
	// Holes fill the {name} parts of a module's text.
	Holes map[string]Msg `json:"holes,omitempty"`
}

// V is text shown as it is.
func V(s string) Msg { return Msg{Value: s} }

// F is the catalog format format, its %s holes filled by args.
func F(format string, args ...Msg) Msg { return Msg{Key: format, Args: args} }

// P is the catalog text about n things, one for one thing and other for any other number, each
// with a %d hole for n.
func P(n int, one, other string) Msg { return Msg{Key: other, One: one, Count: n} }

// M is a text of a connection's module.
func M(text string) Msg { return Msg{Key: text, Module: true} }

// In is m in language lang. module translates a module's text, and may be nil to keep it as it is.
func (m Msg) In(lang string, module func(string) string) string {
	switch {
	case m.Key == "":
		return m.Value
	case m.Module:
		text := m.Key
		if module != nil {
			text = module(m.Key)
		}
		return m.filled(text, lang, module)
	case m.One != "":
		return N(lang, m.Count, m.One, m.Key, m.Count)
	}
	if len(m.Args) == 0 {
		return T(lang, m.Key)
	}
	args := make([]any, len(m.Args))
	for i, a := range m.Args {
		args[i] = a.In(lang, module)
	}
	return T(lang, m.Key, args...)
}

// English is m in English.
func (m Msg) English() string { return m.In(English, nil) }

// Plain says m is text shown as it is in every language.
func (m Msg) Plain() bool { return m.Key == "" }

// Map is m with f applied to each text that may hold data: the texts shown as they are and the
// module texts. The catalog formats are kept.
func (m Msg) Map(f func(string) string) Msg {
	switch {
	case m.Key == "":
		return Msg{Value: f(m.Value)}
	case m.Module && len(m.Holes) > 0:
		// The text is the module's own: only what fills it may hold data.
		out := Msg{Key: m.Key, Module: true, Holes: make(map[string]Msg, len(m.Holes))}
		for k, h := range m.Holes {
			out.Holes[k] = h.Map(f)
		}
		return out
	case m.Module:
		return Msg{Key: f(m.Key), Module: true}
	}
	out := Msg{Key: m.Key, One: m.One, Count: m.Count}
	if len(m.Args) > 0 {
		out.Args = make([]Msg, len(m.Args))
		for i, a := range m.Args {
			out.Args[i] = a.Map(f)
		}
	}
	return out
}

// Hole matches a {name} part of a module's text.
var Hole = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// filled is text with its {name} parts replaced by m.Holes. A part without one stays as it is.
func (m Msg) filled(text, lang string, module func(string) string) string {
	if len(m.Holes) == 0 {
		return text
	}
	return Hole.ReplaceAllStringFunc(text, func(part string) string {
		h, ok := m.Holes[part[1:len(part)-1]]
		if !ok {
			return part
		}
		return h.In(lang, module)
	})
}
