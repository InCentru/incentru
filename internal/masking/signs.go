// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	_ "embed"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// PromotionalWord is a sign a spam sign-up can show, never proof.
const PromotionalWord = "promotional word"

//go:embed promo_words.txt
var promoList string

var promoWords = func() map[string]bool {
	strong := make(map[string]bool)
	for line := range strings.Lines(promoList) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			word, weak := strings.CutPrefix(line, "~")
			strong[word] = !weak
		}
	}
	return strong
}()

// Signs returns only fixed descriptions. An address's domain never contributes a word.
func Signs(value string) []string {
	local, _, _ := strings.Cut(value, "@")
	if promotional(local) {
		return []string{PromotionalWord}
	}
	return nil
}

func promotional(s string) bool {
	var part strings.Builder
	weak := 0
	match := func() bool {
		word := part.String()
		part.Reset()
		if strong, listed := promoWords[word]; listed {
			weak++
			return strong || weak >= 2
		}
		for _, edge := range []string{"casino", "crypto", "bitcoin", "jackpot", "viagra"} {
			if strings.HasPrefix(word, edge) || strings.HasSuffix(word, edge) {
				return true
			}
		}
		return joinedPromo(word)
	}
	lower := false
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if !unicode.IsLetter(r) || lower && unicode.IsUpper(r) {
			if part.Len() > 0 && match() {
				return true
			}
		}
		if unicode.IsLetter(r) {
			part.WriteRune(unicode.ToLower(r))
		}
		lower = unicode.IsLower(r)
	}
	return part.Len() > 0 && match()
}

// joinedPromo accepts a whole run of listed words only if one is strong.
// Remember reachable prefixes so ambiguous splits take linear time.
func joinedPromo(s string) bool {
	// The shortest listed word has three letters.
	if len(s) < 6 {
		return false
	}
	prefix := map[int]bool{0: false}
	for i := range len(s) {
		strong, ok := prefix[i]
		if !ok {
			continue
		}
		for word, alone := range promoWords {
			if strings.HasPrefix(s[i:], word) {
				end := i + len(word)
				prefix[end] = prefix[end] || strong || alone
			}
		}
	}
	return prefix[len(s)]
}
