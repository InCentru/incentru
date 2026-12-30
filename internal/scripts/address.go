// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"regexp"
	"slices"
	"strings"
)

// How well a sign fits an address, from the weakest to the strongest.
const (
	byScheme = iota + 1
	bySuffix
	byHost
	byCommand
	byPath
)

// A claim is the best sign found for an address.
type claim struct {
	owner        *match
	rank, length int
	path         string
}

func (c *claim) prefer(d claim) {
	if d.rank > c.rank || d.rank == c.rank && d.length > c.length {
		*c = d
	}
}

// An address is written out in the script, or it is a variable with a path after it.
type address struct {
	span
	claim
	server, scheme, host, path string
	written                    span       // the host as the script writes it
	named                      int        // where the name it is given starts, or -1
	bases                      []*address // for a variable: the addresses it can hold
	owners                     []*match
}

// variablePath is a path after a variable inside a text: "$SITE/x", f"{self.base}/x", "$($base)/x", "%SITE%/x".
// joinedPath is a path in a text of its own: base + "/x", urljoin(base, "/x").
// filledIn is what follows a text whose variables come after it: "{}/x".format(base), "%s/x" % base.
var (
	variablePath = regexp.MustCompile("(?:\\$?\\{(?:[\\w.\\[\\]\"']*[.\\[\"'])?(\\w*)[\"'\\]]*(?:%/|:-[^}\\s]*)?\\}|\\$\\(\\$(?:\\w+\\.)*(\\w+)\\)|\\$(?:env:)?(\\w+)|%(\\w+)%|%s)(/[^\\s'\"\x60]*)")
	joinedPath   = regexp.MustCompile("\\b(\\w+)(?:\\.r?strip\\([^)\\s]*\\)|[\"'\\])]+)?[ \\t]*[+,][ \\t]*[\"'\x60](/[^\\s'\"\x60]*)")
	filledIn     = regexp.MustCompile("^[^\"'\\n]*[\"']+[ \\t]*(?:\\.format\\(|%)[ \\t]*\\(?(?:\\w+\\.)*(\\w+)")
)

// addressName is the text before an address that gives it a name: base = ", "base": ", SITE="${SITE:-,
// URL = os.environ.get("URL", ".
var addressName = regexp.MustCompile("([\\pL\\pN_]+)[\"'\\])}]*[ \\t]*(?::=|=>|=|:)[ \\t]*" +
	"(?:[\\w.]+\\([ \\t]*[\"'][^\"']*[\"'][ \\t]*,[ \\t]*|[\"']?\\$\\{\\w+:?[-=]|[\\w.$()\\[\\]\"']+[ \\t]*(?:\\|\\||\\?\\?|\\bor\\b)[ \\t]*)?" +
	"[fFrRbBuU]?[\"'\x60]?$")

// A command or client takes its server as the first argument, or after a name such as --server or url=.
var (
	firstArgument = regexp.MustCompile("^(?:\\.\\w+)*(?:[ \\t]*\\(\\s*|[ \\t]+(?:[\x60\\\\]\\r?\\n[ \\t]*)?)(?:[fFrRbBuU]?[\"'])?")
	namedArgument = regexp.MustCompile("(-{0,2}\\b[\\w-]+)[\"']?([ \\t]*[=:][ \\t]*|[ \\t]+(?:[\x60\\\\]\\r?\\n[ \\t]*)?)(?:[fFrRbBuU]?[\"'])?")
	serverName    = regexp.MustCompile(`(?i)^-{0,2}(?:url|uri|server|host|address|(?:base|api|server|site)[-_]?ur[il])$`)
	argumentName  = regexp.MustCompile(`^[$%]?[{]?(?:\w+\.)*(\w+)`)
	folder        = regexp.MustCompile(`^(?:[/.~\\]|[A-Za-z]:\\)`)
)

// longestStatement keeps a bracket that is never closed from reaching over the whole script.
const longestStatement = 1000

// statement is what follows a command or client, up to the end of its statement.
func (s *search) statement(i int) string {
	limit := min(len(s.text), i+longestStatement)
	if r, ok := s.region(i); ok && r.start < i {
		limit = min(limit, r.end)
	}
	depth := 0
	for j := i; j < limit; j++ {
		if r, ok := s.region(j); ok && r.start == j && r.end <= limit {
			j = r.end - 1
			continue
		}
		switch s.text[j] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ';', '|', '&':
			if depth == 0 {
				return s.text[i:j]
			}
		case '\n':
			line := strings.TrimRight(s.text[i:j], " \t\r")
			if depth == 0 && !strings.HasSuffix(line, "\\") && !strings.HasSuffix(line, "\x60") {
				return s.text[i:j]
			}
		}
		if depth < 0 {
			return s.text[i:j]
		}
	}
	return s.text[i:limit]
}

// addresses lists the addresses written out, the paths after a variable, and the addresses by the variable that holds them.
// It leaves out what stands where skip says so, such as inside a password.
func (s *search) addresses(skip func(int) bool) (literal, joined []*address, names map[string][]*address) {
	t := s.text
	names = map[string][]*address{}
	end := 0
	for _, v := range addressRE.FindAllStringSubmatchIndex(t, -1) {
		if skip(v[0]) {
			continue
		}
		a := &address{span: span{v[0], v[1]}, written: span{v[4], v[5]}, named: -1, scheme: strings.ToLower(t[v[2]:v[3]]), host: strings.ToLower(t[v[4]:v[5]])}
		port := v[1]
		if v[6] >= 0 {
			a.path, port = strings.ToLower(t[v[6]:v[7]]), v[6]
		}
		a.server = strings.ToLower(t[v[4]:port])
		literal = append(literal, a)
		start := max(strings.LastIndexByte(t[:v[0]], '\n')+1, v[0]-200, end)
		if m := addressName.FindStringSubmatchIndex(t[start:v[0]]); m != nil {
			a.named = start + m[2]
			name := strings.ToLower(t[a.named : start+m[3]])
			names[name] = append(names[name], a)
		}
		end = v[1]
	}
	for _, re := range []*regexp.Regexp{variablePath, joinedPath} {
		n := 0
		for _, v := range re.FindAllStringSubmatchIndex(t, -1) {
			for n < len(literal) && literal[n].end <= v[0] {
				n++
			}
			last := len(v) - 2
			if skip(v[last]) {
				continue
			}
			if n < len(literal) && literal[n].start < v[last] {
				continue // part of an address that is written out
			}
			name := ""
			for g := 2; g < last; g += 2 {
				if v[g] >= 0 {
					name += strings.ToLower(t[v[g]:v[g+1]])
				}
			}
			if name == "" {
				if m := filledIn.FindStringSubmatch(t[v[1]:min(len(t), v[1]+200)]); m != nil {
					name = strings.ToLower(m[1])
				}
			}
			a := &address{span: span{v[0], v[1]}, server: "$" + name, path: strings.ToLower(t[v[last]:v[last+1]]), bases: names[name]}
			if len(a.bases) == 0 {
				defs := s.vars[name]
				if len(defs) > 0 && !slices.ContainsFunc(defs, func(d span) bool { return !folder.MatchString(t[d.start:d.end]) }) {
					continue
				}
				if len(defs) == 1 && !skip(defs[0].start) {
					if x := t[defs[0].start:defs[0].end]; strings.Contains(x, ".") && hostOnly.MatchString(x) {
						a.host = strings.ToLower(x)
					}
				}
			}
			joined = append(joined, a)
		}
	}
	return literal, joined, names
}

// signs compares an address with the addresses and paths the signs declare.
func (c *claim) signs(signs []*match, scheme, host, path string) {
	for _, m := range signs {
		for _, v := range m.sign.Addresses {
			v = strings.ToLower(v)
			switch {
			case v == host:
				c.prefer(claim{m, byHost, len(v), ""})
			case strings.HasPrefix(v, "*.") && strings.HasSuffix(host, v[1:]):
				c.prefer(claim{m, bySuffix, len(v), ""})
			case v == scheme:
				c.prefer(claim{m, byScheme, len(v), ""})
			}
		}
		for _, v := range m.sign.Paths {
			if v = strings.ToLower(v); strings.Contains(path, v) {
				c.prefer(claim{m, byPath, len(v), v})
			}
		}
	}
}

// commands gives a system the addresses its own commands and clients take, and those in a variable named after it.
func (s *search) commands(m *match, literal []*address, names map[string][]*address) {
	at := map[int]*address{}
	for _, a := range literal {
		at[a.start] = a
		if _, ok := slices.BinarySearch(m.commands, a.named); ok {
			a.prefer(claim{m, byCommand, a.named, ""})
		}
	}
	for _, pos := range m.commands {
		start := pos + len(commandRE.FindString(s.text[pos:]))
		text := s.statement(start)
		take := func(i int) {
			// The nearest command before the address wins.
			c := claim{m, byCommand, pos, ""}
			if a := at[start+i]; a != nil {
				a.prefer(c)
			} else if n := argumentName.FindStringSubmatch(text[i:]); n != nil {
				for _, a := range names[strings.ToLower(n[1])] {
					a.prefer(c)
				}
			}
		}
		if v := firstArgument.FindStringIndex(text); v != nil {
			take(v[1])
		}
		for _, v := range namedArgument.FindAllStringSubmatchIndex(text, -1) {
			name := text[v[2]:v[3]]
			if !strings.HasPrefix(name, "-") && !strings.ContainsAny(text[v[4]:v[5]], "=:") {
				continue
			}
			if serverName.MatchString(name) || serverName.MatchString(strings.ReplaceAll(m.field(name), "_", "-")) {
				take(v[1])
			}
		}
	}
}

// claimed says which system each address belongs to.
func (s *search) claimed(signs []*match, literal, joined []*address, names map[string][]*address) {
	for _, a := range literal {
		a.signs(signs, a.scheme, a.host, a.path)
	}
	for _, m := range signs {
		if !m.sign.Given && len(literal) > 0 {
			s.commands(m, literal, names)
		}
	}
	for _, a := range joined {
		if len(a.bases) == 0 {
			a.signs(signs, "", a.host, a.path)
			continue
		}
		a.server = a.bases[0].server
		for _, b := range a.bases {
			a.signs(signs, b.scheme, b.host, strings.TrimSuffix(b.path, "/")+a.path)
		}
	}
	// One system can declare /api/v4/ and another /api/v4/posts. A server that shows the longer
	// path is the second system at its other addresses too.
	paths := map[string]map[string]claim{}
	all := slices.Concat(literal, joined)
	for _, a := range all {
		if a.rank == byPath {
			if paths[a.server] == nil {
				paths[a.server] = map[string]claim{}
			}
			paths[a.server][a.claim.path] = a.claim
		}
	}
	for _, a := range all {
		if a.rank == byPath {
			for path, c := range paths[a.server] {
				if strings.Contains(path, a.claim.path) {
					a.prefer(c)
				}
			}
		}
	}
	// A variable belongs to the systems of the paths that follow it.
	for _, a := range joined {
		if a.owner == nil {
			continue
		}
		for _, b := range a.bases {
			if a.rank >= b.rank && !slices.Contains(b.owners, a.owner) {
				b.owners = append(b.owners, a.owner)
			}
		}
	}
	servers := map[string][]*match{}
	for _, a := range literal {
		if len(a.owners) == 0 && a.owner != nil {
			a.owners = []*match{a.owner}
		}
		if a.rank == byCommand || len(a.owners) > 0 && a.named >= 0 {
			servers[a.server] = append(servers[a.server], a.owners...)
		}
	}
	// The other addresses of a server that a command or a variable gives to one system.
	for _, a := range literal {
		if o := servers[a.server]; len(a.owners) == 0 && len(o) > 0 && !slices.ContainsFunc(o, func(m *match) bool { return m != o[0] }) {
			a.owners = o[:1]
		}
	}
}
