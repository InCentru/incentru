package roster

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The contract's statements are parsed strictly, so that the node and the console never read the
// same bytes differently ("Signed statements" in contracts/member-trust.md). The decoder walks
// tokens itself instead of decoding into structs, because encoding/json takes the last of a
// repeated name, matches names without regard to case and turns lone surrogates into U+FFFD.

const maxDepth = 32

var integerRE = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// maxSafe is Number.MAX_SAFE_INTEGER, the largest seq the console can hold exactly.
const maxSafe = 1<<53 - 1

type object map[string]any

// parseObject decodes a statement that must be one JSON object.
func parseObject(data []byte, what string) (object, error) {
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

func decodeObject(d *json.Decoder, what string, depth int) (object, error) {
	out := object{}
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

// onlyFields refuses a name outside allowed (names are compared exactly, so another case is
// unknown).
func onlyFields(o object, what string, allowed ...string) error {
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

func str(o object, key, what string) (string, error) {
	s, ok := o[key].(string)
	if !ok {
		return "", fmt.Errorf("the %s's %s is not a string", what, key)
	}
	return s, nil
}

// integer returns o[key] when it is an integer, or ok false.
func integer(o object, key string) (int64, bool) {
	n, ok := o[key].(json.Number)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseInt(string(n), 10, 64)
	if err != nil || v > maxSafe || v < -maxSafe {
		return 0, false
	}
	return v, true
}

// isOne reports whether o[key] is the number 1 (TS: `o[key] === 1`).
func isOne(o object, key string) bool {
	v, ok := integer(o, key)
	return ok && v == 1
}
