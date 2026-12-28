// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	_ "embed"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Shapes Shape returns.
const (
	ShapeNumber        = "number"
	ShapeRandom        = "random"
	ShapeWordAndNumber = "word and number"
	ShapeWord          = "word"
)

// Kinds of mail domain DomainType returns.
const (
	DomainPublic     = "public"
	DomainDisposable = "disposable"
	DomainOwn        = "own"
)

// hinted is what the hints rule sends for a string: its placeholder, with facts about it that name
// nobody. For an email address: whether its domain is a public mail provider, a throwaway one or
// the sender's own, the provider's domain (never an own domain, only its top level), and the shape
// of the part before the "@". For any other string: its shape and its length.
// Signs describe what spam sign-ups often show. They are never proof.
func hinted(value, token string, more []string) map[string]any {
	out := map[string]any{"value": token}
	if signs := append(Signs(value), more...); len(signs) != 0 {
		out["signs"] = signs
	}
	if local, domain, ok := splitEmail(value); ok {
		kind, known := domainType(domain)
		out["domain_type"] = kind
		if kind == DomainOwn {
			if tld := topLevel(domain); tld != "" {
				out["top_level"] = tld
			}
		} else {
			out["domain"] = known
		}
		if shape := Shape(local); shape != "" {
			out["looks"] = shape
		}
		return out
	}
	if shape := Shape(value); shape != "" {
		out["looks"] = shape
	}
	out["characters"] = utf8.RuneCountInString(value)
	return out
}

// Looks says what the hints rule tells of a value: its shape, that of the part before the "@" for
// an email address, and whose mail domain an address is at.
func Looks(value string) (shape, domain string) {
	if local, d, ok := splitEmail(value); ok {
		return Shape(local), DomainType(d)
	}
	return Shape(value), ""
}

// splitEmail splits an email address into the part before the "@" and its domain, lower-cased and
// without a trailing dot. ok is false when value is not shaped like an address.
func splitEmail(value string) (local, domain string, ok bool) {
	value = strings.TrimSpace(value)
	if strings.Count(value, "@") != 1 || strings.ContainsFunc(value, unicode.IsSpace) {
		return "", "", false
	}
	local, domain, _ = strings.Cut(value, "@")
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	if local == "" || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") {
		return "", "", false
	}
	return local, domain, true
}

// DomainType says whether a mail domain belongs to a public mail provider, to a throwaway
// (disposable) one, or to someone's own: "public", "disposable" or "own".
func DomainType(domain string) string {
	kind, _ := domainType(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), "."))
	return kind
}

// domainType is DomainType, with the listed domain that matched: a subdomain of a throwaway
// provider gives the provider's domain, so no part a person chose is sent.
func domainType(domain string) (kind, listed string) {
	if publicMail[domain] {
		return DomainPublic, domain
	}
	for d := domain; ; {
		if disposableMail()[d] {
			return DomainDisposable, d
		}
		_, parent, ok := strings.Cut(d, ".")
		if !ok || !strings.Contains(parent, ".") {
			return DomainOwn, ""
		}
		d = parent
	}
}

// topLevel is a domain's last label when it is letters only ("ro" for "example.ro").
func topLevel(domain string) string {
	tld := domain[strings.LastIndexByte(domain, '.')+1:]
	if tld == "" || strings.ContainsFunc(tld, func(r rune) bool { return r < 'a' || r > 'z' }) {
		return ""
	}
	return tld
}

// Shape says what a login or the part of an email address before the "@" looks like:
// "number" (digits only), "random" (letters and digits no person would pick as a name, such as
// "xk7qzp92"), "word and number" ("maria1987"), or "word" ("jane.doe", and whatever it cannot
// tell). It is "" for a value with neither letters nor digits.
func Shape(s string) string {
	s = strings.ToLower(s)
	parts := strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("._-+ ", r) })
	joined := strings.Join(parts, "")
	letters, digits := 0, 0
	for _, r := range joined {
		switch {
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digits++
		}
	}
	switch {
	case letters == 0 && digits == 0:
		return ""
	case letters == 0:
		return ShapeNumber
	case looksRandom(parts, joined):
		return ShapeRandom
	}
	stem := strings.TrimRightFunc(joined, unicode.IsDigit)
	if utf8.RuneCountInString(joined)-utf8.RuneCountInString(stem) >= 2 && stem != "" && !strings.ContainsFunc(stem, unicode.IsDigit) {
		return ShapeWordAndNumber
	}
	return ShapeWord
}

// looksRandom holds the signs of a generated name. It leans towards "no": a name from any language
// must not read as random, so each sign asks for more than names have.
func looksRandom(parts []string, joined string) bool {
	// five consonants in a row ("qwrtz"); names in Polish or German stop at four ("szcz", "schm")
	for _, p := range parts {
		run := 0
		for _, r := range p {
			if r >= 'a' && r <= 'z' && !strings.ContainsRune("aeiouy", r) {
				run++
				if run >= 5 {
					return true
				}
			} else {
				run = 0
			}
		}
	}
	ascii, vowels := 0, 0
	for _, r := range joined {
		if r >= 'a' && r <= 'z' {
			ascii++
			if strings.ContainsRune("aeiouy", r) {
				vowels++
			}
		}
	}
	// many letters and hardly a vowel among them
	if ascii >= 8 && float64(vowels)/float64(ascii) < 0.2 {
		return true
	}
	// letters and digits switching back and forth ("a8f3e9c1")
	if utf8.RuneCountInString(joined) >= 8 {
		switches, prevDigit, started := 0, false, false
		for _, r := range joined {
			isDigit := unicode.IsDigit(r)
			if started && isDigit != prevDigit {
				switches++
			}
			prevDigit, started = isDigit, true
		}
		if switches >= 3 {
			return true
		}
	}
	// a long hexadecimal string
	return len(joined) >= 16 && !strings.ContainsFunc(joined, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f')
	})
}

// publicMail are mail providers where anyone can open an address.
var publicMail = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range strings.Fields(`
		gmail.com googlemail.com
		outlook.com outlook.de outlook.fr outlook.es outlook.it
		hotmail.com hotmail.co.uk hotmail.de hotmail.fr hotmail.es hotmail.it hotmail.nl
		live.com live.co.uk live.de live.fr live.it live.nl msn.com
		yahoo.com yahoo.co.uk yahoo.de yahoo.fr yahoo.es yahoo.it yahoo.co.jp yahoo.com.br
		ymail.com rocketmail.com aol.com aim.com
		icloud.com me.com mac.com
		proton.me protonmail.com protonmail.ch pm.me
		gmx.com gmx.net gmx.de gmx.at gmx.ch web.de mail.com email.com
		yandex.com yandex.ru ya.ru mail.ru bk.ru inbox.ru list.ru rambler.ru
		zoho.com zohomail.com fastmail.com fastmail.fm hey.com
		tutanota.com tutanota.de tutamail.com tuta.io tuta.com
		qq.com 163.com 126.com yeah.net sina.com sohu.com
		naver.com daum.net hanmail.net
		seznam.cz centrum.cz wp.pl o2.pl onet.pl interia.pl
		libero.it virgilio.it orange.fr laposte.net free.fr sfr.fr wanadoo.fr
		t-online.de freenet.de posteo.de posteo.net mailbox.org
		btinternet.com comcast.net verizon.net att.net sbcglobal.net
		rediffmail.com yahoo.co.in uol.com.br bol.com.br terra.com.br
		yahoo.ro`) {
		m[d] = true
	}
	return m
}()

//go:embed disposable_domains.txt
var disposableList string

var (
	disposableOnce sync.Once
	disposableSet  map[string]bool
)

// disposableMail are throwaway mail providers, read from the embedded list on first use.
func disposableMail() map[string]bool {
	disposableOnce.Do(func() {
		disposableSet = map[string]bool{}
		for _, line := range strings.Split(disposableList, "\n") {
			line = strings.ToLower(strings.TrimSpace(line))
			if line != "" && !strings.HasPrefix(line, "#") {
				disposableSet[line] = true
			}
		}
	})
	return disposableSet
}

// HasHints says whether a field exception or class rule can send hints on conn.
func (s Settings) HasHints(conn string) bool {
	for _, e := range s.Exceptions {
		if e.Rule == Hints && (e.Conn == "" || e.Conn == conn) && s.Rule(e.Field, conn) == Hints {
			return true
		}
	}
	for _, class := range []Class{Personal, Identifier} {
		if rule, _ := s.classRule(class, conn); rule == Hints &&
			(s.Floor == "" || stricter(rule, ruleAt(s.Floor, class)) == Hints) {
			return true
		}
	}
	return false
}
