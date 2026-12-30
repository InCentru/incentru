// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	_ "embed"
	"slices"
	"strings"
	"time"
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
	first := "" // the first listed word that doesn't count alone
	match := func() bool {
		word := part.String()
		part.Reset()
		if strong, listed := promoWords[word]; listed {
			if first == "" {
				first = word
			}
			// The same word twice is still one word: Win Win is a person's name.
			return strong || word != first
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
	if value != nil && !ok {
		return nil
	}
	if ok && strings.TrimSpace(name) == "" && rule != Hints && rule != Real {
		return nil
	}
	return DisplaySigns(login, name)
}

// DisplaySigns compares a login and display name without returning either value.
func DisplaySigns(login, name string) []string {
	if strings.TrimSpace(name) == "" {
		return []string{"no display name"}
	}
	if strings.TrimSpace(name) == strings.TrimSpace(login) && !SecretValue(name) {
		return []string{"display name is the login"}
	}
	return nil
}

// closeSignUps marks every member of a group of four within ten minutes.
// Only group by facts visible under the field rules. All disposable providers
// count together, and own domains never count, even when they are the same.
func closeSignUps(items []any, s Settings, conn string) map[int]bool {
	if len(items) < 4 || !s.HasHints(conn) {
		return nil
	}
	type signup struct {
		at    time.Time
		index int
	}
	groups := make(map[string][]signup)
	for i, item := range items {
		record, ok := item.(map[string]any)
		if !ok || !hasHintedLogin(record, s, conn) {
			continue
		}
		provider := signupProvider(record, s, conn)
		if provider == "" {
			continue
		}
		if at, ok := signupTime(record, s, conn); ok {
			groups[provider] = append(groups[provider], signup{at, i})
		}
	}
	marked := make(map[int]bool)
	for _, group := range groups {
		slices.SortFunc(group, func(a, b signup) int { return a.at.Compare(b.at) })
		for i := 3; i < len(group); i++ {
			if group[i].at.Sub(group[i-3].at) <= 10*time.Minute {
				for _, member := range group[i-3 : i+1] {
					marked[member.index] = true
				}
			}
		}
	}
	return marked
}

func hasHintedLogin(record map[string]any, s Settings, conn string) bool {
	for k, value := range record {
		if loginField(k) {
			if login, ok := value.(string); ok && s.Rule(k, conn) == Hints &&
				s.Class(k, conn).Class != FreeText && strings.TrimSpace(login) != "" && !SecretValue(login) {
				return true
			}
		}
	}
	return false
}

func signupProvider(record map[string]any, s Settings, conn string) string {
	key := firstField(record, "email", "user_email", "email_address", "mail")
	address, ok := record[key].(string)
	if key == "" || !ok || SecretValue(address) {
		return ""
	}
	rule := s.Rule(key, conn)
	if rule != Real && (rule != Hints || s.Class(key, conn).Class == FreeText) {
		return ""
	}
	_, domain, ok := splitEmail(address)
	if !ok {
		return ""
	}
	switch DomainType(domain) {
	case DomainPublic:
		return domain
	case DomainDisposable:
		return DomainDisposable
	}
	return ""
}

func signupTime(record map[string]any, s Settings, conn string) (time.Time, bool) {
	key := firstField(record, "registered", "registered_at", "registered_date", "user_registered", "date_joined", "created", "created_at")
	text, ok := record[key].(string)
	if key != "" && ok && s.Rule(key, conn) == Real && !SecretValue(text) {
		for _, layout := range []string{time.RFC3339, time.DateTime, "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02T15:04"} {
			if at, err := time.Parse(layout, text); err == nil {
				return at, true
			}
		}
	}
	return time.Time{}, false
}
