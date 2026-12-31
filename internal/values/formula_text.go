// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// TextPart is a piece of a text with values in it: words as they are, or the place of a value.
type TextPart struct {
	Words string
	// Path starts with one of FormulaNames; nil for words.
	Path []string
}

var textPlace = regexp.MustCompile(`^(?:today|item(?:\.[A-Za-z0-9_@$-]{1,64}){0,8}|ask\.[a-z][a-z0-9_]{0,31}|steps\.[a-z][a-z0-9_]{0,31}(?:\.[A-Za-z0-9_@$-]{1,64}){0,8})$`)

// ParseText reads a text with values in it: {item.name}, {ask.key}, {steps.key.path} and {today}.
// {{ and }} are braces.
func ParseText(text string) ([]TextPart, error) { return ParseTextUpTo(text, MaxText) }

// ParseTextUpTo is ParseText for a text of at most that many characters.
func ParseTextUpTo(text string, most int) ([]TextPart, error) {
	if utf8.RuneCountInString(text) > most {
		return nil, errorf("the text is longer than %d characters", most)
	}
	var parts []TextPart
	var words strings.Builder
	flush := func() {
		if words.Len() > 0 {
			parts = append(parts, TextPart{Words: words.String()})
			words.Reset()
		}
	}
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case (c == '{' || c == '}') && i+1 < len(text) && text[i+1] == c:
			words.WriteByte(c)
			i++
		case c == '{':
			end := strings.IndexByte(text[i:], '}')
			if end < 0 {
				return nil, errorf("a { has no }: write {{ for the character itself")
			}
			name := strings.TrimSpace(text[i+1 : i+end])
			if !textPlace.MatchString(name) {
				return nil, errorf("{%s} is not a value: use {item.<field>}, {ask.<key>}, {steps.<key>.<field>} or {today}, and {{ }} for braces", name)
			}
			flush()
			parts = append(parts, TextPart{Path: strings.Split(name, ".")})
			i += end
		case c == '}':
			return nil, errorf("a } has no {: write }} for the character itself")
		default:
			words.WriteByte(c)
		}
	}
	flush()
	return parts, nil
}

// TextReads are the values a text names.
func TextReads(parts []TextPart) []Named {
	var out []Named
	for _, p := range parts {
		if p.Path != nil && !slices.ContainsFunc(out, func(n Named) bool { return slices.Equal(n.Path, p.Path) }) {
			out = append(out, Named{Path: p.Path})
		}
	}
	return out
}

// JoinText is the text the parts were read from.
func JoinText(parts []TextPart) string {
	var out strings.Builder
	for _, p := range parts {
		if p.Path != nil {
			out.WriteString("{" + strings.Join(p.Path, ".") + "}")
			continue
		}
		out.WriteString(strings.NewReplacer("{", "{{", "}", "}}").Replace(p.Words))
	}
	return out.String()
}

// RenameText is the text with the keys of its steps and questions changed, as RenameFormula does.
func RenameText(text string, rename func(name, key string) string) string {
	return RewordText(text, func(s string) string { return s }, rename)
}

// RewordText is RenameText that also changes the words between the values.
func RewordText(text string, reword func(words string) string, rename func(name, key string) string) string {
	parts, err := ParseTextUpTo(text, math.MaxInt)
	if err != nil {
		return text
	}
	for i, p := range parts {
		if p.Path == nil {
			parts[i].Words = reword(p.Words)
		}
		if len(p.Path) > 1 && (p.Path[0] == NameSteps || p.Path[0] == NameAsk) {
			parts[i].Path = slices.Clone(p.Path)
			parts[i].Path[1] = rename(p.Path[0], p.Path[1])
		}
	}
	return JoinText(parts)
}
