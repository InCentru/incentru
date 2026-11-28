// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package values resolves value references, evaluates conditions and runs data operations on the
// node, so that the control plane never has to read a run's data.
//
// It is a port of the control plane's Python engine (valueref, resolve, expr, transforms, outputs
// and dataops). The Python behaviour is the contract: the fixtures under testdata were generated
// with it, and the two must agree on every one of them.
//
// Values are JSON-shaped Go values: nil, bool, int64, float64, string, []any and map[string]any.
// Integers and floats stay apart, as they do in Python's json, so `3` and `3.0` survive a round
// trip and print as Python prints them.
package values

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Decode parses JSON the way Python's json.loads does: an integer literal becomes int64 and any
// other number float64. An integer too large for int64 becomes float64.
func Decode(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("unexpected data after the JSON value")
	}
	return normalize(v), nil
}

func normalize(v any) any {
	switch t := v.(type) {
	case json.Number:
		s := t.String()
		if !strings.ContainsAny(s, ".eE") {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return i
			}
		}
		f, _ := strconv.ParseFloat(s, 64)
		return f
	case []any:
		for i, x := range t {
			t[i] = normalize(x)
		}
		return t
	case map[string]any:
		for k, x := range t {
			t[k] = normalize(x)
		}
		return t
	}
	return v
}

// Encode writes v as compact JSON. A float64 always looks like a float (`2.0`, `1e+16`), so the
// reader decodes the same kind of number. Object keys are sorted.
func Encode(v any) ([]byte, error) {
	var b strings.Builder
	if err := encode(&b, v, encoding{}); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// MustEncode is Encode for values this package built itself.
func MustEncode(v any) []byte {
	b, err := Encode(v)
	if err != nil {
		panic(err)
	}
	return b
}

// pyJSON is Python's json.dumps(v, ensure_ascii=False): ", " and ": " separators.
func pyJSON(v any) string {
	var b strings.Builder
	if err := encode(&b, v, encoding{spaced: true}); err != nil {
		return ""
	}
	return b.String()
}

// encoding selects the separators and string escapes of encode.
type encoding struct {
	// spaced writes ", " and ": " between items.
	spaced bool
	// ascii escapes every character outside printable ASCII, as Python's ensure_ascii=True.
	ascii bool
}

func encode(b *strings.Builder, v any, e encoding) error {
	sep, colon := ",", ":"
	if e.spaced {
		sep, colon = ", ", ": "
	}
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int64:
		b.WriteString(strconv.FormatInt(t, 10))
	case int:
		b.WriteString(strconv.Itoa(t))
	case float64:
		switch {
		case math.IsNaN(t):
			b.WriteString("NaN")
		case math.IsInf(t, 1):
			b.WriteString("Infinity")
		case math.IsInf(t, -1):
			b.WriteString("-Infinity")
		default:
			b.WriteString(floatRepr(t))
		}
	case string:
		b.WriteString(e.str(t))
	case []any:
		b.WriteByte('[')
		for i, x := range t {
			if i > 0 {
				b.WriteString(sep)
			}
			if err := encode(b, x, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		b.WriteByte('{')
		for i, k := range sortedKeys(t) {
			if i > 0 {
				b.WriteString(sep)
			}
			b.WriteString(e.str(k))
			b.WriteString(colon)
			if err := encode(b, t[k], e); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		raw, err := json.Marshal(t)
		if err != nil {
			return err
		}
		normalized, err := Decode(raw)
		if err != nil {
			return err
		}
		return encode(b, normalized, e)
	}
	return nil
}

func (e encoding) str(s string) string {
	if e.ascii {
		return asciiString(s)
	}
	return jsonString(s)
}

// asciiString is a JSON string as Python's json.dumps writes it with ensure_ascii=True: `\"`,
// `\\`, `\n`, `\r`, `\t`, `\b` and `\f`, printable ASCII as it is, and every other character as
// lower-case `\uXXXX`, in UTF-16 surrogate pairs above U+FFFF. Invalid UTF-8 counts as U+FFFD.
func asciiString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r >= 0x20 && r <= 0x7e:
				b.WriteRune(r)
			case r > 0xffff:
				r -= 0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			default:
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Canonical is Python's json.dumps(v, sort_keys=True, separators=(",", ":")) with the default
// ensure_ascii=True: the bytes the control plane hashes for a bulk row's ledger entry.
func Canonical(v any) ([]byte, error) {
	var b strings.Builder
	if err := encode(&b, v, encoding{ascii: true}); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// Str is Python's str() of a decoded JSON value.
func Str(v any) string { return pyStr(v) }

// Repr is Python's repr() of a str: the quoting of `{name!r}` in a message.
func Repr(s string) string { return strRepr(s) }

// Strip is Python's str.strip() with no arguments.
func Strip(s string) string { return pyStrip(s) }

// Lower is Python's str.lower().
func Lower(s string) string { return pyLower(s) }

func jsonString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// floatRepr is Python's repr() of a finite float: the shortest digits that round-trip, in fixed
// notation with at least one decimal when the exponent is in [-4, 16), else `1e+16`, `1.5e-07`.
func floatRepr(f float64) string {
	if f == 0 {
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // e.g. -1.2345e+06
	mant, expStr, _ := strings.Cut(e, "e")
	exp, _ := strconv.Atoi(expStr)
	neg := strings.HasPrefix(mant, "-")
	mant = strings.TrimPrefix(mant, "-")
	digits := strings.Replace(mant, ".", "", 1)
	sign := ""
	if neg {
		sign = "-"
	}
	if exp < -4 || exp >= 16 {
		m := digits[:1]
		if len(digits) > 1 {
			m += "." + digits[1:]
		}
		es := "+"
		if exp < 0 {
			es = "-"
			exp = -exp
		}
		return fmt.Sprintf("%s%se%s%02d", sign, m, es, exp)
	}
	var s string
	switch {
	case exp < 0:
		s = "0." + strings.Repeat("0", -exp-1) + digits
	case exp+1 >= len(digits):
		s = digits + strings.Repeat("0", exp+1-len(digits)) + ".0"
	default:
		s = digits[:exp+1] + "." + digits[exp+1:]
	}
	return sign + s
}

// pyStr is Python's str(): `True`, `None`, `1.0`, `['a', 1]`, `{'k': 'v'}`. Dict keys print in
// sorted order (Go maps keep no insertion order).
func pyStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return pyRepr(v)
}

func pyRepr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	case float64:
		switch {
		case math.IsNaN(t):
			return "nan"
		case math.IsInf(t, 1):
			return "inf"
		case math.IsInf(t, -1):
			return "-inf"
		}
		return floatRepr(t)
	case string:
		return strRepr(t)
	case []any:
		parts := make([]string, len(t))
		for i, x := range t {
			parts[i] = pyRepr(x)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := sortedKeys(t)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = strRepr(k) + ": " + pyRepr(t[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}

// strRepr is Python's repr() of a str.
func strRepr(s string) string {
	quote := byte('\'')
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(quote):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == utf8.RuneError || r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x7f || unicode.IsPrint(r):
			b.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// typeName is Python's type(v).__name__, for error messages that must not quote the value.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64, int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []any:
		return "list"
	case map[string]any:
		return "dict"
	}
	return fmt.Sprintf("%T", v)
}

// PyInt is Python's int(s) for a decimal string; false where Python raises or the value does not
// fit in an int.
func PyInt(s string) (int, bool) { return pyInt(s) }

// PyFloat is Python's float(s) for a string already stripped of surrounding whitespace: decimal
// and exponent forms, underscores between digits, inf and nan; never hex.
func PyFloat(s string) (float64, bool) { return parsePyFloat(s) }
