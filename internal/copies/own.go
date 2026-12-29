// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/InCentru/incentru/internal/local"
)

// OwnWords returns the words the owner always wants replaced: their own list, then the names and
// email addresses of the clients they look after systems for. Person numbers the words from 1.
func OwnWords(d local.Data) []Word {
	seen := map[string]bool{}
	var words []Word
	add := func(w, kind string) {
		k := foldWord(w)
		if utf8.RuneCountInString(k) < local.MinOwnWord || seen[k] {
			return
		}
		seen[k] = true
		words = append(words, Word{Text: strings.Join(strings.Fields(w), " "), Person: len(words) + 1, Kind: kind, Own: true})
	}
	for _, w := range d.OwnWords {
		add(w, "name")
	}
	for _, c := range d.Clients {
		add(c.Name, "name")
		for _, e := range c.Emails {
			add(e, "email")
		}
	}
	return words
}

// OwnMatcher finds the owner's own words in text: whole words only, whatever their case (a word
// of 2 characters matches only as it is written), with any run of spaces or a line break where
// the word has a space. A word that is part of a longer detail, such as an email address, is left
// to what hides the whole detail: the rest of it would stay in the text otherwise.
type OwnMatcher struct {
	first map[string][]ownWord // by the last of its startWords; longest first
}

type ownWord struct {
	word Word
	re   *regexp.Regexp
}

// NewOwnMatcher returns a matcher for those of words that are the owner's own.
func NewOwnMatcher(words []Word) *OwnMatcher {
	m := &OwnMatcher{first: map[string][]ownWord{}}
	for _, w := range words {
		if !w.Own || w.Text == "" {
			continue
		}
		re, err := regexp.Compile(ownPattern(w.Text))
		if err != nil {
			continue // not reached: every character is quoted
		}
		k, two := startWords(w.Text)
		if two != "" {
			k = two
		}
		m.first[k] = append(m.first[k], ownWord{w, re})
	}
	for _, list := range m.first {
		sort.SliceStable(list, func(i, j int) bool { return len(list[i].word.Text) > len(list[j].word.Text) })
	}
	return m
}

// Replace returns text with each of the owner's words in it replaced by what with gives. details,
// which may be nil, gives where text holds other details that the caller hides afterwards, as the
// start and end of each; email addresses are known here.
func (m *OwnMatcher) Replace(text string, details func(text string) [][]int, with func(Word) string) string {
	return m.replace(text, details, func(w Word, _, _ int) string { return with(w) })
}

func (m *OwnMatcher) replace(text string, details func(string) [][]int, with func(Word, int, int) string) string {
	if m == nil || len(m.first) == 0 {
		return text
	}
	spans := emailRE.FindAllStringIndex(text, -1)
	if details != nil {
		spans = append(spans, details(text)...)
	}
	spans = joined(spans)
	inDetail := func(start, end int) bool {
		for len(spans) > 0 && spans[0][1] <= start {
			spans = spans[1:]
		}
		for _, d := range spans {
			if d[0] >= end {
				break
			}
			if start > d[0] || end < d[1] {
				return true
			}
		}
		return false
	}
	var b strings.Builder
	last := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if prev, _ := utf8.DecodeLastRuneInString(text[:i]); i == last || !wordRune(prev) || !wordRune(r) {
			if w, n := m.at(text[i:]); n > 0 && !inDetail(i, i+n) {
				b.WriteString(text[last:i])
				b.WriteString(with(w, i, i+n))
				i += n
				last = i
				continue
			}
		}
		i += size
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

// joined returns spans in order, with those that overlap made one.
func joined(spans [][]int) [][]int {
	slices.SortFunc(spans, func(a, b []int) int { return a[0] - b[0] })
	var out [][]int
	for _, s := range spans {
		if n := len(out); n > 0 && s[0] < out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], s[1])
			continue
		}
		out = append(out, []int{s[0], s[1]})
	}
	return out
}

// at returns the longest own word s starts with, and its length in s; 0 when there is none.
func (m *OwnMatcher) at(s string) (Word, int) {
	one, two := startWords(s)
	if two != "" {
		// Those of two words first: any other that fits here is the first word alone.
		if w, n := within(m.first[two], s); n > 0 {
			return w, n
		}
	}
	return within(m.first[one], s)
}

// within returns the first word of list s starts with, and its length in s; 0 when there is none.
func within(list []ownWord, s string) (Word, int) {
	for _, w := range list {
		loc := w.re.FindStringIndex(s)
		if loc == nil {
			continue
		}
		before, _ := utf8.DecodeLastRuneInString(s[:loc[1]])
		after, _ := utf8.DecodeRuneInString(s[loc[1]:])
		if loc[1] < len(s) && (unicode.IsMark(after) || wordRune(before) && wordRune(after)) {
			continue
		}
		return w.word, loc[1]
	}
	return Word{}, 0
}

// wordRune reports whether r is part of a word.
func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

// alike are letters that read the same and are often written one for the other: s and t with a
// cedilla for s and t with a comma below.
var alike = map[rune]rune{'ş': 'ș', 'Ş': 'Ș', 'ţ': 'ț', 'Ţ': 'Ț'}

// foldWord is w as the owner's words are compared: composed letters, single spaces, no case.
func foldWord(w string) string {
	w = strings.Map(func(r rune) rune {
		if a, ok := alike[r]; ok {
			return a
		}
		return r
	}, norm.NFC.String(w))
	return strings.ToLower(strings.Join(strings.Fields(w), " "))
}

// startWords is the firstWord of s, and that with the word after it when only spaces are between
// them, or "". They tell which of the own words can be at the start of a text.
func startWords(s string) (one, two string) {
	one = firstWord(s)
	rest := strings.TrimLeftFunc(s, wordRune)
	next := strings.TrimLeftFunc(rest, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Z, r) })
	if r, _ := utf8.DecodeRuneInString(next); len(rest) == len(s) || len(next) == len(rest) || !wordRune(r) {
		return one, ""
	}
	return one, one + " " + firstWord(next)
}

// firstWord is the letters and digits s starts with, composed and without their case, or else the
// one character it starts with, without its marks.
func firstWord(s string) string {
	end := strings.IndexFunc(s, func(r rune) bool { return !wordRune(r) })
	if end < 0 {
		end = len(s)
	}
	if end == 0 {
		r, _ := utf8.DecodeRuneInString(s)
		r, _ = utf8.DecodeRuneInString(norm.NFD.String(string(r)))
		return string(r)
	}
	return strings.Map(func(r rune) rune {
		if a, ok := alike[r]; ok {
			r = a
		}
		// The least of the letters that differ from r in case only.
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		return least
	}, norm.NFC.String(s[:end]))
}

// ownPattern matches word at the start of a text: each letter composed or as a letter and its
// marks, and any run of spaces where the word has one.
func ownPattern(word string) string {
	word = norm.NFC.String(word)
	var b strings.Builder
	if utf8.RuneCountInString(word) > 2 {
		b.WriteString("(?i)")
	}
	b.WriteString("^")
	for i, part := range strings.Fields(word) {
		if i > 0 {
			b.WriteString(`[\s\p{Z}]+`)
		}
		for _, r := range part {
			forms := []string{string(r)}
			for a, is := range alike {
				if a == r || is == r {
					forms = append(forms, string(a), string(is))
				}
			}
			for _, f := range forms {
				forms = append(forms, norm.NFD.String(f))
			}
			slices.Sort(forms)
			forms = slices.Compact(forms)
			if len(forms) == 1 {
				b.WriteString(regexp.QuoteMeta(forms[0]))
				continue
			}
			// Longest first, so a letter is matched with its mark.
			slices.SortFunc(forms, func(x, y string) int { return len(y) - len(x) })
			for j := range forms {
				forms[j] = regexp.QuoteMeta(forms[j])
			}
			b.WriteString("(?:" + strings.Join(forms, "|") + ")")
		}
	}
	return b.String()
}
