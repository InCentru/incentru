// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
)

// Many actions give values that only the system can name: the columns of a query, the attributes of
// an entry. foundNames keeps the names that stood in what an action gave when examples were worked
// out, so that a task that is being written can offer them. It keeps no values.
type foundNames struct {
	mu   sync.Mutex
	kept map[string]*nameTree
}

// nameTree is what stood at a place: an object with these names, a list, a number, or yes or no.
type nameTree struct {
	names         map[string]*nameTree
	list          bool
	number, yesNo bool
}

const (
	foundMost  = 100 // the actions names are kept of
	foundRows  = 50  // the things of a list that are looked at
	foundWide  = 60  // the names in one object
	foundDeep  = 4
	foundLong = 64
)

func foundKey(d Def, input map[string]contract.OwnValue) string {
	if d.ActionOf() == nil {
		return ""
	}
	given, err := json.Marshal(input)
	if err != nil {
		return ""
	}
	return d.Parts[0].Conn.ID + "\x00" + d.ID + "\x00" + string(given)
}

// learn keeps the names in what the step's action gave.
func (x *foundNames) learn(d Def, input map[string]contract.OwnValue, out any) {
	key := foundKey(d, input)
	if key == "" || out == nil {
		return
	}
	f := &nameTree{}
	f.add(out, 0)
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.kept == nil || len(x.kept) >= foundMost {
		x.kept = map[string]*nameTree{}
	}
	x.kept[key] = f
}

// tell puts the names that are known into the shape of what the action gives, where the action's own
// description leaves them open.
func (x *foundNames) tell(d Def, input map[string]contract.OwnValue, s *Shape) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if f := x.kept[foundKey(d, input)]; f != nil {
		f.tell(s)
	}
}

func (f *nameTree) add(v any, deep int) {
	switch v := v.(type) {
	case []any:
		f.list = true
		for _, x := range v[:min(len(v), foundRows)] {
			if _, nested := x.([]any); !nested {
				f.add(x, deep)
			}
		}
	case map[string]any:
		if deep >= foundDeep {
			return
		}
		if f.names == nil {
			f.names = map[string]*nameTree{}
		}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if f.names[k] == nil {
				if len(f.names) >= foundWide || !canName(k) {
					continue
				}
				f.names[k] = &nameTree{}
			}
			f.names[k].add(v[k], deep+1)
		}
	case bool:
		f.yesNo = true
	default:
		if _, ok := numberOf(v); ok {
			if _, text := v.(string); !text {
				f.number = true
			}
		}
	}
}

// canName says a path can go through the name.
func canName(k string) bool {
	return k != "" && len(k) <= foundLong && !strings.ContainsFunc(k, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@$-", r))
	})
}

func (f *nameTree) tell(s *Shape) {
	if s.Items != nil {
		f.tell(s.Items)
		return
	}
	for k, child := range s.Fields {
		if x := f.names[k]; x != nil {
			x.tell(child)
		}
	}
	if !s.Open {
		return
	}
	for k, x := range f.names {
		if s.Fields[k] != nil {
			continue
		}
		if s.Fields == nil {
			s.Fields = map[string]*Shape{}
		}
		child := &Shape{Conn: s.Conn, Path: strings.TrimPrefix(s.Path+"."+k, "."), Label: i18n.V(preview.Humanize(k)), Open: true}
		if x.list {
			child.Items = &Shape{Conn: child.Conn, Path: child.Path, Label: child.Label, Open: true}
			child.Open = false
		}
		child.Number, child.YesNo = x.number && !x.list, x.yesNo && !x.list
		x.tell(child)
		s.Fields[k] = child
	}
}
