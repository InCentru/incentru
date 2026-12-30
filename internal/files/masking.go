// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/masking"
)

// Masking returns ms for a session that reads the files too. What a file's columns hold is known from
// all of its rows, and the columns the person shows are sent as they are, unless a lock or a secret
// in them says otherwise. Given what it returned before, it starts from the settings under it.
func Masking(ms masking.Settings, all []File) masking.Settings {
	if was, ok := ms.Schemas.(*schemas); ok {
		ms.Schemas = was.under
	}
	ms.Exceptions = slices.DeleteFunc(slices.Clone(ms.Exceptions), func(e masking.Exception) bool { return IsConn(e.Conn) })
	if len(all) == 0 {
		return ms
	}
	with := &schemas{under: ms.Schemas, found: map[string]map[string]masking.Found{}, classes: map[string]map[string]masking.Classed{}}
	for _, f := range all {
		id := f.ConnID()
		if with.found[id] == nil {
			with.found[id], with.classes[id] = map[string]masking.Found{}, map[string]masking.Classed{}
		}
		for _, sh := range f.Sheets {
			for _, c := range sh.Columns {
				name := strings.ToLower(c.Name)
				if c.Result && f.Origin == nil {
					with.classes[id][name] = masking.Classed{Class: masking.Organisational, Source: masking.SourceConnector, Structure: true}
					continue
				}
				with.found[id][name] = stricter(with.found[id][name], evidence(c))
			}
		}
		if f.Origin != nil {
			continue
		}
		for _, c := range f.Shown {
			ms.Exceptions = append(ms.Exceptions, masking.Exception{Field: c, Conn: id, Rule: masking.Real})
		}
	}
	ms.Schemas = with
	if allowed := ms.Allowed; allowed != nil {
		// Rules say what a person sees of a system. A file is the person's own.
		ms.Allowed = func(conn string) ([]string, bool) {
			if IsConn(conn) {
				return nil, true
			}
			return allowed(conn)
		}
	}
	return ms
}

// evidence is what the values of the column say it holds.
func evidence(c Column) masking.Found {
	var found masking.Found
	found.Values, found.Kind, found.Suggest = c.Profile.Signal()
	found.SuggestWhy = c.Profile.SuggestWhy()
	if c.Profile.NonEmpty >= 5 && c.Profile.Found[masking.DetectEmail] == 0 {
		found.NotKinds = []string{"email"}
	}
	return found
}

// stricter puts together what two lists say of columns with the same name.
func stricter(a, b masking.Found) masking.Found {
	out := a
	if out.Values = masking.Stricter(a.Values, b.Values); out.Values != a.Values {
		out.Kind = b.Kind
	}
	if out.Kind != "" {
		out.NotKinds = nil
	} else if a.Values.Class == "" && a.NotKinds == nil {
		out.NotKinds = b.NotKinds
	}
	return out
}

// schemas adds the files to what is known of the connections.
type schemas struct {
	under   masking.Schemas
	found   map[string]map[string]masking.Found
	classes map[string]map[string]masking.Classed
}

func (s *schemas) Classes(conn string) map[string]masking.Classed {
	if IsConn(conn) {
		return s.classes[conn]
	}
	if s.under == nil {
		return nil
	}
	return s.under.Classes(conn)
}

func (s *schemas) Evidence(conn string) map[string]masking.Found {
	if IsConn(conn) {
		return s.found[conn]
	}
	var known map[string]masking.Found
	if e, ok := s.under.(masking.Evidence); ok {
		known = e.Evidence(conn)
	}
	mine := s.found[conn]
	if len(mine) == 0 {
		return known
	}
	out := make(map[string]masking.Found, len(known)+len(mine))
	for name, f := range known {
		out[name] = f
	}
	for name, f := range mine {
		if was, ok := out[name]; ok {
			f = stricter(was, f)
		}
		out[name] = f
	}
	return out
}

// Observe passes on what a system gave. What a file holds is known already.
func (s *schemas) Observe(conn string, v any) {
	if o, ok := s.under.(masking.Observer); ok && !IsConn(conn) {
		o.Observe(conn, v)
	}
}
