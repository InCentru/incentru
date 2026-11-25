// Package assistant builds the model request of a sealed assistant chat from the control
// plane's "parts", as contracts/assistant-chat.md describes. It does no I/O.
package assistant

import "strings"

const stopWords = "the and for with from that this these those all any can could would should " +
	"you your our their them they its not but are was were has have had into out about please " +
	"want need what which who whom how when where there here then than also just some only " +
	"each every one two very more most much many may might will shall does did done doing been " +
	"being let lets like make sure use using via per now new get got"

var stop = func() map[string]struct{} {
	m := map[string]struct{}{}
	for _, w := range strings.Fields(stopWords) {
		m[w] = struct{}{}
	}
	return m
}()

func isLowerOrDigit(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') }
func isUpper(r rune) bool        { return r >= 'A' && r <= 'Z' }
func isAlnum(r rune) bool        { return isLowerOrDigit(r) || isUpper(r) }

// stem cuts one of ing, ed, es, s off a word when three letters remain, never s after ss,
// then a final e off a word longer than three letters.
func stem(word string) string {
	for _, suffix := range []string{"ing", "ed", "es", "s"} {
		if strings.HasSuffix(word, suffix) && len(word)-len(suffix) >= 3 {
			if suffix == "s" && strings.HasSuffix(word, "ss") {
				break
			}
			word = word[:len(word)-len(suffix)]
			break
		}
	}
	if strings.HasSuffix(word, "e") && len(word) > 3 {
		word = word[:len(word)-1]
	}
	return word
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// Tokens returns the lower-cased, stemmed words of text, without short and common ones.
func Tokens(text string) map[string]struct{} {
	out := map[string]struct{}{}
	var part []byte
	flush := func() {
		if len(part) == 0 {
			return
		}
		word := strings.ToLower(string(part))
		part = part[:0]
		if len(word) < 3 || allDigits(word) {
			return
		}
		if _, ok := stop[word]; ok {
			return
		}
		out[stem(word)] = struct{}{}
	}
	var prev rune
	for _, r := range text {
		if !isAlnum(r) {
			flush()
		} else {
			if isUpper(r) && isLowerOrDigit(prev) {
				flush()
			}
			part = append(part, byte(r))
		}
		prev = r
	}
	flush()
	return out
}
