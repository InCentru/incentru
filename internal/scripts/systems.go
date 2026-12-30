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
	hosts     []string
	commands  []int
	ambiguous map[string]bool
	fields    map[string]string
}

func (m *match) at(host string) {
	if host != "" && !slices.Contains(m.hosts, host) {
		m.hosts = append(m.hosts, host)
	}
}

// unclaimed is the system of an address that fits no sign: the one with a connection there, or any web API.
func (s *search) unclaimed(a *address, signs []*match, rest *match, extra *[]*match) *match {
	for _, x := range *extra {
		if slices.Contains(x.hosts, a.host) {
			return x
		}
	}
	found := &match{}
	for _, c := range s.Connections {
		if at(c, a.host) {
			for _, m := range signs {
				if m.key == c.Connector && len(m.lines) > 0 && !m.sign.Given {
					return m
				}
			}
			found.key = c.Connector
			found.sign.Is = c.Name
			break
		}
	}
	if found.key == "" && rest != nil && (a.scheme == "http://" || a.scheme == "https://") {
		found.key = rest.key
		found.sign = rest.sign
	}
	if found.sign.Is == "" {
		found.sign.Is = "Unknown system"
	}
	*extra = append(*extra, found)
	return found
}

func (s *search) systems(p *Preview, choose map[string]string) {
	var signs []*match
	var rest *match
	defs := s.powerShellDefinitions()
	literal, joined, names := s.addresses(defs.inPassword)
	// A word in a web address or a password is not a command or module name.
	inURL := make([]bool, len(s.text))
	for _, a := range slices.Concat(literal, joined) {
		for i := a.start; i < a.end; i++ {
			inURL[i] = true
		}
	}
	words := slices.DeleteFunc(commandRE.FindAllStringIndex(s.text, -1), func(w []int) bool { return inURL[w[0]] || defs.inPassword(w[0]) })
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
	s.claimed(signs, literal, joined, names)
	matchedPath := false
	for _, a := range joined {
		if a.owner != nil {
			matchedPath = true
			a.owner.lines = append(a.owner.lines, s.line(a.start))
			if len(a.bases) == 0 {
				a.owner.at(a.host)
			}
		}
	}
	var extra []*match
	for _, a := range literal {
		s.markHost(a.written)
		if len(a.owners) == 0 {
			a.owners = []*match{s.unclaimed(a, signs, rest, &extra)}
		}
		for _, m := range a.owners {
			m.at(a.host)
			m.lines = append(m.lines, s.line(a.start))
		}
	}
	if rest != nil && len(literal) == 0 && len(rest.lines) > 0 && !matchedPath {
		signs = append(signs, rest)
	}
	s.connectionFields(signs, defs)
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
			for _, c := range s.Connections {
				choice := Choice{c.ID, c.Name}
				if slices.ContainsFunc(m.hosts, func(h string) bool { label, _, _ := strings.Cut(h, "."); return strings.EqualFold(c.Name, label) }) {
					sys.Suggest = c.Name
				}
				if c.Connector == m.key && slices.ContainsFunc(m.hosts, func(h string) bool { return at(c, h) }) {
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

func (s *search) connectionFields(signs []*match, defs psDefinitions) {
	credentials := map[*match]credential{}
	for _, o := range s.options() {
		if defs.inPassword(o[2]) {
			continue
		}
		opt := s.text[o[2]:o[3]]
		v, _ := s.value(o[1])
		if s.lang == "PowerShell" && strings.EqualFold(opt, "-Credential") {
			owner := s.credentialOwner(signs, o[2])
			if owner == nil {
				continue
			}
			c := defs.credential(v)
			// A prompt or an unresolved pair also rules out a single suggestion.
			if prev, seen := credentials[owner]; seen && prev != c {
				c = credential{}
			}
			credentials[owner] = c
			continue
		}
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
				if defs.passwords[d] {
					continue
				}
				switch field {
				case "host", "uri", "address", "base_url":
					s.markHost(d)
					owner.at(hostOf(x))
				case "user", "username", "bind_dn":
					s.mark(d.start, d.end, "login", true, true)
				case "base_dn":
					s.mark(d.start, d.end, "folder", true, false)
				}
			}
			owner.suggest(field, x)
		}
	}

	for owner, c := range credentials {
		owner.suggestCredential(c)
	}
}
