// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/masking"
)

// Word is a name, email address or login of a person the index knows, or a word of the owner's own.
type Word struct {
	Text string
	// Person numbers the account the word belongs to, from 1.
	Person int
	// Kind is "email" for an email address, otherwise "name".
	Kind string
	// Own says the owner listed the word themselves (OwnWords). Person then numbers their words.
	Own bool
}

// KnownPeople returns the names, email addresses and logins of the people the index knows, of
// at least 3 characters, each once whatever its case, longest first.
func KnownPeople(st *index.Store) []Word {
	if st == nil {
		return nil
	}
	conns := make([]string, 0)
	for conn := range st.Known() {
		conns = append(conns, conn)
	}
	sort.Strings(conns)
	seen := map[string]bool{}
	var words []Word
	n := 0
	for _, conn := range conns {
		snap, err := st.Current(conn)
		if err != nil || snap == nil {
			continue
		}
		for i := range snap.Accounts {
			a := &snap.Accounts[i]
			n++
			add := func(w, kind string) {
				w = strings.TrimSpace(w)
				if utf8.RuneCountInString(w) < 3 || seen[strings.ToLower(w)] {
					return
				}
				seen[strings.ToLower(w)] = true
				words = append(words, Word{Text: w, Person: n, Kind: kind})
			}
			add(a.Name, "name")
			add(a.Login, "name")
			for _, e := range a.AllEmails() {
				add(e, "email")
			}
		}
	}
	sort.SliceStable(words, func(i, j int) bool { return len(words[i].Text) > len(words[j].Text) })
	return words
}

// Scanner finds people's details in text and puts stand-ins in their place: the names, email
// addresses and logins of the people the index knows, the owner's own words, any email address,
// phone number, IBAN or Romanian personal numeric code, and values shaped like a secret, which
// are left out.
type Scanner struct {
	own   *OwnMatcher
	known *masking.Values
	kind  map[string]string // known word → its kind
}

// NewScanner returns a scanner that knows words.
func NewScanner(words []Word) *Scanner {
	sc := &Scanner{own: NewOwnMatcher(words), kind: map[string]string{}}
	texts := make([]string, 0, len(words))
	for _, w := range words {
		if w.Own {
			continue
		}
		texts = append(texts, w.Text)
		sc.kind[w.Text] = w.Kind
	}
	sc.known = masking.NewValues(texts)
	return sc
}

var (
	// standInRE matches what a copy already holds in place of a detail.
	standInRE = regexp.MustCompile(`\[(?:email|phone|name|group|id|value|text) \d+(?: part \d+)?\]|` + regexp.QuoteMeta(LeftOut))
	emailRE   = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	ibanRE    = regexp.MustCompile(`\b[A-Z]{2}[0-9]{2}(?:[A-Z0-9]{11,30}|(?: [A-Z0-9]{4}){2,7}(?: [A-Z0-9]{1,4})?)\b`)
	cnpRE     = regexp.MustCompile(`\b[1-9][0-9]{12}\b`)
	phoneRE   = regexp.MustCompile(`[+(]?[0-9][0-9 ().\-/]{5,}[0-9]`)
	dateRE    = regexp.MustCompile(`^(?:[0-9]{4}[-./][0-9]{1,2}[-./][0-9]{1,2}|[0-9]{1,2}[-./][0-9]{1,2}[-./][0-9]{4})`)
	ipRE      = regexp.MustCompile(`^[0-9]{1,3}(?:\.[0-9]{1,3}){3}$`)
)

// Scan returns text with the details it finds replaced by stand-ins from t. A stand-in already
// in text stays as it is.
func (sc *Scanner) Scan(text string, t *masking.Table) string {
	if text == "" {
		return text
	}
	// Secrets first: a name inside one would split it, and leave the rest of it in the text.
	text = outside(text, func(s string) string { return masking.ReplaceSecrets(s, LeftOut) })
	if sc != nil {
		text = outside(text, func(s string) string {
			return sc.own.Replace(s, sc.details, func(w Word) string { return t.Token(w.Text, w.Kind) })
		})
	}
	if sc != nil && sc.known != nil {
		text = outside(text, func(s string) string {
			return sc.known.Replace(s, func(value, _ string) string { return t.Token(value, sc.kind[value]) })
		})
	}
	text = outside(text, func(s string) string {
		return emailRE.ReplaceAllStringFunc(s, func(m string) string { return t.Token(m, "email") })
	})
	text = outside(text, func(s string) string {
		return ibanRE.ReplaceAllStringFunc(s, func(m string) string {
			if !masking.ValidIBAN(m) {
				return m
			}
			return t.Token(m, "id")
		})
	})
	text = outside(text, func(s string) string {
		return cnpRE.ReplaceAllStringFunc(s, func(m string) string {
			if !masking.ValidCNP(m) {
				return m
			}
			return t.Token(m, "id")
		})
	})
	return outside(text, func(s string) string { return phones(s, t) })
}

// details returns where s holds a detail that can have spaces in it: the name of a person the
// index knows, as whole words, an IBAN or a phone number.
func (sc *Scanner) details(s string) [][]int {
	out := phoneSpans(s)
	for _, d := range sc.known.Spans(s) {
		before, _ := utf8.DecodeLastRuneInString(s[:d[0]])
		after, _ := utf8.DecodeRuneInString(s[d[1]:])
		if !wordRune(before) && !wordRune(after) {
			out = append(out, d)
		}
	}
	for _, d := range ibanRE.FindAllStringIndex(s, -1) {
		if masking.ValidIBAN(s[d[0]:d[1]]) {
			out = append(out, d)
		}
	}
	return out
}

// phones replaces the phone numbers in s.
func phones(s string, t *masking.Table) string {
	var b strings.Builder
	last := 0
	for _, d := range phoneSpans(s) {
		b.WriteString(s[last:d[0]])
		b.WriteString(t.Token(s[d[0]:d[1]], "phone"))
		last = d[1]
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// phoneSpans returns where the phone numbers in s are: 7 to 15 digits, with + spaces - . ( ) /
// between them, that are not part of a longer word, a date or an IP address.
func phoneSpans(s string) [][]int {
	var out [][]int
	for _, m := range phoneRE.FindAllStringIndex(s, -1) {
		start, end := m[0], m[1]
		cand := strings.TrimRight(s[start:end], " ().-/")
		end = start + len(cand)
		if !isPhone(cand) || wordBefore(s, start) || wordAfter(s, end) {
			continue
		}
		out = append(out, []int{start, end})
	}
	return out
}

func isPhone(s string) bool {
	digits := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if digits < 7 || digits > 15 {
		return false
	}
	return !dateRE.MatchString(s) && !ipRE.MatchString(s)
}

func wordBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return i > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == ':')
}

func wordAfter(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])
	return i < len(s) && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == ':')
}

// outside applies f to the parts of text that are not stand-ins.
func outside(text string, f func(string) string) string {
	locs := standInRE.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return f(text)
	}
	var b strings.Builder
	last := 0
	for _, l := range locs {
		b.WriteString(f(text[last:l[0]]))
		b.WriteString(text[l[0]:l[1]])
		last = l[1]
	}
	b.WriteString(f(text[last:]))
	return b.String()
}

// Count returns how many different stand-ins of each kind texts hold. A part of a value counts
// with its value.
func Count(texts ...string) map[string]int {
	seen := map[string]bool{}
	out := map[string]int{}
	for _, text := range texts {
		for _, tok := range masking.Tokens(text) {
			if i := strings.Index(tok, " part "); i > 0 {
				tok = tok[:i] + "]"
			}
			if !seen[tok] {
				seen[tok] = true
				out[masking.KindOf(tok)]++
			}
		}
	}
	return out
}

// Places visits details in the original text. Known names may also be identifiers
// in a program, so the caller decides which of those to mark.
func (sc *Scanner) Places(text string, mark func(start, end int, kind string)) {
	for _, d := range emailRE.FindAllStringIndex(text, -1) {
		mark(d[0], d[1], "mail")
	}
	for _, d := range phoneSpans(text) {
		mark(d[0], d[1], "number")
	}
	for _, d := range ibanRE.FindAllStringIndex(text, -1) {
		if masking.ValidIBAN(text[d[0]:d[1]]) {
			mark(d[0], d[1], "number")
		}
	}
	for _, d := range cnpRE.FindAllStringIndex(text, -1) {
		if masking.ValidCNP(text[d[0]:d[1]]) {
			mark(d[0], d[1], "number")
		}
	}
	if sc == nil {
		return
	}
	sc.own.replace(text, sc.details, func(w Word, i, j int) string { mark(i, j, "person"); return text[i:j] })
	for _, d := range sc.known.Spans(text) {
		before, _ := utf8.DecodeLastRuneInString(text[:d[0]])
		after, _ := utf8.DecodeRuneInString(text[d[1]:])
		if !wordRune(before) && !wordRune(after) {
			mark(d[0], d[1], "person")
		}
	}
}
