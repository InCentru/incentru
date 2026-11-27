// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"strings"
	"unicode"
)

// Language returns the ISO 639-1 code of the language text is written in, or "" when that is not
// clear. Most letters must be of one script; for the Latin and Cyrillic scripts, the language whose
// common short words the text uses most decides, by a clear margin.
func Language(text string) string {
	scripts := map[string]int{}
	letters := 0
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		for _, s := range scriptTables {
			if unicode.Is(s.table, r) {
				scripts[s.name]++
				break
			}
		}
	}
	if letters == 0 {
		return ""
	}
	most := func(n int) bool { return n*10 >= letters*6 } // at least 60% of the letters
	kana := scripts["hiragana"] + scripts["katakana"]
	switch {
	case kana > 0 && most(kana+scripts["han"]):
		return "ja"
	case most(scripts["hangul"]):
		return "ko"
	case most(scripts["han"]):
		return "zh"
	case most(scripts["latin"]):
		return vote(text, latinWords)
	case most(scripts["cyrillic"]):
		return vote(text, cyrillicWords)
	}
	for _, s := range scriptTables {
		if s.lang != "" && most(scripts[s.name]) {
			return s.lang
		}
	}
	return ""
}

var scriptTables = []struct {
	name  string
	table *unicode.RangeTable
	lang  string // the language of a text in this script, when the script names one
}{
	{"latin", unicode.Latin, ""},
	{"cyrillic", unicode.Cyrillic, ""},
	{"han", unicode.Han, ""},
	{"hiragana", unicode.Hiragana, ""},
	{"katakana", unicode.Katakana, ""},
	{"hangul", unicode.Hangul, ""},
	{"thai", unicode.Thai, "th"},
	{"greek", unicode.Greek, "el"},
	{"hebrew", unicode.Hebrew, "he"},
	{"georgian", unicode.Georgian, "ka"},
	{"armenian", unicode.Armenian, "hy"},
}

// vote returns the language, of those words indexes, whose common words text uses at least twice, and half as
// often again as any other language's; otherwise "".
func vote(text string, words map[string][]string) string {
	hits := map[string]int{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		for _, lang := range words[w] {
			hits[lang]++
		}
	}
	best, second := "", 0
	for lang, n := range hits {
		switch {
		case best == "" || n > hits[best] || n == hits[best] && lang < best:
			if best != "" {
				second = max(second, hits[best])
			}
			best = lang
		default:
			second = max(second, n)
		}
	}
	if best == "" || hits[best] < 2 || hits[best]*2 < second*3 {
		return ""
	}
	return best
}

// byWord indexes a table of common words by word.
func byWord(words map[string][]string) map[string][]string {
	idx := map[string][]string{}
	for lang, ws := range words {
		for _, w := range ws {
			idx[w] = append(idx[w], lang)
		}
	}
	return idx
}

var latinWords, cyrillicWords = byWord(latinCommon), byWord(cyrillicCommon)

// latinCommon and cyrillicCommon are common short words of each language, lower case.
var latinCommon = map[string][]string{
	"en": {"the", "and", "is", "are", "was", "were", "of", "to", "in", "it", "that", "this", "with", "for", "on", "not", "have", "has", "you", "they", "after", "from", "but"},
	"de": {"der", "die", "das", "und", "ist", "nicht", "ein", "eine", "mit", "ich", "sie", "es", "auf", "für", "den", "dem", "von", "zu", "auch", "wir", "nach", "bei"},
	"fr": {"le", "la", "les", "et", "est", "une", "un", "des", "du", "dans", "pour", "pas", "que", "qui", "sur", "avec", "il", "elle", "nous", "vous", "ce", "au"},
	"es": {"el", "la", "los", "las", "es", "un", "una", "del", "que", "en", "por", "para", "con", "no", "se", "está", "pero", "su", "lo", "como", "al", "desde"},
	"it": {"il", "lo", "la", "gli", "le", "un", "una", "di", "che", "non", "per", "con", "del", "della", "sono", "ma", "si", "ho", "mi", "come", "è", "anche"},
	"pt": {"os", "as", "um", "uma", "de", "do", "da", "que", "não", "em", "para", "com", "por", "mas", "se", "está", "isso", "você", "é", "ao", "na", "no"},
	"nl": {"de", "het", "een", "en", "is", "van", "niet", "dat", "die", "ik", "je", "op", "met", "voor", "zijn", "maar", "ook", "er", "te", "wat", "naar"},
	"sv": {"och", "är", "att", "det", "en", "ett", "som", "inte", "på", "för", "med", "jag", "har", "den", "till", "av", "om", "men", "vi", "kan", "efter"},
	"pl": {"na", "nie", "się", "to", "jest", "że", "do", "jak", "co", "ale", "po", "od", "tak", "ja", "za", "czy", "przez", "jego", "jej", "już", "dla"},
	"ro": {"și", "este", "în", "un", "de", "la", "cu", "nu", "că", "pe", "din", "care", "sunt", "pentru", "mai", "dar", "se", "ce", "am", "după", "acest"},
}

var cyrillicCommon = map[string][]string{
	"ru": {"и", "в", "не", "на", "что", "я", "с", "он", "как", "это", "по", "но", "из", "у", "за", "от", "она", "так", "же", "для", "уже", "после"},
	"uk": {"і", "в", "не", "на", "що", "я", "з", "він", "як", "це", "по", "але", "та", "до", "від", "вона", "так", "для", "вже", "є", "у", "який"},
	"bg": {"и", "в", "не", "на", "че", "аз", "с", "той", "как", "това", "по", "но", "за", "от", "тя", "да", "се", "е", "са", "след", "вече"},
}
