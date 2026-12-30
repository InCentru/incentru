// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"regexp"
	"slices"
	"strings"
)

// Only accept complete, literal expressions. In particular a command that
// reads a password, or a string with interpolation, has no value here.
const (
	psVariable = `\$\w+`
	psText     = `(?:` + psVariable + `|'[^'\r\n]+'|"[^"$\x60\r\n]+")`
	psGap      = `(?:[ \t]|\x60\r?\n)+`
	psEnd      = `[ \t]*(?:[;#)}\r\n]|$)`

	// The password stands after the switches, before them, or in front of a pipe.
	psPlain  = `(?:` + psGap + `-(?:Force|String))*` + psGap + `-AsPlainText(?:` + psGap + `-(?:Force|String))*`
	psSecure = `(?:ConvertTo-SecureString(?:` +
		psPlain + psGap + `(` + psText + `)(?:` + psGap + `-Force)?|` +
		`(?:` + psGap + `-(?:Force|String))*` + psGap + `(` + psText + `)` + psPlain + `)|` +
		`(` + psText + `)[ \t]*\|\s*ConvertTo-SecureString` + psPlain + `)`

	psType = `["']?(?:System\.Management\.Automation\.)?PSCredential["']?`
	psPair = `(` + psText + `)\s*,\s*(` + psVariable + `|\(\s*` + psUncaught + `\s*\))`
	// The same as psSecure, for the inside of another expression.
	psUncaught = `(?:ConvertTo-SecureString(?:` + psGap + `(?:-(?:Force|String|AsPlainText)|` + psText + `))+|` +
		psText + `[ \t]*\|\s*ConvertTo-SecureString(?:` + psGap + `-(?:Force|String|AsPlainText))+)`
	psNew = `(?:New-Object` + psGap + `(?:-TypeName` + psGap + `)?` + psType + `(?:` + psGap + `-Arg(?:umentList|s)?)?|\[` + psType + `\]::new)`
)

var (
	psAssignment  = regexp.MustCompile(`(\$\w+)[ \t]*\+?=[ \t]*`)
	psReference   = regexp.MustCompile(`^` + psVariable + `$`)
	psString      = regexp.MustCompile(`^(` + psText + `)` + psEnd)
	psPassword    = regexp.MustCompile(`(?i)^\s*` + psSecure + psEnd)
	psPasswords   = regexp.MustCompile(`(?i)` + psSecure + psEnd)
	psConstructor = regexp.MustCompile(`(?i)^\s*` + psNew + `(?:\s*@?\(\s*` + psPair + `\s*\)|` + psGap + psPair + `)` + psEnd)
	psCommand     = regexp.MustCompile(`(?i)^\s*(?:(?:(?:\[[\w.\[\]]+\]\s*)?\$[\w:.]+\s*\+?=|\$\w+\s+in\s|return\s)\s*)?(?:\w+\\)?([a-z]+-[a-z]+)\s`)
)

type psDefinitions struct {
	s         *search
	starts    map[string]int
	passwords map[span]bool
}

func (s *search) powerShellDefinitions() psDefinitions {
	d := psDefinitions{s, map[string]int{}, map[span]bool{}}
	if s.lang != "PowerShell" {
		return d
	}
	// Keep dynamic assignments too. A second assignment, including a
	// prompt or a file read, makes a variable unsafe to suggest.
	assignments := psAssignment.FindAllStringSubmatchIndex(s.text, -1)
	for _, a := range assignments {
		if _, inside := s.region(a[0]); inside {
			continue
		}
		name := strings.ToLower(s.text[a[2]:a[3]])
		if _, exists := d.starts[name]; exists || strings.TrimSpace(s.text[a[3]:a[1]]) != "=" {
			d.starts[name] = 0
		} else {
			d.starts[name] = a[1]
		}
	}
	for _, m := range psPasswords.FindAllStringSubmatchIndex(s.text, -1) {
		if r, inside := s.region(m[0]); inside && r.start < m[0] {
			continue
		}
		if v, ok := d.literal(groups(m, 0)[0]); ok {
			d.passwords[v] = true
			s.mark(v.start, v.end, "password", true, true)
		}
	}
	return d
}

func (d psDefinitions) inPassword(pos int) bool {
	if len(d.passwords) == 0 {
		return false
	}
	r, ok := d.s.region(pos)
	return ok && d.passwords[span{r.start + 1, r.end - 1}]
}

func (d psDefinitions) definition(v span, pattern *regexp.Regexp) []span {
	x := d.s.text[v.start:v.end]
	if !psReference.MatchString(x) {
		return nil
	}
	i := d.starts[strings.ToLower(x)]
	if i == 0 || i >= v.start {
		return nil
	}
	m := pattern.FindStringSubmatchIndex(d.s.text[i:])
	if m == nil {
		return nil
	}
	return groups(m, i)
}

// groups are the parts a pattern took, in a text that starts at i.
func groups(m []int, i int) []span {
	var out []span
	for j := 2; j < len(m); j += 2 {
		if m[j] >= 0 {
			out = append(out, span{i + m[j], i + m[j+1]})
		}
	}
	return out
}

// expression is what v holds: written out in brackets, or behind a variable.
func (d psDefinitions) expression(v span, pattern *regexp.Regexp) []span {
	if d.s.text[v.start] != '(' {
		return d.definition(v, pattern)
	}
	m := pattern.FindStringSubmatchIndex(d.s.text[v.start+1:])
	if m == nil {
		return nil
	}
	return groups(m, v.start+1)
}

func (d psDefinitions) literal(v span) (span, bool) {
	for range 5 {
		if d.s.text[v.start] != '$' {
			return span{v.start + 1, v.end - 1}, true
		}
		args := d.definition(v, psString)
		if args == nil {
			break
		}
		v = args[0]
	}
	return span{}, false
}

type credential struct{ user, password string }

func (d psDefinitions) credential(v span) credential {
	if v.start >= v.end || d.s.quoted(v) {
		return credential{}
	}
	args := d.expression(v, psConstructor)
	if args == nil {
		return credential{}
	}
	user, ok := d.literal(args[0])
	secure := d.expression(args[1], psPassword)
	if !ok || secure == nil {
		return credential{}
	}
	password, ok := d.literal(secure[0])
	if !ok || d.passwords[user] {
		return credential{}
	}
	d.s.mark(user.start, user.end, "login", true, true)
	return credential{d.s.text[user.start:user.end], d.s.text[password.start:password.end]}
}

// statementBefore is the text before pos that belongs to the same command: back to the end of the line
// before, a pipe, or the bracket the command stands in. Strings and blocks are stepped over.
func (s *search) statementBefore(pos int) string {
	depth := 0
	for i := pos - 1; i >= max(0, pos-longest); i-- {
		if r, inside := s.region(i); inside {
			if s.text[r.start] == '#' && depth == 0 {
				return s.text[r.end:pos]
			}
			i = r.start
			continue
		}
		switch s.text[i] {
		case ')', ']', '}':
			depth++
		case '(', '[', '{':
			if depth--; depth < 0 {
				return s.text[i+1 : pos]
			}
		case '\n', ';', '|':
			if depth == 0 && !strings.HasSuffix(strings.TrimSuffix(s.text[:i], "\r"), "`") {
				return s.text[i+1 : pos]
			}
		}
	}
	if pos > longest {
		return ""
	}
	return s.text[:pos]
}

// A credential belongs to the cmdlet on this statement. Other commands
// can use the same switch, even when only one system was recognized.
func (s *search) credentialOwner(signs []*match, pos int) *match {
	if _, inside := s.region(pos); inside {
		return nil
	}
	parts := psCommand.FindStringSubmatch(s.statementBefore(pos))
	if parts == nil {
		return nil
	}
	command := strings.ToLower(parts[1])
	for _, m := range signs {
		if !slices.ContainsFunc(m.sign.Words, func(w string) bool { return signWord(command, w) }) {
			continue
		}
		if m.key == "ldap" && strings.Contains(command, "-ad") ||
			m.key == "smtp" && command == "send-mailmessage" ||
			m.key == "sql" && command == "invoke-sqlcmd" {
			return m
		}
	}
	return nil
}

// Suggest the pair together, including when a command also takes
// separate user and password options.
func (m *match) suggestCredential(c credential) {
	user, password := "user", "password"
	switch m.key {
	case "ldap":
		user, password = "bind_dn", "bind_password"
	case "smtp":
		user = "username"
	}
	if !slices.Contains(m.sign.SecretFields, password) {
		return
	}
	if c == (credential{}) || m.ambiguous[user] || m.ambiguous[password] ||
		m.fields[user] != "" && m.fields[user] != c.user ||
		m.fields[password] != "" && m.fields[password] != c.password {
		delete(m.fields, user)
		delete(m.fields, password)
		return
	}
	m.fields[user], m.fields[password] = c.user, c.password
}
