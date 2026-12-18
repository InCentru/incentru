// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// heldBack is a free text as the model gets it in place of the text: the text's placeholder, its
// length in characters and its language, when that is clear. Text that is empty or only white
// space names nobody and is sent as it is, which also tells the model it is empty.
func heldBack(text string, t *Table, conn string) any {
	if strings.TrimSpace(text) == "" {
		return text
	}
	out := map[string]any{"text": t.tokenOf(text, "text", conn), "characters": utf8.RuneCountInString(text)}
	if lang := Language(text); lang != "" {
		out["language"] = lang
	}
	return out
}

// hideInText returns v, a free text or a list of them, with the values of its record hidden. ok
// is false when v is not text, and the value is then masked as any other.
// Invisible characters are removed first and counted on rep, which may be nil.
func hideInText(v any, record func() *recordNames, rep *Report) (any, bool) {
	switch x := v.(type) {
	case string:
		return record().hide(cleanWritten(x, rep)), true
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out[i] = record().hide(cleanWritten(s, rep))
		}
		return out, true
	}
	return nil, false
}

// personKinds are the kinds of placeholder that stand for a person's value.
var personKinds = map[string]bool{"email": true, "phone": true, "name": true, "id": true}

// recordNames are the values one record holds, for hiding them in that record's free text: the
// record is the object that holds the text field, with the objects and lists under it, never the
// objects around it. A value whose rule is standin or hints is replaced by the placeholder it gets as a
// field; one whose rule is never by Withheld; one sent as it is stays. For a name or an email the
// parts of the value count too (the words of "Ada Example", the words before the @ of an email),
// as whole words, so "Ada" in the text is the person, not the start of "Adam" or "Canada". A part
// gets its own placeholder, tied to its value's ("[name 1 part 1]"), that fills in to the word as
// the text writes it.
type recordNames struct {
	t        *Table
	conn     string
	withheld string
	values   []string             // the values to look for, as written
	by       map[string]candidate // folded value → what replaces it
}

// candidate is what replaces a value found in the text. A lower rank wins when two values fold
// the same: a value never sent, then a whole value, then a part of a name, then of an email, then
// a value of the chat's table.
type candidate struct {
	value    any
	kind     string
	withheld bool
	part     bool
	number   bool
	// known is a value the chat's table holds already, outside this record.
	known bool
	rank  int
}

func newRecordNames(record map[string]any, t *Table, s Settings, conn string) *recordNames {
	n := &recordNames{t: t, conn: conn, withheld: s.withheld(), by: map[string]candidate{}}
	n.walk(record, "", false, s)
	// A person's value the chat already holds behind a placeholder (an email, a phone number, a
	// name or an id) keeps it in the text, though this record does not hold it: the model never
	// gets both a placeholder and its value. It is matched as a whole word.
	var known []string
	for tok, v := range t.m {
		if _, _, part := partOf(tok); part {
			continue // a part stands for a word of one record's text, not for a person
		}
		if text, ok := v.(string); ok && personKinds[KindOf(tok)] {
			known = append(known, text)
		}
	}
	sort.Strings(known)
	for _, text := range known {
		n.add(text, candidate{value: text, known: true, rank: 4})
	}
	return n
}

func (n *recordNames) walk(v any, field string, never bool, s Settings) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys) // of two fields with the same part, the first in this order wins
		for _, k := range keys {
			if !never && s.isText(k, n.conn) {
				continue // other texts name nobody by themselves
			}
			n.walk(x[k], k, never || s.Rule(k, n.conn) == Never, s)
		}
		return
	case []any:
		for _, item := range x {
			n.walk(item, field, never, s)
		}
		return
	case nil, bool:
		return
	}
	text, number := scalarText(v)
	rule := s.Rule(field, n.conn)
	switch {
	case never || rule == Never:
		n.add(text, candidate{withheld: true, rank: 0})
	case rule == Standin || rule == Hints || rule == Summary || rule == Record: // on a value that is not free text, a placeholder
		kind := s.kindOf(field, n.conn)
		n.add(text, candidate{value: v, kind: kind, number: number, rank: 1})
		switch kind {
		case "name":
			n.addParts(text, candidate{value: v, kind: kind, part: true, rank: 2})
		case "email":
			local, _, _ := strings.Cut(text, "@")
			n.addParts(local, candidate{value: v, kind: kind, part: true, rank: 3})
		}
	}
}

func (n *recordNames) addParts(text string, c candidate) {
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return !wordRune(r) }) {
		if utf8.RuneCountInString(part) >= minKnown {
			n.add(part, c)
		}
	}
}

func (n *recordNames) add(text string, c candidate) {
	if utf8.RuneCountInString(text) < minKnown {
		return
	}
	k := fold(text)
	if have, ok := n.by[k]; ok && have.rank <= c.rank {
		return
	}
	if _, ok := n.by[k]; !ok {
		n.values = append(n.values, text)
	}
	n.by[k] = c
}

// hide returns text with the record's values in it replaced.
func (n *recordNames) hide(text string) string {
	whole := map[string]bool{}
	for k, c := range n.by {
		// A part is a word of a value, and a number inside a longer number is another number.
		whole[k] = c.part || c.number || c.known
	}
	return replaceKnown(text, n.values, whole, func(value, matched string) string {
		c := n.by[fold(value)]
		if c.withheld {
			return n.withheld
		}
		if c.known {
			return n.t.byVal[valueKey(c.value)]
		}
		tok := n.t.tokenOf(c.value, c.kind, n.conn)
		if c.part {
			return n.t.partToken(tok, matched, n.conn)
		}
		return tok
	})
}

// scalarText is how a value reads in text, and whether it is a number.
func scalarText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, false
	case json.Number:
		return x.String(), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case float32, int, int64, int32, uint64, uint32:
		return fmt.Sprint(x), true
	}
	return fmt.Sprint(v), false
}
