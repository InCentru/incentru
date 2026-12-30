// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/marketplace"
)

type Choice struct{ ID, Name string }
type System struct {
	Key, Is, State, Connection, Name, Suggest string
	Lines                                     []int
	Choices                                   []Choice `json:",omitempty"`
}

var addressRE = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)(?:[^/\s"']+@)?([a-z0-9_.-]+)(?::\d+)?(/[^\s'"]*)?`)
var commandRE = regexp.MustCompile(`[\pL\pN_-]+`)
var hostOnly = regexp.MustCompile(`^[\w.-]+$`)

func (s *search) markHost(v span) {
	x := s.text[v.start:v.end]
	if hostOnly.MatchString(x) && !s.public[strings.ToLower(x)] {
		s.mark(v.start, v.end, "server", true, false)
	}
}

func hostOf(v string) string {
	if !strings.Contains(v, "://") {
		v = "//" + v
	}
	if u, err := url.Parse(v); err == nil {
		return strings.ToLower(u.Hostname())
	}
	return ""
}

func at(c local.Connection, host string) bool {
	if host == "" {
		return false
	}
	for k, v := range c.Config {
		x, ok := v.(string)
		if !ok {
			continue
		}
		if strings.Contains(x, "://") || strings.Contains(k, "host") || strings.Contains(k, "url") || strings.Contains(k, "uri") || k == "address" || k == "server" {
			if hostOf(x) == host {
				return true
			}
		}
	}
	return false
}

func signWord(w, pattern string) bool {
	p := strings.ToLower(pattern)
	return w == p || strings.HasPrefix(p, "*") && strings.HasSuffix(w, p[1:]) || strings.HasSuffix(p, "*") && strings.HasPrefix(w, p[:len(p)-1])
}

type match struct {
	key       string
	sign      marketplace.IndexScriptSign
	lines     []int
	host      string
	commands  []int
	ambiguous map[string]bool
	fields    map[string]string
}

// A path can follow an interpolated name or be appended as a string.
var variablePath = regexp.MustCompile(`(\$?\{\w+\}|\$\w+|%\w+%)(/[^\s'"]*)`)
var joinedPath = regexp.MustCompile(`\b(\w+)[ \t]*\+[ \t]*["'](/[^\s'"]*)`)

// A client takes the server as its first argument. A command may have
// subcommands before a server switch, as in "config credentials --server".
var serverArgument = regexp.MustCompile(`(?i)^(?:\.\w+)*` +
	`(?:[ \t]*\(\s*(?:(?:url|server|base_url|address)\s*=\s*)?|` +
	`(?:[ \t]+[\w-]+){0,6}[ \t]+--?(?:url|server|host|address|base-url)(?:[ \t]+|=)|[ \t]+)` +
	`["']?([\w$%{}]+)`)

type addressMatch struct {
	owner              *match
	rank, length, line int
}

const (
	byScheme = iota + 1
	bySuffix
	byHost
	byCommand
	byPath
)

func (a *addressMatch) prefer(m *match, rank, length, line int) {
	if rank > a.rank || rank == a.rank && length > a.length {
		*a = addressMatch{m, rank, length, line}
	}
}

func (a *addressMatch) path(signs []*match, path string, line int) {
	path = strings.ToLower(path)
	for _, m := range signs {
		for _, v := range m.sign.Paths {
			if strings.Contains(path, strings.ToLower(v)) {
				a.prefer(m, byPath, len(v), line)
			}
		}
	}
}

// Link uses of a base address to its definition. A name with several
// definitions does not identify a single server.
func (s *search) addressUses(signs []*match, addresses, paths [][]int) (map[int]addressMatch, bool) {
	uses := map[int]addressMatch{}
	for _, a := range addresses {
		uses[a[0]] = addressMatch{}
	}
	matchedPath := false
	definition := func(name string) int {
		defs := s.vars[strings.ToLower(strings.Trim(name, "$%{}"))]
		if len(defs) != 1 {
			return -1
		}
		start := defs[0].start
		if _, ok := uses[start]; !ok {
			return -1
		}
		return start
	}
	for _, v := range paths {
		start := definition(s.text[v[2]:v[3]])
		a := uses[start]
		a.path(signs, s.text[v[4]:v[5]], s.line(v[0]))
		if start >= 0 {
			uses[start] = a
		} else if a.owner != nil {
			// Even when the server is supplied at run time, the path can identify the system.
			a.owner.lines = append(a.owner.lines, a.line)
			matchedPath = true
		}
	}
	for _, m := range signs {
		if m.sign.Given {
			continue
		}
		for _, pos := range m.commands {
			end := pos + len(commandRE.FindString(s.text[pos:]))
			arg := serverArgument.FindStringSubmatchIndex(s.text[end:])
			if arg == nil {
				continue
			}
			start, stop := end+arg[2], end+arg[3]
			if !strings.HasPrefix(s.text[stop:], "://") {
				start = definition(s.text[start:stop])
				if start < 0 {
					continue
				}
			}
			a := uses[start]
			a.prefer(m, byCommand, 0, s.line(pos))
			uses[start] = a
		}
	}
	return uses, matchedPath
}

func (s *search) systems(p *Preview, choose map[string]string) {
	var signs []*match
	var rest *match
	addresses := addressRE.FindAllStringSubmatchIndex(s.text, -1)
	paths := append(variablePath.FindAllStringSubmatchIndex(s.text, -1), joinedPath.FindAllStringSubmatchIndex(s.text, -1)...)
	// A word in a URL is not a command or module name.
	inURL := make([]bool, len(s.text))
	for _, spans := range [][][]int{addresses, paths} {
		for _, v := range spans {
			for i := v[0]; i < v[1]; i++ {
				inURL[i] = true
			}
		}
	}
	words := commandRE.FindAllStringIndex(s.text, -1)
	words = slices.DeleteFunc(words, func(w []int) bool { return inURL[w[0]] })
	for _, key := range slices.Sorted(maps.Keys(s.Signs)) {
		for _, sign := range s.Signs[key] {
			m := &match{key: key, sign: sign, fields: map[string]string{}}
			maps.Copy(m.fields, sign.Set)
			for _, w := range words {
				x := strings.ToLower(s.text[w[0]:w[1]])
				if slices.ContainsFunc(sign.Words, func(pattern string) bool { return signWord(x, pattern) }) {
					m.commands = append(m.commands, w[0])
					m.lines = append(m.lines, s.line(w[0]))
				}
			}
			if sign.Rest {
				rest = m
				continue
			}
			signs = append(signs, m)
		}
	}
	uses, matchedPath := s.addressUses(signs, addresses, paths)
	var extra []*match
	for _, a := range addresses {
		scheme, host := strings.ToLower(s.text[a[2]:a[3]]), strings.ToLower(s.text[a[4]:a[5]])
		best := uses[a[0]]
		for _, m := range signs {
			for _, v := range m.sign.Addresses {
				v = strings.ToLower(v)
				switch {
				case v == host:
					best.prefer(m, byHost, len(v), 0)
				case strings.HasPrefix(v, "*.") && strings.HasSuffix(host, v[1:]):
					best.prefer(m, bySuffix, len(v), 0)
				case v == scheme:
					best.prefer(m, byScheme, len(v), 0)
				}
			}
		}
		if a[6] >= 0 {
			best.path(signs, s.text[a[6]:a[7]], 0)
		}
		found := best.owner
		if best.line != 0 {
			found.lines = append(found.lines, best.line)
		}
		s.markHost(span{a[4], a[5]})
		if found == nil {
			for _, x := range extra {
				if x.host == host {
					found = x
					break
				}
			}
			if found == nil {
				found = &match{host: host}
				for _, c := range s.Connections {
					if at(c, host) {
						found.key = c.Connector
						found.sign.Is = c.Name
						break
					}
				}
				if found.key == "" && rest != nil && (scheme == "http://" || scheme == "https://") {
					found.key = rest.key
					found.sign = rest.sign
				}
				if found.sign.Is == "" {
					found.sign.Is = "Unknown system"
				}
				extra = append(extra, found)
			}
		}
		found.host = host
		found.lines = append(found.lines, s.line(a[0]))
	}
	if rest != nil && len(addresses) == 0 && len(rest.lines) > 0 && !matchedPath {
		signs = append(signs, rest)
	}
	s.connectionFields(signs)
	for _, m := range append(signs, extra...) {
		if len(m.lines) == 0 {
			continue
		}
		slices.Sort(m.lines)
		sys := System{Key: m.key, Is: m.sign.Is, State: "not connected", Lines: slices.Compact(m.lines)}
		index := strconv.Itoa(len(p.Systems))
		if m.sign.Given {
			sys.State = "given"
		} else {
			var exact []Choice
			label, _, _ := strings.Cut(m.host, ".")
			for _, c := range s.Connections {
				choice := Choice{c.ID, c.Name}
				if strings.EqualFold(c.Name, label) {
					sys.Suggest = c.Name
				}
				if c.Connector == m.key && at(c, m.host) {
					exact = append(exact, choice)
				}
				if c.Connector == m.key || m.sign.Rest || m.key == "" {
					sys.Choices = append(sys.Choices, choice)
				}
			}
			var selected Choice
			if len(exact) == 1 {
				selected = exact[0]
			} else if !m.sign.Rest && m.key != "" {
				if len(sys.Choices) == 1 {
					selected = sys.Choices[0]
				} else if len(sys.Choices) > 1 {
					sys.State = "choose"
				}
			}
			for _, c := range sys.Choices {
				if c.ID == choose[index] {
					selected = c
				}
			}
			if selected.ID != "" {
				sys.Connection, sys.Name, sys.State = selected.ID, selected.Name, "connected"
			}
		}
		p.Systems = append(p.Systems, sys)
		if len(m.fields) > 0 {
			p.Settings[index] = m.fields
		}
	}
}

// A one-letter option is case sensitive. An option like -Server in a
// PowerShell script can have any case.
func (m *match) field(opt string) string {
	if f := m.sign.Options[opt]; f != "" || len(opt) <= 2 {
		return f
	}
	for key, f := range m.sign.Options {
		if strings.EqualFold(key, opt) {
			return f
		}
	}
	return ""
}

// Do not prefill a connection from conflicting settings in the same file.
func (m *match) suggest(field, x string) {
	if strings.HasPrefix(x, "$") || (strings.Contains(x, "://") && strings.ContainsAny(x, "@?#")) {
		return
	}
	if prev := m.fields[field]; prev != "" && prev != x {
		if m.ambiguous == nil {
			m.ambiguous = map[string]bool{}
		}
		m.ambiguous[field] = true
		delete(m.fields, field)
	}
	if !m.ambiguous[field] {
		m.fields[field] = x
	}
}

func (s *search) connectionFields(signs []*match) {
	for _, o := range s.options() {
		opt := s.text[o[2]:o[3]]
		v, _ := s.value(o[1])
		// Prefer the nearest preceding command. Some scripts build an argument
		// list first. In that case only a unique sign can supply the setting.
		var owner *match
		nearest, count := -1, 0
		for _, m := range signs {
			if len(m.lines) == 0 || m.field(opt) == "" {
				continue
			}
			count++
			i, _ := slices.BinarySearch(m.commands, o[2])
			if i > 0 && m.commands[i-1] > nearest {
				nearest = m.commands[i-1]
				owner = m
			}
			if nearest < 0 {
				if count == 1 {
					owner = m
				} else {
					owner = nil
				}
			}
			if slices.Contains(m.sign.SecretFields, m.field(opt)) {
				s.secret(v, "password")
			}
		}
		if owner == nil {
			if strings.EqualFold(opt, "-server") || strings.EqualFold(opt, "--host") {
				s.markHost(v)
			}
			continue
		}
		field := owner.field(opt)
		owner.lines = append(owner.lines, s.line(o[2]))
		for _, d := range s.resolve(v) {
			x := s.text[d.start:d.end]
			if x == "" {
				continue
			}
			if !slices.Contains(owner.sign.SecretFields, field) {
				switch field {
				case "host", "uri", "address", "base_url":
					s.markHost(d)
					owner.host = hostOf(x)
				case "user", "username", "bind_dn":
					s.mark(d.start, d.end, "login", true, true)
				case "base_dn":
					s.mark(d.start, d.end, "folder", true, false)
				}
			}
			owner.suggest(field, x)
		}
	}
}
