// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"encoding/json"
	"errors"
	"io"
)

// A snapshot can hold a hundred thousand things, so it is written and read one thing at a time
// rather than as one piece of JSON.

func writeJSON(w io.Writer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

// write writes the snapshot as a JSON object: its lists last, the accounts first of them.
func (s *Snapshot) write(w io.Writer) error {
	rest := *s
	rest.Accounts, rest.Groups, rest.Records = nil, nil, nil
	head, err := json.Marshal(&rest)
	if err != nil {
		return err
	}
	if _, err := w.Write(head[:len(head)-1]); err != nil {
		return err
	}
	if err := errors.Join(writeList(w, "accounts", s.Accounts), writeList(w, "groups", s.Groups), writeList(w, "records", s.Records)); err != nil {
		return err
	}
	_, err = io.WriteString(w, "}")
	return err
}

// writeList adds the list key to an object that already has another key. An empty one is left out.
func writeList[T any](w io.Writer, key string, list []T) error {
	if len(list) == 0 {
		return nil
	}
	before := `,"` + key + `":[`
	for i := range list {
		if _, err := io.WriteString(w, before); err != nil {
			return err
		}
		if err := writeJSON(w, &list[i]); err != nil {
			return err
		}
		before = ","
	}
	_, err := io.WriteString(w, "]")
	return err
}

// read fills the snapshot from its JSON.
func (s *Snapshot) read(r io.Reader) error {
	dec := json.NewDecoder(r)
	if t, err := dec.Token(); err != nil {
		return err
	} else if t != json.Delim('{') {
		return errors.New("the index file holds no snapshot")
	}
	same, rest := shared{}, map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch key, _ := t.(string); key {
		case "accounts":
			s.Accounts, err = readList(dec, same.account)
		case "groups":
			s.Groups, err = readList(dec, same.group)
		case "records":
			s.Records, err = readList(dec, same.record)
		default:
			var raw json.RawMessage
			err = dec.Decode(&raw)
			rest[key] = raw
		}
		if err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	raw, err := json.Marshal(rest)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, s)
}

func readList[T any](dec *json.Decoder, each func(*T)) ([]T, error) {
	t, err := dec.Token()
	if err != nil || t == nil {
		return nil, err
	}
	if t != json.Delim('[') {
		return nil, errors.New("a list of the index file is not one")
	}
	var out []T
	for dec.More() {
		var x T
		if err := dec.Decode(&x); err != nil {
			return nil, err
		}
		each(&x)
		out = append(out, x)
	}
	_, err = dec.Token()
	return out, err
}

// shared keeps one copy of each text that things repeat, such as the id of a person in every
// group they are in.
type shared map[string]string

func (m shared) of(texts ...*string) {
	for _, t := range texts {
		if one, ok := m[*t]; ok {
			*t = one
		} else {
			m[*t] = *t
		}
	}
}

func (m shared) all(list []string) {
	for i := range list {
		m.of(&list[i])
	}
}

func (m shared) facts(list []Fact) {
	for i := range list {
		m.of(&list[i].Label, &list[i].Value)
	}
}

func (m shared) kept(k *Kept) {
	m.all(k.Empty)
	if k.SyncedFrom != nil {
		m.of(k.SyncedFrom)
	}
}

func (m shared) account(a *Account) {
	m.of(&a.ID)
	m.all(a.NotKnown)
	m.all(a.Groups)
	m.all(a.Roles)
	m.facts(a.Facts)
	m.kept(&a.Kept)
}

func (m shared) group(g *Group) {
	m.all(g.Members)
	m.facts(g.Facts)
	m.kept(&g.Kept)
}

func (m shared) record(r *Record) {
	m.of(&r.Kind, &r.Entry, &r.State)
	m.facts(r.Facts)
	m.kept(&r.Kept)
	for i := range r.Links {
		l := &r.Links[i]
		m.of(&l.Label, &l.Kind)
		m.all(l.Values)
	}
}
