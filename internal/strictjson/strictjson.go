// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package strictjson reads signed statements strictly, so that two programs never read the same
// bytes differently. It walks tokens itself instead of decoding into structs, because encoding/json
// takes the last of a repeated name, matches names without regard to case and turns lone
// surrogates into U+FFFD.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxDepth = 32

var integerRE = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// MaxSafe is Number.MAX_SAFE_INTEGER, the largest seq the console can hold exactly.
const MaxSafe = 1<<53 - 1

// Object is a parsed JSON object. A value is an Object, []any, json.Number (always an integer),
// string, bool or nil.
type Object map[string]any

// Parse decodes a statement that must be one JSON object.
func Parse(data []byte, what string) (Object, error) {
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) || !utf8.Valid(data) {
		return nil, fmt.Errorf("the %s is not JSON", what)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	tok, err := d.Token()
	if err != nil {
		return nil, fmt.Errorf("the %s is not JSON", what)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("the %s is not a JSON object", what)
	}
	v, err := decodeObject(d, what, 1)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("the %s is not JSON", what)
	}
	return v, nil
}

func decodeObject(d *json.Decoder, what string, depth int) (Object, error) {
	out := Object{}
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("the %s is not JSON", what)
		}
		name, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("the %s is not JSON", what)
		}
		if strings.ContainsRune(name, utf8.RuneError) {
			return nil, fmt.Errorf("the %s has a field name that isn't valid text", what)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("the %s repeats the field %q", what, name)
		}
		v, err := decodeValue(d, what, depth)
		if err != nil {
			return nil, err
		}
		out[name] = v
	}
	if _, err := d.Token(); err != nil { // the closing brace
		return nil, fmt.Errorf("the %s is not JSON", what)
	}
	return out, nil
}

func decodeValue(d *json.Decoder, what string, depth int) (any, error) {
	tok, err := d.Token()
	if err != nil {
		return nil, fmt.Errorf("the %s is not JSON", what)
	}
	switch t := tok.(type) {
	case json.Delim:
		if depth >= maxDepth {
			return nil, fmt.Errorf("the %s is nested too deeply", what)
		}
		if t == '{' {
			return decodeObject(d, what, depth+1)
		}
		list := []any{}
		for d.More() {
			v, err := decodeValue(d, what, depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		if _, err := d.Token(); err != nil { // the closing bracket
			return nil, fmt.Errorf("the %s is not JSON", what)
		}
		return list, nil
	case json.Number:
		if !integerRE.MatchString(string(t)) {
			return nil, fmt.Errorf("the %s has a number that isn't written as an integer", what)
		}
		return t, nil
	case string:
		// Go turns an escaped lone surrogate into U+FFFD where JavaScript keeps it, so a string
		// holding U+FFFD could read differently in the console: refuse it.
		if strings.ContainsRune(t, utf8.RuneError) {
			return nil, fmt.Errorf("the %s has a string that isn't valid text", what)
		}
		return t, nil
	default: // bool or nil
		return t, nil
	}
}

// OnlyFields refuses a name outside allowed (names are compared exactly, so another case is
// unknown).
func OnlyFields(o Object, what string, allowed ...string) error {
	for name := range o {
		known := false
		for _, a := range allowed {
			if name == a {
				known = true
				break
			}
		}
		if !known {
			return fmt.Errorf("the %s has an unknown field %q", what, name)
		}
	}
	return nil
}

// Str returns o[key], which must be a string.
func Str(o Object, key, what string) (string, error) {
	s, ok := o[key].(string)
	if !ok {
		return "", fmt.Errorf("the %s's %s is not a string", what, key)
	}
	return s, nil
}

// Integer returns o[key] when it is an integer, or ok false.
func Integer(o Object, key string) (int64, bool) {
	n, ok := o[key].(json.Number)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseInt(string(n), 10, 64)
	if err != nil || v > MaxSafe || v < -MaxSafe {
		return 0, false
	}
	return v, true
}

// IsOne reports whether o[key] is the number 1 (TS: `o[key] === 1`).
func IsOne(o Object, key string) bool {
	v, ok := Integer(o, key)
	return ok && v == 1
}

// Decode parses data as Parse does and fills v, a pointer to a struct. A name v has no field for, in
// that exact spelling, is refused at any depth, and so is a null.
func Decode(data []byte, what string, v any) error {
	o, err := Parse(data, what)
	if err != nil {
		return err
	}
	if err := fits(o, reflect.TypeOf(v).Elem(), what); err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		var wrong *json.UnmarshalTypeError
		if errors.As(err, &wrong) {
			return fmt.Errorf("the %s's %s is not of the right type", what, wrong.Field)
		}
		return fmt.Errorf("the %s can't be read: %w", what, err)
	}
	return nil
}

var unmarshaler = reflect.TypeFor[json.Unmarshaler]()

// fits checks the names in v against the JSON names of t.
func fits(v any, t reflect.Type, what string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if v == nil {
		return fmt.Errorf("the %s holds a null", what)
	}
	if reflect.PointerTo(t).Implements(unmarshaler) {
		return nil
	}
	switch v := v.(type) {
	case Object:
		if t.Kind() == reflect.Map {
			for _, e := range v {
				if err := fits(e, t.Elem(), what); err != nil {
					return err
				}
			}
		}
		if t.Kind() != reflect.Struct {
			return nil // Unmarshal says what is wrong
		}
		fields := map[string]reflect.Type{}
		names := make([]string, 0, t.NumField())
		for f := range t.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			fields[name] = f.Type
			names = append(names, name)
		}
		if err := OnlyFields(v, what, names...); err != nil {
			return err
		}
		for name, e := range v {
			if err := fits(e, fields[name], what); err != nil {
				return err
			}
		}
	case []any:
		if t.Kind() == reflect.Slice {
			for _, e := range v {
				if err := fits(e, t.Elem(), what); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
