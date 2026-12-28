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

func loginField(key string) bool {
	switch strings.ToLower(key) {
	case "username", "user_name", "login", "user_login":
		return true
	}
	return false
}

// firstField picks the first spelling present, even if its value is empty or withheld.
func firstField(record map[string]any, names ...string) string {
	for _, name := range names {
		if _, ok := record[name]; ok {
			return name
		}
		var found string
		for k := range record {
			if strings.ToLower(k) == name && (found == "" || k < found) {
				found = k
			}
		}
		if found != "" {
			return found
		}
	}
	return ""
}

func displaySigns(record map[string]any, login string, s Settings, conn string) []string {
	key := firstField(record, "display_name", "displayname", "full_name", "real_name", "name")
	if key == "" {
		return nil
	}
	value := record[key]
	rule := s.of(value).Rule(key, conn)
	if rule == Never {
		return nil
	}
	name, ok := value.(string)
	if value == nil || ok && strings.TrimSpace(name) == "" && (rule == Hints || rule == Real) {
		return []string{"no display name"}
	}
	if ok && strings.TrimSpace(name) == strings.TrimSpace(login) && !SecretValue(name) {
		return []string{"display name is the login"}
	}
	return nil
}
