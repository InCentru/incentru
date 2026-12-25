// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/publicsuffix"
)

// DNSResolver answers the DNS questions the website checks ask.
type DNSResolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
	LookupCNAME(ctx context.Context, host string) (string, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupNS(ctx context.Context, name string) ([]*net.NS, error)
	// LookupCAA returns the CAA records that apply to name (RFC 8659), climbing to its parent
	// domains until a set is found, as "flags tag value".
	LookupCAA(ctx context.Context, name string) ([]string, error)
}

// systemResolver asks the machine's own resolver, the one every connection's host name goes
// through, and sends CAA questions straight to the domain's name server through the connector's
// dialer, which keeps to the egress rules.
type systemResolver struct {
	*net.Resolver
	dial func(ctx context.Context, network, address string) (net.Conn, error)
}

func (w Website) resolver() DNSResolver {
	if w.Resolver != nil {
		return w.Resolver
	}
	return systemResolver{Resolver: net.DefaultResolver, dial: w.dialer()}
}

func (r systemResolver) LookupCAA(ctx context.Context, name string) ([]string, error) {
	name = strings.TrimSuffix(name, ".")
	for n := name; strings.Contains(n, "."); n = n[strings.Index(n, ".")+1:] {
		server, err := r.nameserver(ctx, n)
		if err != nil {
			return nil, err
		}
		recs, err := caaQuery(ctx, r.dial, server, n)
		if err != nil {
			return nil, err
		}
		if len(recs) > 0 {
			return recs, nil
		}
	}
	return nil, nil
}

// nameserver is an address of the first name server of name's zone, found by climbing to its
// parent domains.
func (r systemResolver) nameserver(ctx context.Context, name string) (string, error) {
	for n := name; strings.Contains(n, "."); n = n[strings.Index(n, ".")+1:] {
		ns, err := r.LookupNS(ctx, n)
		if err != nil || len(ns) == 0 {
			continue
		}
		for _, s := range ns {
			addrs, err := r.LookupHost(ctx, strings.TrimSuffix(s.Host, "."))
			if err == nil && len(addrs) > 0 {
				return net.JoinHostPort(addrs[0], "53"), nil
			}
		}
	}
	return "", fmt.Errorf("no name server answers for %s", name)
}

// caaQuery asks server for name's CAA records over UDP, and again over TCP when the answer does
// not fit.
func caaQuery(ctx context.Context, dial func(ctx context.Context, network, address string) (net.Conn, error), server, name string) ([]string, error) {
	q, err := dnsmessage.NewName(strings.TrimSuffix(name, ".") + ".")
	if err != nil {
		return nil, err
	}
	id := uint16(rand.Uint32())
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, RecursionDesired: true})
	b.EnableCompression()
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: q, Type: dnsmessage.Type(257), Class: dnsmessage.ClassINET})
	msg, err := b.Finish()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	answer, err := dnsExchange(ctx, dial, "udp", server, msg)
	if err != nil {
		return nil, err
	}
	var p dnsmessage.Parser
	h, err := p.Start(answer)
	if err != nil {
		return nil, err
	}
	if h.Truncated {
		if answer, err = dnsExchange(ctx, dial, "tcp", server, msg); err != nil {
			return nil, err
		}
		if h, err = p.Start(answer); err != nil {
			return nil, err
		}
	}
	if h.ID != id {
		return nil, errors.New("the name server answered another question")
	}
	if h.RCode != dnsmessage.RCodeSuccess && h.RCode != dnsmessage.RCodeNameError {
		return nil, fmt.Errorf("the name server refused the question (%s)", h.RCode)
	}
	if err := p.SkipAllQuestions(); err != nil {
		return nil, err
	}
	var out []string
	for {
		rh, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil {
			return nil, err
		}
		if rh.Type != dnsmessage.Type(257) {
			_ = p.SkipAnswer()
			continue
		}
		r, err := p.UnknownResource()
		if err != nil {
			return nil, err
		}
		if s, ok := parseCAA(r.Data); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// parseCAA reads a CAA record's data: a flags byte, a tag length, the tag and the value.
func parseCAA(d []byte) (string, bool) {
	if len(d) < 2 || len(d) < 2+int(d[1]) {
		return "", false
	}
	tag := string(d[2 : 2+int(d[1])])
	return fmt.Sprintf("%d %s %q", d[0], tag, string(d[2+int(d[1]):])), true
}

func dnsExchange(ctx context.Context, dial func(ctx context.Context, network, address string) (net.Conn, error), network, server string, msg []byte) ([]byte, error) {
	c, err := dial(ctx, network, server)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	if network == "udp" {
		if _, err := c.Write(msg); err != nil {
			return nil, err
		}
		buf := make([]byte, 4096)
		n, err := c.Read(buf)
		if err != nil {
			return nil, err
		}
		return buf[:n], nil
	}
	framed := binary.BigEndian.AppendUint16(nil, uint16(len(msg)))
	if _, err := c.Write(append(framed, msg...)); err != nil {
		return nil, err
	}
	var size [2]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return nil, err
	}
	buf := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err = io.ReadFull(c, buf)
	return buf, err
}

type dnsRecord struct {
	Type  string `json:"type"`
	Name  string `json:"host"`
	Value string `json:"value"`
}

func (r dnsRecord) key() string { return r.Type + " " + r.Name + " " + r.Value }

type dnsChanges struct {
	Added   []dnsRecord `json:"added"`
	Removed []dnsRecord `json:"removed"`
}

// Registrable is the domain a person registers for host, such as example.org for
// shop.example.org; empty for an IP address or a name with no public suffix.
func Registrable(host string) string {
	if net.ParseIP(host) != nil {
		return ""
	}
	d, err := publicsuffix.EffectiveTLDPlusOne(strings.TrimSuffix(strings.ToLower(host), "."))
	if err != nil {
		return ""
	}
	return d
}

// lookupFailed tells whether a DNS question failed, as opposed to finding no records.
func lookupFailed(err error) bool {
	var de *net.DNSError
	return err != nil && !(errors.As(err, &de) && de.IsNotFound)
}

// records reads the DNS records of the site's host (A, AAAA, CNAME) and of its domain (MX, TXT,
// NS, CAA). A question that fails is left out and its record types are listed in unread.
func (w Website) records(ctx context.Context, s site) (recs []dnsRecord, unread []string) {
	r := w.resolver()
	host := strings.ToLower(s.host())
	if net.ParseIP(host) != nil {
		return nil, nil
	}
	addrs, err := r.LookupHost(ctx, host)
	for _, a := range addrs {
		t := "AAAA"
		if ip := net.ParseIP(a); ip != nil && ip.To4() != nil {
			t = "A"
		}
		recs = append(recs, dnsRecord{t, host, a})
	}
	if lookupFailed(err) {
		unread = append(unread, "A", "AAAA")
	}
	c, err := r.LookupCNAME(ctx, host)
	if c = strings.TrimSuffix(c, "."); err == nil && c != "" && !strings.EqualFold(c, host) {
		recs = append(recs, dnsRecord{"CNAME", host, c})
	}
	if lookupFailed(err) {
		unread = append(unread, "CNAME")
	}
	domain := Registrable(host)
	if domain == "" {
		domain = host
	}
	mx, err := r.LookupMX(ctx, domain)
	for _, m := range mx {
		recs = append(recs, dnsRecord{"MX", domain, fmt.Sprintf("%d %s", m.Pref, strings.TrimSuffix(m.Host, "."))})
	}
	if lookupFailed(err) {
		unread = append(unread, "MX")
	}
	txt, err := r.LookupTXT(ctx, domain)
	for _, t := range txt {
		recs = append(recs, dnsRecord{"TXT", domain, t})
	}
	if lookupFailed(err) {
		unread = append(unread, "TXT")
	}
	ns, err := r.LookupNS(ctx, domain)
	for _, n := range ns {
		recs = append(recs, dnsRecord{"NS", domain, strings.TrimSuffix(n.Host, ".")})
	}
	if lookupFailed(err) {
		unread = append(unread, "NS")
	}
	caa, err := r.LookupCAA(ctx, host)
	for _, c := range caa {
		recs = append(recs, dnsRecord{"CAA", host, c})
	}
	if lookupFailed(err) {
		unread = append(unread, "CAA")
	}
	slices.SortFunc(recs, func(a, b dnsRecord) int { return strings.Compare(a.key(), b.key()) })
	recs = slices.Compact(recs)
	return recs, unread
}

// keepUnread adds to cur the remembered records of the types that could not be read this time, so
// a question that fails once is not taken for records that were removed.
func keepUnread(old, cur []dnsRecord, unread []string) []dnsRecord {
	if len(unread) == 0 {
		return cur
	}
	out := slices.Clone(cur)
	for _, r := range old {
		if slices.Contains(unread, r.Type) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b dnsRecord) int { return strings.Compare(a.key(), b.key()) })
	return slices.Compact(out)
}

func diffRecords(old, cur []dnsRecord) dnsChanges {
	in := func(list []dnsRecord, r dnsRecord) bool { return slices.Contains(list, r) }
	ch := dnsChanges{Added: []dnsRecord{}, Removed: []dnsRecord{}}
	for _, r := range cur {
		if !in(old, r) {
			ch.Added = append(ch.Added, r)
		}
	}
	for _, r := range old {
		if !in(cur, r) {
			ch.Removed = append(ch.Removed, r)
		}
	}
	return ch
}

type siteDNS struct {
	Address string      `json:"address"`
	Records []dnsRecord `json:"records"`
	Changes *dnsChanges `json:"changes,omitempty"`
	Unread  []string    `json:"could_not_read,omitempty"`
	Says    []string    `json:"says"`
}

func (w Website) siteDNS(ctx context.Context, s site) siteDNS {
	recs, unread := w.records(ctx, s)
	if recs == nil {
		recs = []dnsRecord{}
	}
	d := siteDNS{Address: s.Name, Records: recs, Unread: unread}
	if net.ParseIP(s.host()) != nil {
		d.Says = []string{s.Name + " is an IP address, so it has no DNS records"}
		return d
	}
	mem := w.recall(s.Name)
	n := plural(len(recs), "DNS record", "DNS records")
	if mem.DNSSeen {
		ch := diffRecords(mem.DNS, keepUnread(mem.DNS, recs, unread))
		d.Changes = &ch
		if len(ch.Added)+len(ch.Removed) == 0 {
			d.Says = []string{fmt.Sprintf("%s has %s; none changed since the last check", s.host(), n)}
		} else {
			d.Says = []string{fmt.Sprintf("%s has %s; %d added and %d removed since the last check",
				s.host(), n, len(ch.Added), len(ch.Removed))}
		}
	} else {
		d.Says = []string{fmt.Sprintf("%s has %s", s.host(), n)}
	}
	if len(unread) > 0 {
		d.Says = append(d.Says, fmt.Sprintf("The %s records of %s could not be read", strings.Join(unread, ", "), s.host()))
	}
	return d
}

func (w Website) dnsAction(ctx context.Context, ss []site) map[string]any {
	var rows []siteDNS
	var all []dnsRecord
	var says []string
	for _, s := range ss {
		d := w.siteDNS(ctx, s)
		rows = append(rows, d)
		all = append(all, d.Records...)
		says = append(says, d.Says...)
	}
	slices.SortFunc(all, func(a, b dnsRecord) int { return strings.Compare(a.key(), b.key()) })
	all = slices.Compact(all)
	if all == nil {
		all = []dnsRecord{}
	}
	return map[string]any{"sites": plain(rows), "records": plain(all), "says": plain(says)}
}
