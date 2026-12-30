// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"cmp"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"

	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
)

// Kind says what a detail is.
type Kind string

const (
	KindPerson  Kind = "person" // a name or a login of somebody known here, or a word of the owner's own
	KindMail    Kind = "mail"
	KindNumber  Kind = "number" // a phone number, an account number or a personal code
	KindSecret  Kind = "secret"
	KindStandIn Kind = "stand-in" // what stands in the place of a detail that was taken out
	KindAddress Kind = "address"  // a web address, a server's name, or a network address
	KindFolder  Kind = "folder"   // a folder of a person or of a server
	KindID      Kind = "id"       // a number or a code that can be of one organisation only
)

// words says what a detail of the kind is.
func (k Kind) words() i18n.Msg {
	switch k {
	case KindPerson:
		return i18n.F("a name or a word of yours")
	case KindMail:
		return i18n.F("an email address")
	case KindNumber:
		return i18n.F("a phone, account or personal number")
	case KindSecret:
		return i18n.F("what looks like a password or a key")
	case KindStandIn:
		return i18n.F("the place of a detail that was taken out")
	case KindAddress:
		return i18n.F("an address or a server's name")
	case KindFolder:
		return i18n.F("a folder on a computer")
	}
	return i18n.F("a number or a code that may be yours alone")
}

// Detail is something in a text that must not leave the computer, or, with Look, something only a
// person can tell about.
type Detail struct {
	Kind       Kind
	Text       string
	Look       bool
	start, end int
}

// as is how a text is read when details are looked for in it.
type as int

const (
	asWords  as = iota // what people read
	asValue            // a fixed value of an action or a task
	asPath             // the names of fields with dots between them, or a request's path
	asCode             // an expression, whose fixed texts and numbers are looked at one by one
	asNumber           // a number
)

// Finder finds details: the names it is given, and what shows by itself, such as email addresses,
// numbers, servers, folders and secrets.
type Finder struct {
	// known finds the people this computer knows and its owner's own words.
	known *copies.Scanner
	// hosts are the servers the integration itself names, and words the words it uses: one of
	// them that is also somebody's login says nothing about that person.
	hosts, words map[string]bool
	// watched are names that are ordinary words as often as not, such as a system's.
	watched []*regexp.Regexp
}

// Watch has the finder mark names for a person to look at. A name the integrations use is left out.
func (f *Finder) Watch(names ...string) {
	for _, n := range names {
		n = strings.TrimSpace(n)
		if utf8.RuneCountInString(n) < 3 || f.words[strings.ToLower(n)] {
			continue
		}
		f.watched = append(f.watched, regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(`+regexp.QuoteMeta(n)+`)(?:$|[^\p{L}\p{N}])`))
	}
}

// NewFinder finds the details that show by themselves, the words, and those of own, such as the
// servers of the connections here, that the integrations with the files modules do not name.
func NewFinder(words []copies.Word, own []string, modules ...[]byte) *Finder {
	f := &Finder{hosts: map[string]bool{}, words: map[string]bool{}}
	for _, w := range codeWords {
		f.words[w] = true
	}
	for _, raw := range modules {
		f.knownIntegration(raw)
	}
	words = slices.Clone(words)
	for _, o := range own {
		if o != "" && !f.allowed(o) {
			words = append(words, copies.Word{Text: o, Person: len(words) + 1, Kind: "name", Own: true})
		}
	}
	f.known = copies.NewScanner(words)
	return f
}

var (
	schemeRE = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s'"<>()\[\]{}|\\^` + "`" + `]+`)
	hostRE   = regexp.MustCompile(`(?i)(?:[\p{L}0-9](?:[\p{L}0-9_-]*[\p{L}0-9])?\.)+[\p{L}](?:[\p{L}0-9-]*[\p{L}0-9])?`)
	ip4RE    = regexp.MustCompile(`[0-9]{1,3}(?:\.[0-9]{1,3}){3}`)
	ip6RE    = regexp.MustCompile(`(?i)[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}`)
	macRE    = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?:[:-][0-9a-f]{2}){5}\b`)
	folderRE = regexp.MustCompile(`(?i)(?:^|[^\w/.])(/(?:home|Users)/[\w.-]+)|\b([a-z]:\\Users\\[\w.-]+)|(\\\\[\w.-]+\\[\w.$-]+)`)
	idRE     = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b|\b[0-9]{5,}\b`)
	markRE   = regexp.MustCompile(`\[(?:email|phone|name|group|id|value|text|address|secret|folder)(?: \d+)?(?: part \d+)?\]`)
	dayRE    = regexp.MustCompile(`^\([0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	// fieldRE is a field as forms and queries name it, with a character before and after it:
	// users[0][name], or [value]= where the name before it is worked out.
	fieldRE = regexp.MustCompile(`^(?:[\]\w]\[[a-z]+\]|.?\[[a-z]+\][=&\[])`)
	yearRE  = regexp.MustCompile(`^(?:19|20)[0-9]{2}/[0-9]{1,6}$`)
	digitRE = regexp.MustCompile(`[0-9]`)
	wordRE  = regexp.MustCompile(`[\p{L}\p{M}0-9]+`)
)

// privateEndings end the names servers have inside a network.
var privateEndings = []string{".local", ".localdomain", ".lan", ".internal", ".intranet", ".corp", ".home", ".home.arpa", ".private"}

// fieldEndings are endings of the web that are also names of fields and kinds of files: a text
// such as user.name or notes.md is an address only when a person says so.
var fieldEndings = map[string]bool{"id": true, "name": true, "email": true, "is": true, "in": true, "to": true, "at": true,
	"by": true, "so": true, "me": true, "my": true, "no": true, "it": true, "us": true, "link": true, "links": true, "city": true,
	"zone": true, "date": true, "info": true, "post": true, "parts": true, "tax": true, "fund": true, "group": true, "media": true,
	"md": true, "zip": true, "mov": true, "sh": true, "py": true, "pl": true, "rs": true, "ps": true, "cc": true, "domains": true,
	"address": true, "phone": true, "mobi": true, "call": true, "contact": true, "company": true, "department": true, "report": true,
	"site": true, "data": true, "status": true, "type": true, "number": true, "items": true, "properties": true, "attributes": true,
	"author": true, "comment": true, "country": true, "events": true, "events_url": true, "host": true, "schedule": true,
	"services": true, "team": true, "tickets": true, "total": true, "version": true, "video": true, "work": true, "codes": true,
	"map": true, "case": true, "space": true, "support": true, "active": true, "page": true, "next": true, "read": true, "open": true, "new": true, "run": true}

// find is every detail in s, in order.
func (f *Finder) find(s string, how as) []Detail {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []Detail
	add := func(kind Kind, start, end int, look bool) {
		out = append(out, Detail{Kind: kind, Text: s[start:end], Look: look, start: start, end: end})
	}
	for _, d := range markRE.FindAllStringIndex(s, -1) {
		if how != asWords && fieldRE.MatchString(s[max(d[0]-1, 0):d[1]]+s[d[1]:min(d[1]+1, len(s))]) {
			continue
		}
		// Alone in a value, [id] can also be what the system wants: a list of fields with one in it.
		add(KindStandIn, d[0], d[1], how != asWords && strings.Trim(s, "'\"") == s[d[0]:d[1]])
	}
	if i := strings.Index(s, copies.LeftOut); i >= 0 {
		add(KindStandIn, i, i+len(copies.LeftOut), false)
	}
	for _, d := range masking.SecretSpans(s) {
		add(KindSecret, d[0], d[1], false)
	}
	f.known.Places(s, func(start, end int, kind string) {
		text := s[start:end]
		switch kind {
		case "mail":
			if at := strings.LastIndex(text, "@"); !exampleHost(text[at+1:]) && !strings.EqualFold(text[at+1:], "odata.bind") {
				add(KindMail, start, end, false)
			}
		case "number":
			switch {
			case how == asCode || dayRE.MatchString(text):
			case how == asNumber:
				if masking.ValidCNP(text) {
					add(KindNumber, start, end, false)
				}
			case strings.Count(text, "(") != strings.Count(text, ")") || yearRE.MatchString(text):
				// Two numbers with a bracket between them, or the number of a document.
				long := !yearRE.MatchString(text) && slices.ContainsFunc(strings.FieldsFunc(text, func(r rune) bool { return r == '(' || r == ')' }), func(part string) bool {
					return len(digitRE.FindAllString(part, -1)) >= 9
				})
				add(KindNumber, start, end, !long)
			case strings.Contains(strings.Join(digitRE.FindAllString(text, -1), ""), "00000"):
				add(KindNumber, start, end, true) // most likely an example, such as +40 700 000 001
			case strings.IndexFunc(text, func(r rune) bool { return r < '0' || r > '9' }) >= 0:
				add(KindNumber, start, end, false)
			default:
				// Digits alone are a phone number, a personal code, or the number of anything.
				phone := text[0] == '0' && len(text) >= 9
				add(KindNumber, start, end, !phone && !masking.ValidCNP(text))
			}
		default:
			one := wordRE.FindString(text) == text
			add(KindPerson, start, end, one && f.words[strings.ToLower(text)])
		}
	})
	for _, re := range f.watched {
		for _, d := range re.FindAllStringSubmatchIndex(s, -1) {
			add(KindPerson, d[2], d[3], true)
		}
	}
	for _, d := range schemeRE.FindAllStringIndex(s, -1) {
		at := strings.TrimRight(s[d[0]:d[1]], ".,;:")
		if strings.HasSuffix(at, "//") || strings.HasSuffix(at, ":/") {
			continue // only how an address starts, as in "it starts with https://."
		}
		if u, err := url.Parse(at); err != nil || u.User != nil || !f.allowed(u.Hostname()) && !f.names(u) {
			add(KindAddress, d[0], d[1], false)
		}
	}
	f.networks(s, func(start, end int) { add(KindAddress, start, end, false) })
	if how == asWords || how == asValue {
		f.servers(s, func(start, end int, look bool) { add(KindAddress, start, end, look) })
		for _, m := range folderRE.FindAllStringSubmatchIndex(s, -1) {
			for g := 2; g < len(m); g += 2 {
				if m[g] >= 0 {
					add(KindFolder, m[g], m[g+1], false)
				}
			}
		}
	}
	if how == asValue || how == asNumber {
		for _, d := range idRE.FindAllStringIndex(s, -1) {
			add(KindID, d[0], d[1], true)
		}
	}
	return joined(s, out)
}

// networkSchemes start the addresses of servers.
var networkSchemes = []string{"http", "https", "ws", "wss", "ftp", "ftps", "sftp", "ssh", "smb", "ldap", "ldaps", "file", "smtp", "imap", "rdp"}

// names says u is no server's address but the name of a thing of the integration, such as
// gid://shop/Order/1.
func (f *Finder) names(u *url.URL) bool {
	host := strings.ToLower(u.Host)
	return !slices.Contains(networkSchemes, strings.ToLower(u.Scheme)) && f.words[strings.ToLower(u.Scheme)] && !strings.ContainsAny(host, ".:") && f.words[host]
}

// networks marks the network addresses and the addresses of network cards in s.
func (f *Finder) networks(s string, mark func(start, end int)) {
	alone := func(d []int, more string) bool {
		return (d[0] == 0 || !strings.ContainsAny(s[d[0]-1:d[0]], more)) && (d[1] == len(s) || !strings.ContainsAny(s[d[1]:d[1]+1], more))
	}
	for _, d := range ip4RE.FindAllStringIndex(s, -1) {
		if ip, err := netip.ParseAddr(s[d[0]:d[1]]); err == nil && alone(d, "0123456789") && !exampleIP(ip) {
			mark(d[0], d[1])
		}
	}
	for _, d := range ip6RE.FindAllStringIndex(s, -1) {
		if ip, err := netip.ParseAddr(s[d[0]:d[1]]); err == nil && alone(d, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_:") && !exampleIP(ip) {
			mark(d[0], d[1])
		}
	}
	for _, d := range macRE.FindAllStringIndex(s, -1) {
		mark(d[0], d[1])
	}
}

// servers marks the names of servers in s. look says it can also be something else.
func (f *Finder) servers(s string, mark func(start, end int, look bool)) {
	for _, d := range hostRE.FindAllStringIndex(s, -1) {
		if d[0] > 1 && s[d[0]-1] == '@' && s[d[0]-2] > ' ' && !strings.ContainsRune("'\"(,;", rune(s[d[0]-2])) {
			continue // an email address, which is found as one
		}
		host := strings.ToLower(s[d[0]:d[1]])
		if f.allowed(host) || d[0] > 0 && s[d[0]-1] == '@' && strings.HasPrefix(host, "odata.") {
			continue
		}
		if slices.ContainsFunc(privateEndings, func(end string) bool { return strings.HasSuffix(host, end) }) {
			mark(d[0], d[1], false)
			continue
		}
		suffix, icann := publicsuffix.PublicSuffix(host)
		if suffix == host || !icann && !strings.Contains(suffix, ".") {
			continue // no such ending
		}
		last := host[strings.LastIndex(host, ".")+1:]
		// No server's name has a _ in it.
		mark(d[0], d[1], strings.Contains(host, "_") || fieldEndings[last] && !strings.HasPrefix(host, "www."))
	}
}

// allowed says host is nobody's, or one the integration itself names.
func (f *Finder) allowed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if exampleHost(host) || f.hosts[host] {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return exampleIP(ip)
	}
	return false
}

// exampleHost says the name is one kept for examples (RFC 2606, RFC 6761).
func exampleHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range []string{"example.org", "example.com", "example.net", "example", "invalid", "test", "localhost"} {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

var exampleNets = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("2001:db8::/32")}

// exampleIP says the address is one kept for examples (RFC 5737, RFC 3849), or nobody's.
func exampleIP(ip netip.Addr) bool {
	return ip.IsLoopback() || ip.IsUnspecified() || ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}) ||
		slices.ContainsFunc(exampleNets, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// joined is list in order, with the details that overlap as one: it must go when one of them must.
func joined(s string, list []Detail) []Detail {
	slices.SortStableFunc(list, func(a, b Detail) int { return cmp.Or(a.start-b.start, b.end-a.end) })
	var out []Detail
	for _, d := range list {
		n := len(out)
		if n == 0 || d.start >= out[n-1].end {
			out = append(out, d)
			continue
		}
		last := &out[n-1]
		if last.Look && !d.Look {
			last.Look, last.Kind = false, d.Kind
		}
		last.end = max(last.end, d.end)
		last.Text = s[last.start:last.end]
	}
	return out
}

// Clean is s with a mark in the place of each detail that must go.
func (f *Finder) Clean(s string) string {
	var b strings.Builder
	last := 0
	for _, d := range f.find(s, asValue) {
		if d.Kind == KindStandIn || d.Look {
			continue
		}
		b.WriteString(s[last:d.start])
		b.WriteString(map[Kind]string{KindPerson: "[name]", KindMail: "[email]", KindNumber: "[phone]", KindSecret: "[secret]",
			KindAddress: "[address]", KindFolder: "[folder]", KindID: "[id]"}[d.Kind])
		last = d.end
	}
	return b.String() + s[last:]
}

// knownIntegration has f take the servers and the words of the module's own file for the
// integration's.
func (f *Finder) knownIntegration(raw []byte) {
	tree, err := parseTree(raw)
	if err != nil {
		return
	}
	tree.walk(nil, func(_ []string, n *node) {
		for _, s := range append(slices.Clone(n.keys), n.text) {
			for _, h := range hostRE.FindAllString(s, -1) {
				f.hosts[strings.ToLower(h)] = true
			}
			for _, w := range wordRE.FindAllString(s, -1) {
				f.words[strings.ToLower(w)] = true
			}
		}
	})
}

// codeWords are words of the expressions, whatever the integration.
var codeWords = []string{"input", "conn", "item", "index", "page", "resp", "body", "status", "headers", "call", "before", "out",
	"get", "seg", "text", "number", "map", "filter", "exists", "all", "has", "size", "int", "double", "string", "bool", "true",
	"false", "null", "contains", "matches", "sort", "flatten", "first", "last", "join", "split", "replace", "lower", "upper",
	"title", "description", "type", "object", "array", "integer", "properties", "required", "path", "name", "method"}
