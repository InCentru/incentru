// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/InCentru/incentru/internal/i18n"
)

// Value profiling reads the values of a result on this machine, as it is masked, and keeps only
// counts: how many values of a field looked like an email address, a phone number, an IBAN, a
// national id or a secret, and whether the field had one value per record or a few values shared
// by many. No value, part of a value or hash of one is kept.

// Detectors, the names Detect returns.
const (
	DetectSecret     = "secret"
	DetectEmail      = "email"
	DetectIBAN       = "iban"
	DetectNationalID = "national_id"
	DetectPhone      = "phone"
)

// Limits of one result's profile.
const (
	profileValues = 500  // values of one field read per result
	profileBytes  = 2048 // bytes of a value read
	profileLeaves = 20000
	// cardinalityMin is how many values of a field a result needs for its spread to count.
	cardinalityMin = 20
)

var (
	wholeEmailRE = regexp.MustCompile(`^[\p{L}\p{N}._%+\-]+@[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)+$`)
	ibanRE       = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	cnpRE        = regexp.MustCompile(`^[1-9][0-9]{12}$`)
	phoneRE      = regexp.MustCompile(`^\+?[0-9(][0-9 ()./\-]*[0-9]$`)
	dateRE       = regexp.MustCompile(`^(?:\d{4}[-./]\d{1,2}[-./]\d{1,2}|\d{1,2}[-./]\d{1,2}[-./]\d{2,4})(?:[T ].*)?$`)
	ipv4RE       = regexp.MustCompile(`^\d{1,3}(?:\.\d{1,3}){3}$`)
	decimalRE    = regexp.MustCompile(`^-?\d+[.,]\d+$`)
	// scientificRE is a long number as a spreadsheet shortens it, such as 4.0721E+11.
	scientificRE = regexp.MustCompile(`^\d(?:[.,]\d+)?[eE]\+\d+$`)
	// periodsRE is years, months or days alone or one after the other: 2023-2024, 01/2024 - 12/2024.
	periodsRE = regexp.MustCompile(`^` + periodRE + `(?: *[-/ ] *` + periodRE + `)*$`)
	numberRE2 = regexp.MustCompile(`^[-+]?\d+(?:[.,]\d+)?(?:[eE][-+]?\d+)?$`)
)

// Detect names what value s holds, judged on the whole value: DetectSecret for a password, key or
// token that stands alone, DetectEmail, DetectIBAN (with a valid check number), DetectNationalID
// (a Romanian personal numeric code with a valid control digit) or DetectPhone. It returns ""
// when s is none of them.
func Detect(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if (!strings.ContainsFunc(s, unicode.IsSpace) || strings.HasPrefix(s, "-----BEGIN")) && SecretValue(s) {
		return DetectSecret
	}
	if wholeEmailRE.MatchString(s) {
		return DetectEmail
	}
	if validIBAN(s) {
		return DetectIBAN
	}
	if validCNP(s) {
		return DetectNationalID
	}
	if phoneShaped(s) {
		return DetectPhone
	}
	return ""
}

// HasEmail says there is an email address anywhere in s.
func HasEmail(s string) bool { return emailRE.MatchString(s) }

// periodRE is a year, a month or a day. A day and its month may stand without the year when a dot is
// between them, as in 01.01-07.01.2024.
const periodRE = `(?:(?:\d{1,2}[-./]){0,2}(?:19|20)\d{2}|(?:19|20)\d{2}(?:[-./]\d{1,2}){1,2}|\d{1,2}/\d{2}|` +
	`(?:0?[1-9]|[12]\d|3[01])\.(?:0?[1-9]|1[0-2])(?:\.\d{2})?)`

// IsValue reports whether name, which stands where a name of a field should, is itself a value: a
// secret, a bank account or national identity number, a text with an email address in it, or a
// number as long as a phone or account number, alone or after a word and a colon. Years, dates and
// ranges of them are names. A person's name can't be told from the name of a field.
func IsValue(name string) bool {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, name))
	if d := Detect(name); d != "" && d != DetectPhone || HasEmail(name) || longNumber(name) {
		return true
	}
	word, rest, ok := strings.Cut(name, ":")
	return ok && strings.ContainsFunc(word, unicode.IsLetter) && longNumber(strings.TrimSpace(rest))
}

// longNumber reports whether s is written like a phone or account number: seven digits or more
// with nothing but separators between them, and not a date, a decimal number or an IP address.
func longNumber(s string) bool {
	if scientificRE.MatchString(s) {
		return true
	}
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case !strings.ContainsRune(" ().+/-", r):
			return false
		}
	}
	if digits < 7 || dateRE.MatchString(s) || ipv4RE.MatchString(s) || decimalRE.MatchString(s) || periodsRE.MatchString(s) {
		return false
	}
	if len(s) == 8 && digits == 8 && (strings.HasPrefix(s, "19") || strings.HasPrefix(s, "20")) {
		_, err := time.Parse("20060102", s)
		return err != nil
	}
	return true
}

// validIBAN checks an IBAN's shape and its ISO 7064 mod 97 check number. Spaces are allowed.
func validIBAN(s string) bool {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	if !ibanRE.MatchString(s) {
		return false
	}
	var digits strings.Builder
	for _, r := range s[4:] + s[:4] {
		if r >= 'A' && r <= 'Z' {
			digits.WriteString(strconv.Itoa(int(r-'A') + 10))
		} else {
			digits.WriteRune(r)
		}
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

// validCNP checks a Romanian personal numeric code: 13 digits, a real month and day, and its
// control digit.
func validCNP(s string) bool {
	if !cnpRE.MatchString(s) {
		return false
	}
	month, _ := strconv.Atoi(s[3:5])
	day, _ := strconv.Atoi(s[5:7])
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return false
	}
	const weights = "279146358279"
	sum := 0
	for i := 0; i < 12; i++ {
		sum += int(s[i]-'0') * int(weights[i]-'0')
	}
	control := sum % 11
	if control == 10 {
		control = 1
	}
	return control == int(s[12]-'0')
}

// phoneShaped reports whether s is written like a phone number: 7 to 15 digits with separators
// between them or a leading +, and not a date, an IP address or a decimal number.
func phoneShaped(s string) bool {
	if !phoneRE.MatchString(s) || dateRE.MatchString(s) || ipv4RE.MatchString(s) || decimalRE.MatchString(s) {
		return false
	}
	digits := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if digits < 7 || digits > 15 {
		return false
	}
	return strings.HasPrefix(s, "+") || strings.ContainsAny(s, " ()./-")
}

// FieldProfile counts what one field's values looked like, over the results read. It holds no
// value.
type FieldProfile struct {
	// Values counts the values read; NonEmpty the ones that were not empty.
	Values   int `json:"values"`
	NonEmpty int `json:"non_empty"`
	// Found counts the values each detector matched, by its name (Detect).
	Found map[string]int `json:"found,omitempty"`
	// Profiled counts the results with enough single-word values of the field for their spread
	// to count; Unique the ones where every value differed, Few the ones where a few values
	// repeated across the records.
	Profiled int `json:"profiled,omitempty"`
	Unique   int `json:"unique,omitempty"`
	Few      int `json:"few,omitempty"`
	// Distinct is the largest number of different values one result counted as Few showed.
	Distinct int `json:"distinct,omitempty"`
}

// Add returns the sum of p and q.
func (p FieldProfile) Add(q FieldProfile) FieldProfile {
	p.Values += q.Values
	p.NonEmpty += q.NonEmpty
	p.Profiled += q.Profiled
	p.Unique += q.Unique
	p.Few += q.Few
	p.Distinct = max(p.Distinct, q.Distinct)
	if len(q.Found) > 0 {
		found := make(map[string]int, len(p.Found)+len(q.Found))
		for k, n := range p.Found {
			found[k] = n
		}
		for k, n := range q.Found {
			found[k] += n
		}
		p.Found = found
	}
	return p
}

// Max returns, count by count, the larger of p and q: what two copies of one profile, kept by
// two processes, agree on at least.
func (p FieldProfile) Max(q FieldProfile) FieldProfile {
	p.Values = max(p.Values, q.Values)
	p.NonEmpty = max(p.NonEmpty, q.NonEmpty)
	p.Profiled = max(p.Profiled, q.Profiled)
	p.Unique = max(p.Unique, q.Unique)
	p.Few = max(p.Few, q.Few)
	p.Distinct = max(p.Distinct, q.Distinct)
	if len(q.Found) > 0 {
		found := make(map[string]int, len(p.Found)+len(q.Found))
		for k, n := range p.Found {
			found[k] = n
		}
		for k, n := range q.Found {
			found[k] = max(found[k], n)
		}
		p.Found = found
	}
	return p
}

// detectorClass is what each detector says a field holds, the kind of placeholder it gets and
// how to say it.
var detectorClass = map[string]struct {
	kind string
	what string
}{
	DetectEmail:      {"email", "email addresses"},
	DetectPhone:      {"phone", "phone numbers"},
	DetectNationalID: {"id", "national identity numbers"},
	DetectIBAN:       {"id", "bank account numbers (IBAN)"},
}

// Signal is what the profile says the field holds: a class with its reason (Source SourceValues),
// the kind of placeholder its values get, and a looser class it suggests but never applies. A
// zero Classed means the values say nothing. The reason is in English; SignalIn gives it in
// another language.
func (p FieldProfile) Signal() (c Classed, kind string, suggest Class) {
	return p.SignalIn(i18n.English)
}

// SignalIn is Signal with its reason written in lang.
func (p FieldProfile) SignalIn(lang string) (c Classed, kind string, suggest Class) {
	if n := p.Found[DetectSecret]; n > 0 {
		return Classed{Class: Credential, Source: SourceValues, Why: looked(lang, DetectSecret, n, p.NonEmpty)}, "", ""
	}
	best, bestN := "", 0
	for _, d := range []string{DetectEmail, DetectPhone, DetectNationalID, DetectIBAN} {
		if n := p.Found[d]; n > bestN {
			best, bestN = d, n
		}
	}
	if bestN > 0 && bestN*2 >= p.NonEmpty {
		dc := detectorClass[best]
		return Classed{Class: Personal, Source: SourceValues, Kind: dc.kind, Why: looked(lang, best, bestN, p.NonEmpty)}, dc.kind, ""
	}
	if p.Unique > 0 && p.Few == 0 {
		// no kind: a field's name, such as a login's, names its placeholder better
		return Classed{Class: Identifier, Source: SourceValues,
			Why: i18n.N(lang, p.Unique, "every record had its own value in %d result", "every record had its own value in %d results", p.Unique)}, "", ""
	}
	if p.Few >= 2 && p.Unique == 0 {
		return Classed{}, "", Organisational
	}
	return Classed{}, "", ""
}

// looked says, in lang, that n of the field's of values looked like what detector finds. Each
// detector has its own whole sentences, so that a translation can word each one.
func looked(lang, detector string, n, of int) string {
	if of <= 1 { // then n is 1
		switch detector {
		case DetectSecret:
			return i18n.T(lang, "1 value looked like a password, key or token")
		case DetectEmail:
			return i18n.T(lang, "1 value looked like an email address")
		case DetectPhone:
			return i18n.T(lang, "1 value looked like a phone number")
		case DetectNationalID:
			return i18n.T(lang, "1 value looked like a national identity number")
		case DetectIBAN:
			return i18n.T(lang, "1 value looked like a bank account number (IBAN)")
		}
		return ""
	}
	// the number of values (of) decides the plural form; it is at least 2
	switch detector {
	case DetectSecret:
		return i18n.N(lang, of, "%d of %d values looked like a password, key or token", "%d of %d values looked like a password, key or token", n, of)
	case DetectEmail:
		return i18n.N(lang, of, "%d of %d values looked like email addresses", "%d of %d values looked like email addresses", n, of)
	case DetectPhone:
		return i18n.N(lang, of, "%d of %d values looked like phone numbers", "%d of %d values looked like phone numbers", n, of)
	case DetectNationalID:
		return i18n.N(lang, of, "%d of %d values looked like national identity numbers", "%d of %d values looked like national identity numbers", n, of)
	case DetectIBAN:
		return i18n.N(lang, of, "%d of %d values looked like bank account numbers (IBAN)", "%d of %d values looked like bank account numbers (IBAN)", n, of)
	}
	return ""
}

// SuggestWhy says why the profile suggests the field identifies nobody, for the owner to judge;
// "" when it suggests nothing. It is in English; SuggestWhyIn gives it in another language.
func (p FieldProfile) SuggestWhy() string {
	return p.SuggestWhyIn(i18n.English)
}

// SuggestWhyIn is SuggestWhy written in lang.
func (p FieldProfile) SuggestWhyIn(lang string) string {
	if _, _, suggest := p.Signal(); suggest != Organisational {
		return ""
	}
	if p.Distinct == 0 {
		return i18n.N(lang, p.Few, "a few values repeat across %d result", "a few values repeat across %d results", p.Few)
	}
	return i18n.N(lang, p.Distinct, "at most %d different value in %s values read", "at most %d different values in %s values read",
		p.Distinct, thousands(lang, p.Values))
}

// thousands writes n with a separator between each group of three digits: a comma in English,
// a dot in Romanian.
func thousands(lang string, n int) string {
	sep := ","
	if lang == "ro" {
		sep = "."
	}
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + sep + s[i:]
	}
	return s
}

// ProfileResult profiles the values of a result, by lower-case field name. It reads at most a
// few hundred values of each field and the first 2 KiB of each value, and keeps nothing of them.
func ProfileResult(v any) map[string]FieldProfile {
	w := profiler{fields: map[string]*fieldValues{}}
	w.walk(v, "")
	out := make(map[string]FieldProfile, len(w.fields))
	for name, f := range w.fields {
		p := f.profile
		if f.counted >= cardinalityMin {
			p.Profiled = 1
			distinct := len(f.distinct)
			switch {
			case distinct == f.counted:
				p.Unique = 1
			case distinct <= max(3, f.counted/10):
				p.Few = 1
				p.Distinct = distinct
			}
		}
		out[name] = p
	}
	return out
}

type fieldValues struct {
	profile  FieldProfile
	distinct map[string]struct{}
	counted  int
}

type profiler struct {
	fields map[string]*fieldValues
	leaves int
}

func (w *profiler) walk(v any, field string) {
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			w.walk(item, strings.ToLower(k))
		}
	case []any:
		for _, item := range x {
			w.walk(item, field)
		}
	default:
		if field == "" || w.leaves >= profileLeaves {
			return
		}
		w.leaves++
		w.value(field, x)
	}
}

func (w *profiler) value(field string, v any) {
	f := w.fields[field]
	if f == nil {
		f = &fieldValues{distinct: map[string]struct{}{}}
		w.fields[field] = f
	}
	if f.profile.Values >= profileValues {
		return
	}
	f.profile.Values++
	text, number := "", false
	switch x := v.(type) {
	case nil:
		return
	case bool:
		f.profile.NonEmpty++
		return
	case string:
		text = x
	case json.Number:
		text, number = x.String(), true
	case float64:
		text, number = strconv.FormatFloat(x, 'f', -1, 64), true
	case float32, int, int64, int32, uint64, uint32:
		text, number = fmt.Sprint(x), true
	default:
		return
	}
	if len(text) > profileBytes {
		text = text[:profileBytes]
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	f.profile.NonEmpty++
	if d := Detect(text); d != "" {
		if f.profile.Found == nil {
			f.profile.Found = map[string]int{}
		}
		f.profile.Found[d]++
	}
	if number || len(text) > 64 || strings.ContainsFunc(text, unicode.IsSpace) ||
		numberRE2.MatchString(text) || dateRE.MatchString(text) || text == "true" || text == "false" {
		return
	}
	f.counted++
	f.distinct[text] = struct{}{}
}

// ValidIBAN reports whether s is an IBAN with a right check number. Spaces are allowed.
func ValidIBAN(s string) bool { return validIBAN(s) }

// ValidCNP reports whether s is a Romanian personal numeric code with a right control digit.
func ValidCNP(s string) bool { return validCNP(s) }
