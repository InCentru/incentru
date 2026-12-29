// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/masking"
)

const valuesExt = ".values"

const (
	// maxValues is the most different values of one field that are counted. A field with more has
	// Many set and none of them kept.
	maxValues = 50
	// maxFew is the most different values that are few, minRepeat how often each is there on
	// average when they repeat, and minRead how many values it takes to tell.
	maxFew    = 20
	minRepeat = 2
	minRead   = 6
	// maxValueLength is the longest value, in characters, that can be one of a few.
	maxValueLength = 64
	// maxValueFields is the most fields of one list that are counted, and maxMailNames the most
	// names taken from its email addresses.
	maxValueFields = 500
	maxMailNames   = 20_000
)

// FieldValues says which values one field has in the records a list gave, and how often.
type FieldValues struct {
	// Read is how many values were read, and Distinct how many different ones there are, up to
	// maxValues.
	Read     int  `json:"read"`
	Distinct int  `json:"distinct"`
	Many     bool `json:"many,omitempty"`
	// Number says that some are numbers or amounts, Odd that some are a date, an address, a secret, a
	// contact detail or a longer text, and People that they name people the same records have an
	// email address of.
	Number bool `json:"number,omitempty"`
	Odd    bool `json:"odd,omitempty"`
	People bool `json:"people,omitempty"`
	// Who says the field's name, or that of a thing it is part of, tells who did or has something.
	Who bool `json:"who,omitempty"`
	// Top are the values, the most frequent first. It is empty when they are not kept.
	Top []ValueCount `json:"top,omitempty"`
}

// ValueCount is a value and how often it was read.
type ValueCount struct {
	Value string `json:"value"`
	Times int    `json:"times"`
}

// Repeats says a few different values stand in many records.
func (v FieldValues) Repeats() bool {
	return v.Plain() && !v.Number && v.Distinct <= maxFew && v.Read >= minRead && v.Read >= minRepeat*v.Distinct
}

// Plain says the values can be those of a status or a kind: there is more than one, not too many,
// and none says who somebody is.
func (v FieldValues) Plain() bool { return v.Distinct > 1 && !v.Many && !v.Odd && !v.People }

// with is v together with the values of the same field in another list.
func (v FieldValues) with(o FieldValues) FieldValues {
	kept := len(v.Top) == v.Distinct && len(o.Top) == o.Distinct
	v.Read += o.Read
	v.Many, v.Number, v.Odd = v.Many || o.Many, v.Number || o.Number, v.Odd || o.Odd
	v.People, v.Who = v.People || o.People, v.Who || o.Who
	if !kept || v.Many || v.Odd {
		v.Distinct, v.Top = max(v.Distinct, o.Distinct), nil
		return v
	}
	times := map[string]int{}
	for _, x := range append(slices.Clone(v.Top), o.Top...) {
		times[x.Value] += x.Times
	}
	v.Top, v.Distinct, v.Many = topValues(times), len(times), len(times) > maxValues
	if v.Many {
		v.Top = nil
	}
	return v
}

func topValues(times map[string]int) []ValueCount {
	out := make([]ValueCount, 0, len(times))
	for value, n := range times {
		out = append(out, ValueCount{value, n})
	}
	slices.SortFunc(out, func(a, b ValueCount) int {
		return cmp.Or(cmp.Compare(b.Times, a.Times), cmp.Compare(a.Value, b.Value))
	})
	return out
}

// valueCounter counts the values of each field, by its lower-case name, in the records of one list.
type valueCounter struct {
	fields map[string]*FieldValues
	times  map[string]map[string]int
	// names are the words before the "@" of the email addresses in the records.
	names map[string]bool
}

func newValueCounter() *valueCounter {
	return &valueCounter{fields: map[string]*FieldValues{}, times: map[string]map[string]int{}, names: map[string]bool{}}
}

// record counts the values of one record.
func (c *valueCounter) record(v any) { c.add("", false, v) }

// add counts the values of a field, or of what is in it. who says its name, or that of a thing it is
// part of, tells who did or has something.
func (c *valueCounter) add(field string, who bool, v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			// The name as the system writes it: "closedBy" says more than "closedby".
			c.add(strings.ToLower(k), who || masking.SaysWho(k), item)
		}
	case []any:
		for _, item := range x {
			c.add(field, who, item)
		}
	case string:
		if x = strings.TrimSpace(x); x != "" {
			c.count(field, who, x, amount.MatchString(x))
		}
	case float64:
		c.count(field, who, strconv.FormatFloat(x, 'f', -1, 64), true)
	}
}

func (c *valueCounter) count(field string, who bool, value string, number bool) {
	f := c.fields[field]
	if f == nil {
		if field == "" || len(c.fields) >= maxValueFields {
			return
		}
		f = &FieldValues{}
		c.fields[field], c.times[field] = f, map[string]int{}
	}
	f.Read++
	f.Who = f.Who || who
	if number {
		f.Number = true
	}
	if at := strings.IndexByte(value, '@'); at > 0 && len(c.names) < maxMailNames && masking.Detect(value) == masking.DetectEmail {
		c.names[strings.ToLower(value[:at])] = true
		for _, w := range nameWords(value[:at]) {
			c.names[w] = true
		}
	}
	if f.Many || f.Odd {
		return
	}
	if _, seen := c.times[field][value]; !seen {
		if f.Odd = odd(value); f.Odd {
			c.times[field] = nil
			return
		}
		if len(c.times[field]) == maxValues {
			f.Many = true
			c.times[field] = nil
			return
		}
	}
	c.times[field][value]++
	f.Distinct = len(c.times[field])
}

// done is what was counted. keep says to keep the values themselves too.
func (c *valueCounter) done(keep bool) map[string]FieldValues {
	out := make(map[string]FieldValues, len(c.fields))
	for name, f := range c.fields {
		v := *f
		if !v.Many && !v.Odd {
			v.Top = topValues(c.times[name])
			v.People = v.NamePeople(c.names)
			if !keep || v.People {
				v.Top = nil
			}
		}
		out[name] = v
	}
	return out
}

// NamePeople says at least half of the different values are the names in names: a whole one, or
// each of the value's words. The names are lower-case.
func (v FieldValues) NamePeople(names map[string]bool) bool {
	n := 0
	for _, x := range v.Top {
		words := nameWords(x.Value)
		if names[strings.ToLower(x.Value)] || len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !names[w] }) {
			n++
		}
	}
	return n > 0 && 2*n >= len(v.Top)
}

// LooksNamed says at least half of the different values are written as people's names are: two to
// four words, each with a capital.
func (v FieldValues) LooksNamed() bool {
	n := 0
	for _, x := range v.Top {
		words := strings.FieldsFunc(x.Value, func(r rune) bool { return unicode.IsSpace(r) || r == ',' })
		if len(words) > 1 && len(words) < 5 && !slices.ContainsFunc(words, func(w string) bool {
			first, _ := utf8.DecodeRuneInString(w)
			return !unicode.IsUpper(first) || strings.ContainsFunc(w, unicode.IsDigit)
		}) {
			n++
		}
	}
	return n > 0 && 2*n >= len(v.Top)
}

// nameWords are the lower-case words of a name, a login or an address, without single letters.
func nameWords(s string) []string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
	return slices.DeleteFunc(words, func(w string) bool { return utf8.RuneCountInString(w) < 2 })
}

var (
	// amount is a number, also one with a unit: "12", "1.2 GB", "40%".
	amount    = regexp.MustCompile(`^[-+]?\d[\d.,:]*\s?(?:\p{L}{1,4}|%)?$`)
	datedText = regexp.MustCompile(`^(?:\d{4}[-./]\d{1,2}[-./]\d{1,2}|\d{1,2}[-./]\d{1,2}[-./]\d{2,4})`)
)

// odd says a value cannot be one of a few that a status or a kind has.
func odd(value string) bool {
	return utf8.RuneCountInString(value) > maxValueLength || strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) ||
		strings.Contains(value, "://") || datedText.MatchString(value) || masking.SecretValue(value) || masking.Detect(value) != ""
}

// valuesFile holds what was counted in each list of a connection, by KindKey, then by field.
type valuesFile map[string]map[string]FieldValues

func valuesName(conn string) string { return "incentru-index-values:" + conn }

// saveValues keeps, for the connection's lists as spec has them now, what was counted in those
// read whole and what an earlier refresh counted in the others. Without keep no value stays.
func (s *Store) saveValues(c Conn, read valuesFile, keep bool) error {
	old, err := s.loadValues(c.ID)
	if err != nil {
		old = nil // sealed under another key, or damaged: start again
	}
	next := valuesFile{}
	for i := range c.Spec.Kinds {
		key := KindKey(c.Spec.Kinds[i].Kind, entryOf(c.Spec.Kinds, i))
		fields, ok := read[key]
		if !ok {
			fields = old[key]
		}
		if len(fields) == 0 {
			continue
		}
		next[key] = maps.Clone(fields)
		if !keep {
			for name, v := range fields {
				v.Top = nil
				next[key][name] = v
			}
		}
	}
	if err := s.ensure(); err != nil {
		return err
	}
	b, err := s.seal(valuesName(c.ID), next)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), c.ID+valuesExt, b, 0o600)
}

func (s *Store) loadValues(conn string) (valuesFile, error) {
	b, err := os.ReadFile(filepath.Join(s.dir(), conn+valuesExt))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out valuesFile
	return out, s.open(valuesName(conn), b, &out)
}

// Values says, by lower-case field name, which values the records read from the connection have.
// It is nil when none were read. The values are the person's data: they are for the person alone.
func (s *Store) Values(conn string) (map[string]FieldValues, error) {
	lists, err := s.loadValues(conn)
	if err != nil || len(lists) == 0 {
		return nil, err
	}
	out := map[string]FieldValues{}
	for _, key := range slices.Sorted(maps.Keys(lists)) {
		for name, v := range lists[key] {
			if have, ok := out[name]; ok {
				v = have.with(v)
			}
			out[name] = v
		}
	}
	return out, nil
}

// PeopleNames are the names, logins and addresses of the people in the snapshots, and the words of
// their names, all lower-case.
func PeopleNames(snaps []*Snapshot) map[string]bool {
	out := map[string]bool{}
	for _, s := range snaps {
		for i := range s.Accounts {
			a := &s.Accounts[i]
			for _, text := range append(a.AllEmails(), a.Name, a.Login) {
				if text = strings.ToLower(strings.TrimSpace(text)); text != "" {
					out[text] = true
				}
			}
			for _, w := range nameWords(a.Name) {
				out[w] = true
			}
		}
	}
	return out
}
