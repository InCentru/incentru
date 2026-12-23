// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
)

// fieldsWriter holds back an API answer so that only the fields a request asked for are sent, as
// WordPress does for every REST API route when a request has _fields.
type fieldsWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (f *fieldsWriter) WriteHeader(status int)      { f.status = status }
func (f *fieldsWriter) Write(b []byte) (int, error) { return f.body.Write(b) }

// withFields calls serve and sends its answer, cut to the fields named in the request's _fields.
// Errors are sent whole.
func withFields(w http.ResponseWriter, r *http.Request, serve func(http.ResponseWriter)) {
	want := fieldTree(r.URL.Query().Get("_fields"))
	if len(want) == 0 {
		serve(w)
		return
	}
	f := &fieldsWriter{ResponseWriter: w, status: http.StatusOK}
	serve(f)
	var v any
	if f.status >= 400 || json.Unmarshal(f.body.Bytes(), &v) != nil {
		w.WriteHeader(f.status)
		w.Write(f.body.Bytes())
		return
	}
	if list, ok := v.([]any); ok {
		for i := range list {
			list[i] = keepFields(list[i], want)
		}
	} else {
		v = keepFields(v, want)
	}
	writeJSON(w, f.status, v)
}

// fields is a tree of field names; a nil subtree keeps the whole field.
type fields map[string]fields

// fieldTree reads a list such as "id,billing.email".
func fieldTree(list string) fields {
	root := fields{}
	for _, name := range strings.Split(list, ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		at, parts := root, strings.Split(name, ".")
		for i, part := range parts {
			sub, seen := at[part]
			if seen && sub == nil {
				break // the whole field is kept already
			}
			if i == len(parts)-1 {
				at[part] = nil
				break
			}
			if sub == nil {
				sub = fields{}
				at[part] = sub
			}
			at = sub
		}
	}
	return root
}

// keepFields is v with only the fields wanted. A part of a field can be chosen in an object but not
// inside a list, where WordPress keeps nothing.
func keepFields(v any, want fields) any {
	m, ok := v.(map[string]any)
	if !ok {
		if _, list := v.([]any); list {
			return []any{}
		}
		return v
	}
	out := map[string]any{}
	for name, sub := range want {
		value, has := m[name]
		if !has {
			continue
		}
		if sub != nil {
			value = keepFields(value, sub)
		}
		out[name] = value
	}
	return out
}
