// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/values"
)

// The messages of the edit check. None of them names a value.
const (
	notDN     = "'dn' is not a distinguished name"
	notParent = "'new_parent_dn' is not a distinguished name"
	noChanges = "no changes provided"
	// EditScopeMessage is the refusal for an edit outside the scopes or attributes the task allows.
	EditScopeMessage = "outside this page's edit scope — the entry must be under the block's base DN " +
		"and every changed attribute must be one the block allows"
)

// maxDN is the longest DN, in code points, the check accepts.
const maxDN = 1024

// edit prepares a directory edit's inputs as mode values does and then checks them against the
// scopes and attributes of the task. An edit has no run-search pairs.
func edit(spec Spec, given map[string]any) ([]Prepared, error) {
	p, err := prepare(spec, given)
	if err != nil {
		return nil, err
	}
	if err := checkEdit(p.Inputs, spec.Scopes, spec.Attributes); err != nil {
		return nil, err
	}
	p.Search = nil
	return []Prepared{p}, nil
}

// checkEdit checks a directory edit's prepared inputs: `dn` is a DN, and so is `new_parent_dn`
// when the key is present; `changes`, when present, is a non-empty object whose keys are all
// allowed attributes (case-insensitively); and one scope holds `dn` and `new_parent_dn` both.
// A scope that is not a DN holds nothing.
func checkEdit(inputs map[string]any, scopes, attributes []string) error {
	entry, ok := inputDN(inputs, "dn")
	if !ok {
		return fail(notDN)
	}
	var target []rdn
	_, hasTarget := inputs["new_parent_dn"]
	if hasTarget {
		if target, ok = inputDN(inputs, "new_parent_dn"); !ok {
			return fail(notParent)
		}
	}
	if raw, present := inputs["changes"]; present {
		changes, ok := raw.(map[string]any)
		if !ok || len(changes) == 0 {
			return fail(noChanges)
		}
		allowed := make(map[string]bool, len(attributes))
		for _, a := range attributes {
			allowed[values.Lower(a)] = true
		}
		for k := range changes {
			if !allowed[values.Lower(k)] {
				return fail(EditScopeMessage)
			}
		}
	}
	for _, scope := range scopes {
		base, ok := parseDN(scope)
		if !ok {
			continue
		}
		if within(entry, base) && (!hasTarget || within(target, base)) {
			return nil
		}
	}
	return fail(EditScopeMessage)
}

func inputDN(inputs map[string]any, name string) ([]rdn, bool) {
	s, ok := inputs[name].(string)
	if !ok {
		return nil, false
	}
	return parseDN(s)
}

// ava is one attribute type and value of an RDN, both normalised.
type ava struct{ typ, value string }

// rdn is one RDN's pairs, sorted by type and then value.
type rdn []ava

// parseDN reads a DN as normalised RDNs, leaf first. A type is trimmed and lower-cased; a value
// is trimmed, unescaped (`\XX` hex pairs and `\` before any other character) and lower-cased.
// It reports false for anything that is not a DN: an empty or blank string, one longer than
// maxDN code points, or an RDN part without `=`, a type or a value.
func parseDN(s string) ([]rdn, bool) {
	if values.Strip(s) == "" || utf8.RuneCountInString(s) > maxDN {
		return nil, false
	}
	var out []rdn
	for _, part := range splitUnescaped(s, ',') {
		var r rdn
		for _, pair := range splitUnescaped(part, '+') {
			name, value, eq := strings.Cut(pair, "=")
			if !eq || values.Strip(name) == "" || values.Strip(value) == "" {
				return nil, false
			}
			r = append(r, ava{values.Lower(values.Strip(name)), values.Lower(unescapeValue(value))})
		}
		sort.Slice(r, func(i, j int) bool {
			if r[i].typ != r[j].typ {
				return r[i].typ < r[j].typ
			}
			return r[i].value < r[j].value
		})
		out = append(out, r)
	}
	return out, true
}

// splitUnescaped splits s on sep, except where sep follows a backslash. A backslash keeps the
// character after it, and a trailing backslash is an ordinary character.
func splitUnescaped(s string, sep rune) []string {
	text := []rune(s)
	var parts []string
	var cur []rune
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\\' && i+1 < len(text) {
			cur = append(cur, c, text[i+1])
			i++
			continue
		}
		if c == sep {
			parts = append(parts, string(cur))
			cur = cur[:0]
			continue
		}
		cur = append(cur, c)
	}
	return append(parts, string(cur))
}

// unescapeValue trims an attribute value and undoes its escapes: `\` and two hex digits is that
// byte, `\` and any other character is that character, and a trailing `\` stays. The bytes are
// read as UTF-8, each malformed sequence becoming U+FFFD.
func unescapeValue(raw string) string {
	text := []rune(values.Strip(raw))
	var out []byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\\' && i+1 < len(text) {
			if i+2 < len(text) && isHex(text[i+1]) && isHex(text[i+2]) {
				out = append(out, hexVal(text[i+1])<<4|hexVal(text[i+2]))
				i += 2
				continue
			}
			out = utf8.AppendRune(out, text[i+1])
			i++
			continue
		}
		out = utf8.AppendRune(out, c)
	}
	return decodeReplace(out)
}

func isHex(c rune) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func hexVal(c rune) byte {
	switch {
	case c <= '9':
		return byte(c - '0')
	case c <= 'F':
		return byte(c-'A') + 10
	}
	return byte(c-'a') + 10
}

// decodeReplace reads b as UTF-8 and replaces each maximal subpart of an ill-formed sequence with
// one U+FFFD (Unicode 15, section 3.9, "U+FFFD Substitution of Maximal Subparts").
func decodeReplace(b []byte) string {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			out = append(out, c)
			i++
			continue
		}
		var need int
		lo, hi := byte(0x80), byte(0xBF)
		switch {
		case 0xC2 <= c && c <= 0xDF:
			need = 1
		case c == 0xE0:
			need, lo = 2, 0xA0
		case 0xE1 <= c && c <= 0xEC, c == 0xEE, c == 0xEF:
			need = 2
		case c == 0xED:
			need, hi = 2, 0x9F
		case c == 0xF0:
			need, lo = 3, 0x90
		case 0xF1 <= c && c <= 0xF3:
			need = 3
		case c == 0xF4:
			need, hi = 3, 0x8F
		default:
			out = utf8.AppendRune(out, utf8.RuneError)
			i++
			continue
		}
		j := i + 1
		for k := 0; k < need; k++ {
			if j >= len(b) || b[j] < lo || b[j] > hi {
				break
			}
			j++
			lo, hi = 0x80, 0xBF
		}
		if j-i == need+1 {
			out = append(out, b[i:j]...)
		} else {
			out = utf8.AppendRune(out, utf8.RuneError)
		}
		i = j
	}
	return string(out)
}

// within reports whether entry is base or an entry below it.
func within(entry, base []rdn) bool {
	if len(entry) < len(base) {
		return false
	}
	tail := entry[len(entry)-len(base):]
	for i := range base {
		if len(tail[i]) != len(base[i]) {
			return false
		}
		for j := range base[i] {
			if tail[i][j] != base[i][j] {
				return false
			}
		}
	}
	return true
}
