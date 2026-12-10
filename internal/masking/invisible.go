// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"fmt"
	"strings"
	"unicode"
)

// invisible reports whether r is a character that changes how text reads without showing: a
// format character (zero-width spaces and joiners, the word joiner, the byte order mark, the soft
// hyphen, the bidirectional embeddings, overrides, isolates and marks, the tag characters
// U+E0000–U+E007F) or a variation selector. Such characters can hide words from a person who
// reads the text while a model still reads them, or make text read in another order.
func invisible(r rune) bool {
	return unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r)
}

// CleanText returns s without its invisible characters, and how many it removed. Removing
// joiners and variation selectors also changes how some emoji and some scripts look.
func CleanText(s string) (string, int) {
	n := 0
	for _, r := range s {
		if invisible(r) {
			n++
		}
	}
	if n == 0 {
		return s, 0
	}
	return strings.Map(func(r rune) rune {
		if invisible(r) {
			return -1
		}
		return r
	}, s), n
}

// ShowInvisible returns s with each invisible character written out as ⟨U+XXXX⟩, so that a
// person can see it.
func ShowInvisible(s string) string {
	if !strings.ContainsFunc(s, invisible) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if invisible(r) {
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Report says what masking a result sent of its free text.
type Report struct {
	// Written is how many free texts were sent as written, with only the values of their record
	// hidden or none.
	Written int
	// Summaries is how many free texts were sent with a summary a local model wrote.
	Summaries int
	// Removed is how many invisible characters were removed from values sent as written.
	Removed int
	// Fields counts, by field name, what was sent of each field's values.
	Fields map[string]*FieldTally
}

// UntrustedKey is the key of the object a free text sent as written comes in when
// Settings.MarkText is set: {"untrusted_text": text}.
const UntrustedKey = "untrusted_text"

// cleanWritten is CleanText for a value sent as written: the count goes on rep, which may be
// nil, and a secret the removed characters split is cut out.
func cleanWritten(text string, rep *Report) string {
	text, n := CleanText(text)
	if n > 0 {
		text = HideSecrets(text)
		if rep != nil {
			rep.Removed += n
		}
	}
	return text
}

// written counts a free text sent as written and, when MarkText is set, puts it in its data
// block. Empty text is sent as it is.
func (s Settings) written(v any) any {
	if text, ok := v.(string); ok && strings.TrimSpace(text) == "" {
		return v
	}
	if p, isPlain := v.(plain); isPlain {
		if text, ok := p.v.(string); ok && strings.TrimSpace(text) == "" {
			return v
		}
	}
	if s.report != nil {
		s.report.Written++
	}
	if !s.MarkText {
		return v
	}
	return map[string]any{UntrustedKey: v}
}

// markWritten is written for a free text or a list of them, each text counted and marked on its
// own.
func markWritten(v any, s Settings) any {
	list, ok := v.([]any)
	if !ok {
		return s.written(v)
	}
	for i, item := range list {
		list[i] = s.written(item)
	}
	return list
}
