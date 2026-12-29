// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/InCentru/incentru/internal/masking"
)

var (
	prefix      = regexp.MustCompile(`(?i)^(?:r|f|b|rf|fr|br|rb|u|n|@)["']`)
	hexString   = regexp.MustCompile(`(?i)^[0-9a-f]{16,}$`)
	secureFlags = regexp.MustCompile(`(?i)^(?:-(?:asplaintext|force|string)\s+)+`)
	batchSet    = regexp.MustCompile(`(?im)^[ \t]*@?set[ \t]+"?([\w.-]+)=([^\r\n&]+)`)
	optionStart = regexp.MustCompile(`(?:^|[\s"',(])(--?[a-zA-Z][\w-]*)`)
	optionGap   = regexp.MustCompile(`^(?:["']\s*,\s*|[=:]|\s+)`)
)

var mailAddress = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)

var (
	assignment  = regexp.MustCompile(`(?i)([\w.-]+)["']?\s*(?::=|=>|=|:)\s*`)
	secretArg   = regexp.MustCompile(`(?i)(?:\bidentified\s+by|\b(?:password|passwd|pass|pwd|secret|token|key|apikey|bearer|basic|api[_-]key)(?:\s+is)?|--?[\w-]*(?:password|passwd|pwd|token|secret|api[_-]?key)|\bsshpass\s+-p|convertto-securestring(?:\s+-string)?)["']?(?:\s+|["']?,\s*|\s*[:=]\s*)`)
	exception   = regexp.MustCompile(`(?i)(?:length|policy|field|file|path|expires|expiry|days|age|enabled|changed|lastset|reset|neverexpires|timeout|url|name|format|prompt|column|count|size)$`)
	loginCall   = regexp.MustCompile(`(?i)\b(?:login|connect|auth|authenticate|pscredential|networkcredential|httpbasicauth|simple_bind(?:_s)?|bind|setpassword|credentials?|securestring|changepassword)\s*(?:\]\s*::new\s*)?\(((?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^)"'])*)`)
	literal     = regexp.MustCompile(`(?s)"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'`)
	urlUserPass = regexp.MustCompile(`(?i)\b\w+://([^:\s"'@/]+):([^@/\s"']+)@`)
	userPass    = regexp.MustCompile(`(?:^|\s)(?:-u|--user)(?:\s+|=)(?:"([^:"\s]+):([^"]+)"|'([^:'\s]+):([^']+)'|([^:\s]+):(\S+))`)
	netUse      = regexp.MustCompile(`(?i)\bnet\s+use\s+(?:\S+\s+)?\\\\\S+\s+("[^"]+"|'[^']+'|\S+)\s+/user:([^\s]+)`)
	nextLiteral = regexp.MustCompile(`^\s*(?:\+|&|\.)\s*`)
	variable    = regexp.MustCompile(`^(?:\$\{?(\w+)\}?|%(\w+)%|(\w+))$`)
	bare        = regexp.MustCompile(`^[^\s"',;()\]}]+`)
	guid        = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\b`)
	dn          = regexp.MustCompile(`(?i)\b(?:cn|ou|uid|dc|o)=[^,()'";\r\n]+(?:,\s*(?:cn|ou|dc|o|uid)=[^,()'";\r\n]+)+`)
	pathRE      = regexp.MustCompile(`(?i)(?:^|[\s("'=])((?:[a-z]:[\\/]|\\\\|\.{0,2}/|~/)[^'"\r\n|<>;()]+|[\w.-]+\.(?:csv|xlsx?|txt|json|xml|log|tsv|ini|sql|ps1|py|sh|pem|conf)\b)`)
	hostRE      = regexp.MustCompile(`(?i)(?:^|[\s("'=/:])((?:[\w-]+\.){2,}[a-z]{2,}|\d{1,3}(?:\.\d{1,3}){3})\b`)
	suspect     = regexp.MustCompile(`[^\s"']{6,}`)
	encoded     = regexp.MustCompile(`^(?:[a-fA-F0-9]{16,}|[A-Za-z0-9+/]{16,}={0,2})$`)
)

// options keeps the separator before the next switch available, including
// when an option with no argument precedes the one that holds a password.
func (s *search) options() [][]int {
	var out [][]int
	for _, m := range optionStart.FindAllStringSubmatchIndex(s.text, -1) {
		gap := optionGap.FindString(s.text[m[1]:])
		if gap != "" {
			m[1] += len(gap)
			out = append(out, m)
		}
	}
	return out
}

// value reads one argument, independent of the language guessed for the file.
func (s *search) value(i int) (span, int) {
	t := s.text
	if i >= len(t) {
		return span{}, i
	}
	if match := prefix.FindString(t[i:]); match != "" {
		i += len(match) - 1
	}
	q := t[i]
	if q == '\'' || q == '"' || q == 96 {
		delim := string(q)
		if strings.HasPrefix(t[i:], strings.Repeat(delim, 3)) {
			delim = strings.Repeat(delim, 3)
		}
		i += len(delim)
		for j := i; j < len(t); j++ {
			if strings.HasPrefix(t[j:], delim) {
				if strings.HasPrefix(t[j+len(delim):], delim) {
					j += 2*len(delim) - 1
					continue
				}
				return span{i, j}, j + len(delim)
			}
			if (t[j] == '\\' || t[j] == 96) && j+1 < len(t) {
				j++
			}
		}
		return span{i, len(t)}, len(t)
	}
	end := i + len(bare.FindString(t[i:]))
	return span{i, end}, end
}

func (s *search) resolve(v span) []span {
	if v.start > 0 && strings.ContainsRune("'\"", rune(s.text[v.start-1])) && !strings.HasPrefix(s.text[v.start:v.end], "$") {
		return []span{v}
	}

	x := s.text[v.start:v.end]
	if m := variable.FindStringSubmatch(x); m != nil {
		if defs := s.vars[strings.ToLower(m[1]+m[2]+m[3])]; len(defs) > 0 && !slices.Contains(defs, v) {
			return defs
		}
	}
	return []span{v}
}

func (s *search) secret(v span, kind string) {
	for _, d := range s.resolve(v) {
		x := s.text[d.start:d.end]
		switch strings.ToLower(x) {
		case "", "true", "false", "null", "$true", "$false", "$null":
			continue
		}
		if d.start == 0 || !strings.ContainsRune("\"'\x60", rune(s.text[d.start-1])) {
			switch strings.ToLower(x) {
			case "none", "convertto-securestring", "new-object", "bearer", "basic":
				continue
			}
			if strings.HasPrefix(x, "$") && variable.MatchString(x) {
				continue
			}
		}
		s.mark(d.start, d.end, kind, true, true)
	}
}

func (s *search) arguments(i int, kind string) {
	for i < len(s.text) {
		v, next := s.value(i)
		s.secret(v, kind)
		join := nextLiteral.FindString(s.text[next:])
		if join == "" {
			break
		}
		i = next + len(join)
	}
}

func (s *search) assignments() {
	matches := assignment.FindAllStringSubmatchIndex(s.text, -1)
	for _, m := range matches {
		name := strings.ToLower(s.text[m[2]:m[3]])
		v, next := s.value(m[1])
		if v.start < v.end && strings.Contains(s.text[m[3]:m[1]], "=") {
			s.vars[name] = append(s.vars[name], v)
			for {
				join := nextLiteral.FindString(s.text[next:])
				if join == "" {
					break
				}
				v, next = s.value(next + len(join))
				s.vars[name] = append(s.vars[name], v)
			}
		}
	}
	for _, m := range matches {
		name := strings.ToLower(s.text[m[2]:m[3]])
		if (masking.SecretShaped(name) || name == "key" || name == "passphrase") && !exception.MatchString(name) {
			if strings.EqualFold(s.text[m[1]:min(len(s.text), m[1]+len("convertto-securestring"))], "convertto-securestring") {
				continue
			}
			kind := "password"
			if strings.Contains(name, "key") || strings.Contains(name, "token") {
				kind = "key"
			}
			s.arguments(m[1], kind)
		}
		if name == "server" || name == "host" || name == "hostname" || name == "data_source" {
			v, _ := s.value(m[1])
			s.markHost(v)
		}
	}
}

func (s *search) find(regions []span) {
	t := s.text
	for _, m := range batchSet.FindAllStringSubmatchIndex(t, -1) {
		name := t[m[2]:m[3]]
		if !masking.SecretShaped(name) || exception.MatchString(name) {
			continue
		}
		x := strings.TrimSuffix(t[m[4]:m[5]], "\"")
		if strings.ContainsAny(x, " \t") {
			s.mark(m[4], m[4]+len(x), "password", true, true)
		}
	}
	for _, d := range masking.SecretSpans(t) {
		s.mark(d[0], d[1], "key", true, true)
	}
	for _, d := range s.options() {
		opt := t[d[2]:d[3]]
		if masking.SecretShaped(opt) && !exception.MatchString(opt) {
			s.arguments(d[1], "password")
		}
	}
	for _, d := range secretArg.FindAllStringIndex(t, -1) {
		if d[0] > 0 && t[d[0]-1] == '$' {
			continue
		}
		word := strings.ToLower(t[d[0]:d[1]])
		if strings.HasPrefix(word, "convertto-securestring") {
			d[1] += len(secureFlags.FindString(t[d[1]:]))
		}
		kind := "password"
		if strings.Contains(word, "token") || strings.Contains(word, "key") || strings.Contains(word, "bearer") || strings.Contains(word, "basic") {
			kind = "key"
		}
		if d[1] < len(t) && !strings.ContainsRune("=:+)", rune(t[d[1]])) {
			s.arguments(d[1], kind)
		}
	}
	for _, rule := range []*regexp.Regexp{urlUserPass, userPass} {
		for _, m := range rule.FindAllStringSubmatchIndex(t, -1) {
			for i := 2; i < len(m); i += 4 {
				if m[i] >= 0 {
					s.secret(span{m[i], m[i+1]}, "login")
					s.secret(span{m[i+2], m[i+3]}, "password")
				}
			}
		}
	}
	for _, m := range netUse.FindAllStringSubmatchIndex(t, -1) {
		v, _ := s.value(m[2])
		s.secret(v, "password")
		s.secret(span{m[4], m[5]}, "login")
	}
	for _, m := range loginCall.FindAllStringSubmatchIndex(t, -1) {
		for _, q := range literal.FindAllStringIndex(t[m[2]:m[3]], -1) {
			a, b := m[2]+q[0]+1, m[2]+q[1]-1
			kind := "password"
			if strings.Contains(t[b:m[3]], ",") {
				kind = "login"
			}
			s.secret(span{a, b}, kind)
		}
	}
	for _, d := range guid.FindAllStringIndex(t, -1) {
		s.mark(d[0], d[1], "number", true, false)
	}
	for _, d := range dn.FindAllStringIndex(t, -1) {
		s.mark(d[0], d[1], "folder", true, false)
	}
	for _, d := range pathRE.FindAllStringSubmatchIndex(t, -1) {
		a, b := d[2], d[3]
		x := t[a:b]
		if strings.HasPrefix(x, "//") || x == "/" || strings.HasPrefix(strings.ToLower(x), "/user:") {
			continue
		}
		if a > 0 && !strings.ContainsRune("'\"", rune(t[a-1])) {
			if n := strings.IndexAny(x, " \t"); n >= 0 {
				b = a + n
			}
		}
		k := "file"
		if !strings.ContainsAny(t[a:b], ".") {
			k = "folder"
		}
		s.mark(a, b, k, true, false)
	}
	for _, d := range hostRE.FindAllStringSubmatchIndex(t, -1) {
		if d[3] < len(t) && t[d[3]] == '(' {
			continue
		}
		s.markHost(span{d[2], d[3]})
	}
	s.Scanner.Places(t, func(a, b int, k string) {
		if k == "person" {
			i, _ := slices.BinarySearchFunc(regions, a, func(r span, n int) int { return r.end - 1 - n })
			if i == len(regions) || a < regions[i].start {
				return
			}
		}
		s.mark(a, b, k, true, false)
	})
	for _, r := range regions {
		for _, d := range suspect.FindAllStringIndex(t[r.start:r.end], -1) {
			a, b := r.start+d[0], r.start+d[1]
			x := t[a:b]
			if suspicious(x) {
				s.mark(a, b, "key", false, true)
			}
		}
	}
}

func suspicious(x string) bool {
	if hexString.MatchString(x) || encoded.MatchString(x) && (strings.ContainsAny(x, "+=") || strings.ContainsFunc(x, unicode.IsDigit)) {
		return true
	}
	if strings.HasSuffix(x, ":") || strings.ContainsAny(x, "(){}") || strings.ContainsAny(x, "\\/") || strings.HasPrefix(x, "$") || strings.Contains(x, "://") || mailAddress.MatchString(x) || dn.MatchString(x) || guid.MatchString(x) || pathRE.MatchString(x) || strings.Count(x, ".") >= 2 || strings.EqualFold(x, "utf-16") || strings.EqualFold(x, "ctrl+c") || strings.Contains(x, "*:") {
		return false
	}
	digit, letter, symbol := 0, false, false
	for _, r := range x {
		switch {
		case unicode.IsDigit(r):
			digit++
		case unicode.IsLetter(r):
			letter = true
		case !strings.ContainsRune("-_=,;.", r):
			symbol = true
		}
	}
	return letter && (digit >= 3 || symbol)
}
