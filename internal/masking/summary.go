// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Draft is what a model on the machine read in a free text: what the writer wants, the facts the
// text gives, the systems or settings it is about, and the personal values it holds, copied as
// written.
type Draft struct {
	Intent   string
	Facts    []string
	Concerns []string
	Personal []string
}

// Summarizer reads a free text and returns its draft. The text it gets has the values of the
// record that holds it already replaced by placeholders. An implementation bounds its own time;
// any error makes the text go out as its placeholder alone.
type Summarizer interface {
	Summarize(text string) (Draft, error)
}

// Removed is what replaces a placeholder in a summary that the text the model read did not hold:
// such a placeholder could fill in a value the text never named.
const Removed = "[removed]"

// Limits of a summary, in characters and items.
const (
	maxIntent   = 200
	maxFacts    = 6
	maxFact     = 200
	maxConcerns = 8
	maxConcern  = 80
	// echoWords is the most consecutive words of the text an item may repeat: an item that
	// repeats this many is a copy, not a summary, and is dropped.
	echoWords = 8
)

// summariseText returns v, a free text or a list of them, as summarise sends it. ok is false
// when v is not text, and the value is then masked as any other.
func summariseText(v any, t *Table, s Settings, conn string, record func() *recordNames) (any, bool) {
	switch x := v.(type) {
	case string:
		return summarise(x, t, s, conn, record), true
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			out[i] = summarise(HideSecrets(text), t, s, conn, record)
		}
		return out, true
	}
	return nil, false
}

// summarise returns a free text as the model gets it under the summary rule: what heldBack gives,
// with "summary" added, {"intent": ..., "facts": [...], "concerns": [...]}, empty parts left
// out. The local model reads the text with the record's values already hidden. Every string it
// returns is cleaned (see cleaner) so that the personal values of the text are placeholders,
// tied to conn. With no summarizer, an error, or nothing left of the intent and facts, the
// text's placeholder goes alone.
func summarise(text string, t *Table, s Settings, conn string, record func() *recordNames) any {
	held := heldBack(text, t, conn)
	out, ok := held.(map[string]any)
	if !ok || s.Summarizer == nil {
		return held
	}
	source, _ := CleanText(text) // the model reads the text without its invisible characters
	input := record().hide(source)
	draft, err := s.Summarizer.Summarize(input)
	if err != nil {
		return held
	}
	draft.Intent = cleanWritten(draft.Intent, s.report)
	for _, list := range [][]string{draft.Facts, draft.Concerns} {
		for i := range list {
			list[i] = cleanWritten(list[i], s.report)
		}
	}
	c := newCleaner(source, input, draft.Personal, t, record(), conn)
	summary := map[string]any{}
	if intent := c.item(draft.Intent, maxIntent); intent != "" {
		summary["intent"] = intent
	}
	if facts := c.items(draft.Facts, maxFacts, maxFact); len(facts) > 0 {
		summary["facts"] = facts
	}
	if len(summary) == 0 {
		return held
	}
	if concerns := c.items(draft.Concerns, maxConcerns, maxConcern); len(concerns) > 0 {
		summary["concerns"] = concerns
	}
	out["summary"] = summary
	if s.report != nil {
		s.report.Summaries++
	}
	return out
}

// cleaner makes a local model's output safe to send: every value of the text it repeats becomes
// a placeholder.
type cleaner struct {
	t      *Table
	record *recordNames
	conn   string
	// tokens are the placeholders the model's input held, the only ones its output may use.
	tokens map[string]bool
	// personal are the values the model listed as personal, as the text spells them.
	personal []string
	// named are the words the text writes with a capital where no sentence starts, as spelt.
	named []string
	// grams are the runs of echoWords consecutive words of the input, folded.
	grams map[string]bool
}

func newCleaner(source, input string, personal []string, t *Table, record *recordNames, conn string) *cleaner {
	c := &cleaner{t: t, record: record, conn: conn, tokens: map[string]bool{}, grams: map[string]bool{}}
	for _, tok := range tokenRE.FindAllString(input, -1) {
		c.tokens[tok] = true
	}
	c.personal = inSource(source, personal)
	c.named = namedWords(source)
	words := foldedWords(input)
	for i := 0; i+echoWords <= len(words); i++ {
		c.grams[strings.Join(words[i:i+echoWords], " ")] = true
	}
	return c
}

// inSource returns the values of list that the source holds as whole words, case ignored, as the
// source spells them. Values shorter than 3 characters and values that hold a placeholder are
// left out.
func inSource(source string, list []string) []string {
	var values []string
	whole := map[string]bool{}
	for _, v := range list {
		v = strings.TrimSpace(v)
		if utf8.RuneCountInString(v) < minKnown || keepRE.MatchString(v) {
			continue
		}
		values = append(values, v)
		whole[fold(v)] = true
	}
	var found []string
	seen := map[string]bool{}
	replaceKnown(source, values, whole, func(_, matched string) string {
		if !seen[matched] {
			seen[matched] = true
			found = append(found, matched)
		}
		return matched
	})
	return found
}

// namedWords returns the words of at least 3 characters that text writes with a capital where
// no sentence starts: the likely names. All-capital words of at most 5 characters (VPN, SSO) are
// left out, as they are usually the names of systems.
func namedWords(text string) []string {
	var out []string
	seen := map[string]bool{}
	start := true // a sentence starts at the beginning of the text
	i := 0
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !wordRune(r) {
			if r == '.' || r == '!' || r == '?' || r == '\n' || r == ':' {
				start = true
			}
			i += size
			continue
		}
		j := i
		for j < len(text) {
			r2, s2 := utf8.DecodeRuneInString(text[j:])
			if !wordRune(r2) {
				break
			}
			j += s2
		}
		word := text[i:j]
		if !start && unicode.IsUpper(r) && utf8.RuneCountInString(word) >= minKnown && !shortCaps(word) && !seen[word] {
			seen[word] = true
			out = append(out, word)
		}
		start = false
		i = j
	}
	return out
}

// shortCaps reports whether word is all capitals (and digits), at most 5 characters long.
func shortCaps(word string) bool {
	if utf8.RuneCountInString(word) > 5 {
		return false
	}
	for _, r := range word {
		if unicode.IsLower(r) {
			return false
		}
	}
	return true
}

// foldedWords returns the words of text, folded and without the punctuation around them.
func foldedWords(text string) []string {
	var out []string
	for _, w := range strings.Fields(text) {
		w = strings.TrimFunc(w, func(r rune) bool { return !wordRune(r) && r != '[' && r != ']' })
		if w != "" {
			out = append(out, fold(w))
		}
	}
	return out
}

// echoes reports whether s repeats echoWords or more consecutive words of the input.
func (c *cleaner) echoes(s string) bool {
	words := foldedWords(s)
	for i := 0; i+echoWords <= len(words); i++ {
		if c.grams[strings.Join(words[i:i+echoWords], " ")] {
			return true
		}
	}
	return false
}

// keepRE matches what a cleaned string keeps as it is: a placeholder, a field never sent, or a
// placeholder already removed.
var keepRE = regexp.MustCompile(tokenRE.String() + `|` + regexp.QuoteMeta(Withheld) + `|` + regexp.QuoteMeta(Removed))

var (
	// emailRE matches an email address.
	emailRE = regexp.MustCompile(`[\p{L}\p{N}._%+\-]+@[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)+`)
	// numberRE matches a run of digits that may hold spaces, dots, dashes, slashes, a plus and
	// brackets: a phone number, an id, an account number, a date.
	numberRE = regexp.MustCompile(`\+?\(?\d(?:[ .\-/()]{0,2}\d)*\)?`)
)

// minDigits is the fewest digits a number has to be hidden in a summary.
const minDigits = 4

// items cleans each of list with item, keeping at most n that are not empty.
func (c *cleaner) items(list []string, n, limit int) []any {
	var out []any
	for _, s := range list {
		if len(out) == n {
			break
		}
		if s = c.item(s, limit); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// item returns s cleaned and cut to at most limit characters, or "" when it echoes the text.
func (c *cleaner) item(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || c.echoes(s) {
		return ""
	}
	return clip(c.clean(s), limit)
}

// clean returns s with the placeholders the input did not hold removed and every value of the
// text in it a placeholder. Only the text between placeholders is read, so a placeholder is
// never rewritten.
func (c *cleaner) clean(s string) string {
	var b strings.Builder
	last := 0
	for _, loc := range keepRE.FindAllStringIndex(s, -1) {
		b.WriteString(c.hide(s[last:loc[0]]))
		tok := s[loc[0]:loc[1]]
		if tokenRE.MatchString(tok) && !c.tokens[tok] {
			tok = Removed
		}
		b.WriteString(tok)
		last = loc[1]
	}
	b.WriteString(c.hide(s[last:]))
	return b.String()
}

// hide hides the values of the text in s, a stretch with no placeholder in it: emails, the
// record's values and the chat's, the values the model listed as personal, numbers, then the
// words the text writes as names. Each step reads only what the steps before left in clear;
// emails go first so that an address is hidden whole, not word by word.
func (c *cleaner) hide(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	steps := []func(string) string{
		c.hideEmails,
		c.record.hide,
		func(s string) string { return c.hideWords(s, c.personal, "") },
		c.hideNumbers,
		func(s string) string { return c.hideWords(s, c.named, "value") },
	}
	for _, step := range steps {
		s = mapClear(s, step)
	}
	return s
}

// mapClear applies f to the stretches of s that are not placeholders.
func mapClear(s string, f func(string) string) string {
	var b strings.Builder
	last := 0
	for _, loc := range keepRE.FindAllStringIndex(s, -1) {
		b.WriteString(f(s[last:loc[0]]))
		b.WriteString(s[loc[0]:loc[1]])
		last = loc[1]
	}
	b.WriteString(f(s[last:]))
	return b.String()
}

// hideWords replaces each of values found in s as whole words, case ignored, by a placeholder
// for the value as the text spells it, of kind ("" picks email for an email and value for
// anything else).
func (c *cleaner) hideWords(s string, values []string, kind string) string {
	if len(values) == 0 {
		return s
	}
	whole := make(map[string]bool, len(values))
	for _, v := range values {
		whole[fold(v)] = true
	}
	return replaceKnown(s, values, whole, func(value, _ string) string {
		k := kind
		if k == "" {
			k = "value"
			if emailRE.MatchString(value) {
				k = "email"
			}
		}
		tok := c.t.tokenOf(value, k, c.conn)
		c.t.named[tok] = true // a likely name, which HideKnown also looks for inside words
		return tok
	})
}

// hideEmails replaces emails by placeholders.
func (c *cleaner) hideEmails(s string) string {
	return emailRE.ReplaceAllStringFunc(s, func(m string) string { return c.t.tokenOf(m, "email", c.conn) })
}

// hideNumbers replaces numbers of at least minDigits digits by placeholders.
func (c *cleaner) hideNumbers(s string) string {
	return numberRE.ReplaceAllStringFunc(s, func(m string) string {
		digits := 0
		for _, r := range m {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits < minDigits {
			return m
		}
		return c.t.tokenOf(m, "value", c.conn)
	})
}

// clip cuts s to at most limit characters, never inside a placeholder.
func clip(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	cut := 0
	for n := 0; n < limit; n++ {
		_, size := utf8.DecodeRuneInString(s[cut:])
		cut += size
	}
	for _, loc := range keepRE.FindAllStringIndex(s, -1) {
		if loc[0] < cut && loc[1] > cut {
			cut = loc[0]
			break
		}
	}
	return strings.TrimSpace(s[:cut])
}

// summaryRE matches a summary in a compact JSON answer.
var summaryRE = regexp.MustCompile(`"summary":\{"(?:concerns|facts|intent)":`)

// CountSummaries counts the summaries of free text in text, a compact JSON answer.
func CountSummaries(text string) int { return len(summaryRE.FindAllStringIndex(text, -1)) }

// Summarised is one summary found in an answer: the placeholder of the text it summarises and
// the summary as the model got it.
type Summarised struct {
	Text    string
	Summary map[string]any
}

// textAfterRE matches what follows a summary in a held-back text: its placeholder.
var textAfterRE = regexp.MustCompile(`^,"text":"(\[text \d+\])"`)

// FindSummaries returns the summaries in text, a compact JSON answer, in order.
func FindSummaries(text string) []Summarised {
	var out []Summarised
	for _, loc := range summaryRE.FindAllStringIndex(text, -1) {
		start := loc[0] + len(`"summary":`)
		d := json.NewDecoder(strings.NewReader(text[start:]))
		var sum map[string]any
		if d.Decode(&sum) != nil {
			continue
		}
		m := textAfterRE.FindStringSubmatch(text[start+int(d.InputOffset()):])
		if m == nil {
			continue
		}
		out = append(out, Summarised{Text: m[1], Summary: sum})
	}
	return out
}
