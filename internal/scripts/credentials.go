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
	psValue    = `(` + psVariable + `|'[^'\r\n]+'|"[^"$\x60\r\n]+")`
	psEnd      = `[ \t]*(?:[;#\r\n]|$)`
	psType     = `(?:System\.Management\.Automation\.)?PSCredential`
)

var (
	psAssignment  = regexp.MustCompile(`(\$\w+)[ \t]*\+?=[ \t]*`)
	psReference   = regexp.MustCompile(`^` + psVariable + `$`)
	psString      = regexp.MustCompile(`^` + psValue + psEnd)
	psSecure      = regexp.MustCompile(`(?i)^ConvertTo-SecureString[ \t]+(?:-String[ \t]+)?` + psValue + `[ \t]+(?:-Force[ \t]+)?-AsPlainText(?:[ \t]+-Force)?` + psEnd)
	psConstructor = regexp.MustCompile(`(?i)^(?:New-Object[ \t]+(?:-TypeName[ \t]+)?` + psType + `|\[` + psType + `\]::new)\s*\(\s*` + psValue + `\s*,\s*(` + psVariable + `)\s*\)` + psEnd)
	psCommand     = regexp.MustCompile(`(?i)^\s*(?:\$\w+\s*=\s*)?([a-z]+-[a-z]+)\s`)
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
	for _, a := range assignments {
		i := a[1]
		if _, inside := s.region(a[0]); inside {
			continue
		}
		if m := psSecure.FindStringSubmatchIndex(s.text[i:]); m != nil {
			if v, ok := d.literal(span{i + m[2], i + m[3]}); ok {
				d.passwords[v] = true
				s.mark(v.start, v.end, "password", true, true)
			}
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
	var args []span
	for j := 2; j < len(m); j += 2 {
		args = append(args, span{i + m[j], i + m[j+1]})
	}
	return args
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
	if d.s.quoted(v) {
		return credential{}
	}
	args := d.definition(v, psConstructor)
	if args == nil {
		return credential{}
	}
	user, ok := d.literal(args[0])
	secure := d.definition(args[1], psSecure)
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

// A credential belongs to the cmdlet on this statement. Other commands
// can use the same switch, even when only one system was recognized.
func (s *search) credentialOwner(signs []*match, pos int) *match {
	if _, inside := s.region(pos); inside {
		return nil
	}
	start := pos
	for start > 0 {
		start = strings.LastIndexAny(s.text[:start], "\n;|") + 1
		if start == 0 || s.text[start-1] != '\n' || !strings.HasSuffix(strings.TrimSuffix(s.text[:start-1], "\r"), "`") {
			break
		}
		start--
	}
	parts := psCommand.FindStringSubmatch(s.text[start:pos])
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
