// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// ListOf names a field of the things in a list that an action of a connection reads.
type ListOf struct {
	Conn   Conn
	Action string
	Input  map[string]any
	// List is where the things stand in what the action gives. "" is its only list whose things have
	// the field.
	List  string
	Field string
}

// ListValue is a value as it is compared with others: without regard to capitals and spaces around
// it. Hidden says an AI tool gets only a placeholder for it.
type ListValue struct {
	Key    string
	Hidden bool
}

// NoFieldError says that nothing in the list has the field.
type NoFieldError struct{ Field string }

func (e NoFieldError) Error() string {
	return fmt.Sprintf("nothing in the list has the field %q", e.Field)
}

// ErrWhichList says an action gives no list whose things have the field, or several, and none was named.
var ErrWhichList = errors.New("the action gives no list with that field, or several: say which in `list`")

// SystemError is a system's own words about a list it did not give. They can hold a value.
type SystemError struct{ Text string }

func (e SystemError) Error() string { return e.Text }

// EachValue reads the list to its end and gives take the values of the field, those of each thing
// together, which are none when the field is empty. seen makes the copy of an output that an AI tool
// may read. It fails when the end can't be reached, because then nobody knows what is not in the list.
func (e *Engine) EachValue(ctx context.Context, src ListOf, seen func(out any) any, take func(values []ListValue) error) error {
	s := &System{Conn: src.Conn.Name, ConnID: src.Conn.ID, Connector: src.Conn.Connector, Action: true, conn: src.Conn}
	if !s.readOnly(src.Action) {
		return errors.New("the action does not only read")
	}
	path, field, things, found := splitPath(src.List), splitPath(src.Field), 0, false
	key := ""
	if len(path) > 0 {
		key = path[0]
	} else if key = listKey(s, src.Action, field); key != "" {
		path = []string{key}
	}
	msg, err := e.readParts(ctx, s, src.Action, key, src.Input, callInfo{}, func(out any) error {
		if len(path) == 0 {
			m, _ := out.(map[string]any)
			for _, k := range slices.Sorted(maps.Keys(m)) {
				if len(bothAt(both{m[k], m[k]}, field)) == 0 {
					continue
				}
				if _, ok := m[k].([]any); !ok {
					continue
				}
				if len(path) > 0 {
					return ErrWhichList
				}
				path = []string{k}
			}
			if len(path) == 0 {
				return ErrWhichList
			}
			return errKey // the rest is read by this key
		}
		out = withoutStored(out)
		for _, x := range listAt(out, seen(out), path) {
			things++
			var values []ListValue
			for _, v := range bothAt(x, field) {
				found = true
				if k := foldKey(v.real); k != "" {
					values = append(values, ListValue{k, !reflect.DeepEqual(v.real, v.seen)})
				}
			}
			if err := take(values); err != nil {
				return err
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, errKey):
		src.List = path[0]
		return e.EachValue(ctx, src, seen, take)
	case err != nil:
		return err
	case msg != "":
		return SystemError{msg}
	case things > 0 && !found:
		return NoFieldError{src.Field}
	}
	return nil
}

var errKey = errors.New("the list is known now")

// listKey is the name of the one list the action says it gives whose things have the field, or "".
func listKey(s *System, action string, field []string) string {
	a := s.action(action)
	if a == nil {
		return ""
	}
	props, _ := a.OutputSchema["properties"].(map[string]any)
	key := ""
	for k, v := range props {
		p, _ := v.(map[string]any)
		items, _ := p["items"].(map[string]any)
		has, _ := items["properties"].(map[string]any)
		if len(field) == 0 || p["type"] != "array" || has[field[0]] == nil {
			continue
		}
		if key != "" {
			return ""
		}
		key = k
	}
	return key
}

// FoldValue is a value as EachValue gives it.
func FoldValue(v any) string { return foldKey(v) }
