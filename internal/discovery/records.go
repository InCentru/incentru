// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	// ttl is how long, in seconds, others may keep the records of a multicast reply.
	ttl = 120
	// legacyTTL is the longest a legacy unicast reply's records may be kept (RFC 6762 6.7).
	legacyTTL = 10
	// cacheFlush, on the class of a record in a multicast reply, tells others that the record
	// replaces any they hold under that name (RFC 6762 10.2).
	cacheFlush = 0x8000
	// unicastResponse, on the class of a question, asks for a unicast reply (RFC 6762 5.4).
	unicastResponse = 0x8000
	// maxName is the most bytes of the server's name put in the TXT record.
	maxName = 200
)

// instanceLabel is the DNS label of the server's instance and host names: the start of its
// key fingerprint, which differs from server to server, so no two servers share a name.
func instanceLabel(key string) string {
	var b strings.Builder
	b.WriteString("incentru-")
	n := 0
	for _, r := range strings.ToLower(key) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if n++; n == 10 {
				break
			}
		}
	}
	return b.String()
}

func instanceName(key string) string { return instanceLabel(key) + "." + Service }
func hostName(key string) string     { return instanceLabel(key) + ".local." }

// txt is the TXT record of an announcement.
func txt(a Announcement) []string {
	name := a.Name
	for len(name) > maxName {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return []string{"v=1", "name=" + name, "key=" + a.Key}
}

// parseTXT reads the name and key out of a TXT record.
func parseTXT(strs []string) (name, key string) {
	for _, s := range strs {
		k, v, _ := strings.Cut(s, "=")
		switch strings.ToLower(k) {
		case "name":
			name = v
		case "key":
			key = v
		}
	}
	return name, key
}

func sameName(n dnsmessage.Name, s string) bool { return strings.EqualFold(n.String(), s) }

// answers are the records that answer questions for announcement a, whose host has the
// addresses addrs: the records asked for, and the related ones a browser needs next.
func answers(questions []dnsmessage.Question, a Announcement, addrs []netip4, recordTTL uint32, flush bool) (ans, extra []dnsmessage.Resource) {
	instance := dnsmessage.MustNewName(instanceName(a.Key))
	host := dnsmessage.MustNewName(hostName(a.Key))
	unique := dnsmessage.ClassINET
	if flush {
		unique |= cacheFlush
	}
	head := func(n dnsmessage.Name, t dnsmessage.Type, c dnsmessage.Class) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: n, Type: t, Class: c, TTL: recordTTL}
	}
	ptr := dnsmessage.Resource{Header: head(dnsmessage.MustNewName(Service), dnsmessage.TypePTR, dnsmessage.ClassINET),
		Body: &dnsmessage.PTRResource{PTR: instance}}
	srv := dnsmessage.Resource{Header: head(instance, dnsmessage.TypeSRV, unique),
		Body: &dnsmessage.SRVResource{Port: uint16(a.Port), Target: host}}
	text := dnsmessage.Resource{Header: head(instance, dnsmessage.TypeTXT, unique),
		Body: &dnsmessage.TXTResource{TXT: txt(a)}}
	var hostAddrs []dnsmessage.Resource
	for _, ip := range addrs {
		hostAddrs = append(hostAddrs, dnsmessage.Resource{Header: head(host, dnsmessage.TypeA, unique),
			Body: &dnsmessage.AResource{A: ip}})
	}

	var ansSet, extraSet [4]bool // ptr, srv, txt, A
	for _, q := range questions {
		if c := q.Class &^ unicastResponse; c != dnsmessage.ClassINET && c != dnsmessage.ClassANY {
			continue
		}
		is := func(t dnsmessage.Type) bool { return q.Type == t || q.Type == dnsmessage.TypeALL }
		switch {
		case sameName(q.Name, Service) && is(dnsmessage.TypePTR):
			ansSet[0] = true
			extraSet[1], extraSet[2], extraSet[3] = true, true, true
		case sameName(q.Name, servicesName) && is(dnsmessage.TypePTR):
			ans = append(ans, dnsmessage.Resource{Header: head(q.Name, dnsmessage.TypePTR, dnsmessage.ClassINET),
				Body: &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName(Service)}})
		case sameName(q.Name, instance.String()):
			if is(dnsmessage.TypeSRV) {
				ansSet[1] = true
				extraSet[3] = true
			}
			if is(dnsmessage.TypeTXT) {
				ansSet[2] = true
			}
		case sameName(q.Name, host.String()) && is(dnsmessage.TypeA):
			ansSet[3] = true
		}
	}
	add := func(set [4]bool) (out []dnsmessage.Resource) {
		if set[0] {
			out = append(out, ptr)
		}
		if set[1] {
			out = append(out, srv)
		}
		if set[2] {
			out = append(out, text)
		}
		if set[3] {
			out = append(out, hostAddrs...)
		}
		return out
	}
	for i := range extraSet {
		extraSet[i] = extraSet[i] && !ansSet[i]
	}
	return append(ans, add(ansSet)...), add(extraSet)
}

// netip4 is an IPv4 address as an A record holds it.
type netip4 = [4]byte

// parseReply reads the servers a reply describes: each instance of the service with both its
// SRV and its TXT record. Port 0 or a missing name or key leaves an instance out.
func parseReply(msg []byte) []announced {
	var p dnsmessage.Parser
	h, err := p.Start(msg)
	if err != nil || !h.Response {
		return nil
	}
	if err := p.SkipAllQuestions(); err != nil {
		return nil
	}
	ports := map[string]int{}
	texts := map[string][]string{}
	var order []string
	read := func(next func() (dnsmessage.ResourceHeader, error)) bool {
		for {
			rh, err := next()
			if err == dnsmessage.ErrSectionDone {
				return true
			}
			if err != nil {
				return false
			}
			name := strings.ToLower(rh.Name.String())
			if !strings.HasSuffix(name, "."+Service) || rh.TTL == 0 {
				if _, err := p.UnknownResource(); err != nil {
					return false
				}
				continue
			}
			switch rh.Type {
			case dnsmessage.TypeSRV:
				r, err := p.SRVResource()
				if err != nil {
					return false
				}
				ports[name] = int(r.Port)
			case dnsmessage.TypeTXT:
				r, err := p.TXTResource()
				if err != nil {
					return false
				}
				texts[name] = r.TXT
			default:
				if _, err := p.UnknownResource(); err != nil {
					return false
				}
				continue
			}
			if !slices.Contains(order, name) {
				order = append(order, name)
			}
		}
	}
	if !read(p.AnswerHeader) || !read(p.AuthorityHeader) || !read(p.AdditionalHeader) {
		return nil
	}
	var out []announced
	for _, n := range order {
		name, key := parseTXT(texts[n])
		if ports[n] == 0 || name == "" || key == "" {
			continue
		}
		out = append(out, announced{name: name, key: key, port: ports[n]})
	}
	return out
}

// announced is one server as a reply describes it.
type announced struct {
	name, key string
	port      int
}
