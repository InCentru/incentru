// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package fingerprint

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// MaxSearchRunes is the longest normalised search text, in code points.
const MaxSearchRunes = 256

// stripSpace reports whether r is one of the code points Python's str.strip removes, which
// contracts/fingerprints.md lists. It is not unicode.IsSpace: that lacks U+001C–U+001F.
// U+FEFF and U+200B are not in it.
func stripSpace(r rune) bool {
	switch {
	case r >= 0x09 && r <= 0x0D, r >= 0x1C && r <= 0x20, r >= 0x2000 && r <= 0x200A:
		return true
	}
	switch r {
	case 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000:
		return true
	}
	return false
}

// NormaliseSearch returns NFC(casefold(NFC(text).strip())), the normalised text a run-search
// fingerprint is made of (the control plane's contracts/fingerprints.md, "Normalised text"), and
// false when the text is not valid UTF-8 or the result is empty or longer than MaxSearchRunes code
// points.
func NormaliseSearch(text string) (string, bool) {
	if !utf8.ValidString(text) {
		return "", false
	}
	s := strings.TrimFunc(norm.NFC.String(text), stripSpace)
	s = norm.NFC.String(cases.Fold().String(s))
	if n := utf8.RuneCountInString(s); n == 0 || n > MaxSearchRunes {
		return "", false
	}
	return s, true
}
