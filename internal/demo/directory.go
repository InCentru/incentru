// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"bufio"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"
)

// Directory is a small LDAP directory held in memory: enough of LDAPv3 for the ldap connector
// (simple bind, search with any filter, add, modify, delete, rename and the password modify
// operation), with no TLS and no schema checks. It is for the demo only.
type Directory struct {
	// BindDN and Password are the administrator the connection binds as.
	BindDN, Password string
	// Log is told about each operation, with the values the directory received.
	Log func(format string, a ...any)

	mu      sync.Mutex
	entries []*entry // in insertion order, so results are stable
}

type attribute struct {
	name   string
	values []string
}

type entry struct {
	dn    string
	attrs []attribute
}

func (e *entry) get(name string) *attribute {
	for i := range e.attrs {
		if strings.EqualFold(e.attrs[i].name, name) {
			return &e.attrs[i]
		}
	}
	return nil
}

func (e *entry) set(name string, values []string) {
	if a := e.get(name); a != nil {
		if len(values) == 0 {
			e.attrs = slices.DeleteFunc(e.attrs, func(x attribute) bool { return strings.EqualFold(x.name, name) })
			return
		}
		a.values = values
		return
	}
	if len(values) > 0 {
		e.attrs = append(e.attrs, attribute{name, values})
	}
}

func (e *entry) clone() *entry {
	c := &entry{dn: e.dn}
	for _, a := range e.attrs {
		c.attrs = append(c.attrs, attribute{a.name, slices.Clone(a.values)})
	}
	return c
}

// normDN is a DN in the form two DNs are compared in: lower case, no spaces around separators.
func normDN(dn string) string { return strings.Join(normRDNs(dn), ",") }

func normRDNs(dn string) []string {
	parsed, err := ldap.ParseDN(dn)
	if err != nil {
		return []string{strings.ToLower(strings.TrimSpace(dn))}
	}
	var rdns []string
	for _, r := range parsed.RDNs {
		var parts []string
		for _, a := range r.Attributes {
			parts = append(parts, strings.ToLower(a.Type)+"="+strings.ToLower(ldap.EscapeDN(a.Value)))
		}
		rdns = append(rdns, strings.Join(parts, "+"))
	}
	return rdns
}

func parentDN(dn string) string {
	rdns := normRDNs(dn)
	return strings.Join(rdns[min(1, len(rdns)):], ",")
}

// Add puts an entry in the directory, for seeding it. attrs alternates names and values; a name
// given more than once gets several values.
func (d *Directory) Add(dn string, attrs ...string) {
	e := &entry{dn: dn}
	for i := 0; i+1 < len(attrs); i += 2 {
		if a := e.get(attrs[i]); a != nil {
			a.values = append(a.values, attrs[i+1])
		} else {
			e.attrs = append(e.attrs, attribute{attrs[i], []string{attrs[i+1]}})
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entries = append(d.entries, e)
}

func (d *Directory) find(dn string) int {
	n := normDN(dn)
	return slices.IndexFunc(d.entries, func(e *entry) bool { return normDN(e.dn) == n })
}

func (d *Directory) log(format string, a ...any) {
	if d.Log != nil {
		d.Log(format, a...)
	}
}

// Serve answers LDAP on l until ctx ends or l is closed.
func (d *Directory) Serve(ctx context.Context, l net.Listener) error {
	go func() { <-ctx.Done(); l.Close() }()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go d.serveConn(ctx, conn)
	}
}

func (d *Directory) serveConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	in := bufio.NewReader(conn)
	bound := false
	for {
		packet, err := ber.ReadPacket(in)
		if err != nil {
			return
		}
		if len(packet.Children) < 2 {
			return
		}
		id, _ := packet.Children[0].Value.(int64)
		op := packet.Children[1]
		var replies []*ber.Packet
		switch op.Tag {
		case ldap.ApplicationBindRequest:
			code, msg := d.bind(op)
			bound = code == ldap.LDAPResultSuccess
			replies = append(replies, result(ldap.ApplicationBindResponse, code, msg))
		case ldap.ApplicationUnbindRequest:
			return
		case ldap.ApplicationSearchRequest:
			replies = d.search(op, bound)
		case ldap.ApplicationModifyRequest:
			replies = append(replies, d.write(bound, ldap.ApplicationModifyResponse, func() (uint16, string) { return d.modify(op) }))
		case ldap.ApplicationAddRequest:
			replies = append(replies, d.write(bound, ldap.ApplicationAddResponse, func() (uint16, string) { return d.add(op) }))
		case ldap.ApplicationDelRequest:
			replies = append(replies, d.write(bound, ldap.ApplicationDelResponse, func() (uint16, string) { return d.del(op) }))
		case ldap.ApplicationModifyDNRequest:
			replies = append(replies, d.write(bound, ldap.ApplicationModifyDNResponse, func() (uint16, string) { return d.rename(op) }))
		case ldap.ApplicationExtendedRequest:
			replies = append(replies, d.write(bound, ldap.ApplicationExtendedResponse, func() (uint16, string) { return d.extended(op) }))
		case ldap.ApplicationAbandonRequest:
			continue
		default:
			replies = append(replies, result(ldap.ApplicationExtendedResponse, ldap.LDAPResultProtocolError, "unsupported operation"))
		}
		for _, r := range replies {
			msg := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "LDAP message")
			msg.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, "id"))
			msg.AppendChild(r)
			if _, err := conn.Write(msg.Bytes()); err != nil {
				return
			}
		}
	}
}

// result is an LDAPResult under the application tag of the response.
func result(tag ber.Tag, code uint16, msg string) *ber.Packet {
	p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "response")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, int64(code), "code"))
	p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "matched DN"))
	p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, msg, "message"))
	return p
}

func (d *Directory) write(bound bool, tag ber.Tag, f func() (uint16, string)) *ber.Packet {
	if !bound {
		return result(tag, ldap.LDAPResultInsufficientAccessRights, "bind first")
	}
	d.mu.Lock()
	code, msg := f()
	d.mu.Unlock()
	return result(tag, code, msg)
}

func text(p *ber.Packet) string {
	if p == nil {
		return ""
	}
	if s, ok := p.Value.(string); ok {
		return s
	}
	return p.Data.String()
}

func child(p *ber.Packet, i int) *ber.Packet {
	if p == nil || i >= len(p.Children) {
		return nil
	}
	return p.Children[i]
}

// bind accepts the administrator, or an entry whose userPassword matches.
func (d *Directory) bind(op *ber.Packet) (uint16, string) {
	dn, auth := text(child(op, 1)), child(op, 2)
	if auth == nil || auth.ClassType != ber.ClassContext || auth.Tag != 0 {
		return ldap.LDAPResultAuthMethodNotSupported, "simple bind only"
	}
	password := text(auth)
	if password == "" {
		return ldap.LDAPResultUnwillingToPerform, "give a password"
	}
	if normDN(dn) == normDN(d.BindDN) && subtle.ConstantTimeCompare([]byte(password), []byte(d.Password)) == 1 {
		return ldap.LDAPResultSuccess, ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if i := d.find(dn); i >= 0 {
		if a := d.entries[i].get("userPassword"); a != nil && slices.Contains(a.values, password) {
			return ldap.LDAPResultSuccess, ""
		}
	}
	return ldap.LDAPResultInvalidCredentials, "invalid credentials"
}

var rootDSE = &entry{dn: "", attrs: []attribute{
	{"objectClass", []string{"top"}},
	{"namingContexts", []string{BaseDN}},
	{"supportedLDAPVersion", []string{"3"}},
	{"supportedExtension", []string{"1.3.6.1.4.1.4203.1.11.1"}},
}}

func (d *Directory) search(op *ber.Packet, bound bool) []*ber.Packet {
	base := text(child(op, 0))
	scope, _ := child(op, 1).Value.(int64)
	limit, _ := child(op, 3).Value.(int64)
	namesOnly, _ := child(op, 5).Value.(bool)
	filter := child(op, 6)
	var wanted []string
	for _, a := range child(op, 7).Children {
		wanted = append(wanted, text(a))
	}
	done := func(code uint16, msg string) *ber.Packet { return result(ldap.ApplicationSearchResultDone, code, msg) }

	if base == "" && scope == ldap.ScopeBaseObject {
		if !matches(rootDSE, filter) {
			return []*ber.Packet{done(ldap.LDAPResultSuccess, "")}
		}
		return []*ber.Packet{entryPacket(rootDSE, wanted, namesOnly), done(ldap.LDAPResultSuccess, "")}
	}
	if !bound {
		return []*ber.Packet{done(ldap.LDAPResultInsufficientAccessRights, "bind first")}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	b := normDN(base)
	if d.find(base) < 0 {
		return []*ber.Packet{done(ldap.LDAPResultNoSuchObject, "no such entry: "+base)}
	}
	// memberOf follows from the groups, so it is worked out for each search and never stored.
	groupsByMember := make(map[string][]string)
	for _, group := range d.entries {
		if members := group.get("member"); members != nil {
			for _, dn := range members.values {
				member := normDN(dn)
				groupsByMember[member] = append(groupsByMember[member], group.dn)
			}
		}
	}
	var out []*ber.Packet
	for _, e := range d.entries {
		n := normDN(e.dn)
		in := false
		switch scope {
		case ldap.ScopeBaseObject:
			in = n == b
		case ldap.ScopeSingleLevel:
			in = parentDN(e.dn) == b
		default:
			in = n == b || strings.HasSuffix(n, ","+b)
		}
		if !in {
			continue
		}
		e = e.clone()
		e.set("memberOf", groupsByMember[n])
		if !matches(e, filter) {
			continue
		}
		if limit > 0 && int64(len(out)) >= limit {
			d.log("directory: search %s under %s: more than %d entries", filterText(filter), base, limit)
			return append(out, done(ldap.LDAPResultSizeLimitExceeded, ""))
		}
		out = append(out, entryPacket(e, wanted, namesOnly))
	}
	d.log("directory: search %s under %s: %d entries", filterText(filter), base, len(out))
	return append(out, done(ldap.LDAPResultSuccess, ""))
}

// keptByDirectory are the attributes the directory writes itself. As in OpenLDAP, they are returned
// only when asked for by name or with "+".
var keptByDirectory = []string{"pwdChangedTime", "authTimestamp", "memberOf"}

// entryPacket is a SearchResultEntry with the attributes asked for: all user attributes for none
// or "*", none for "1.1". namesOnly leaves their values out. userPassword is never returned.
func entryPacket(e *entry, wanted []string, namesOnly bool) *ber.Packet {
	all := len(wanted) == 0 || slices.Contains(wanted, "*")
	p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationSearchResultEntry, nil, "entry")
	p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, e.dn, "dn"))
	attrs := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "attributes")
	for _, a := range e.attrs {
		if strings.EqualFold(a.name, "userPassword") {
			continue
		}
		named := slices.ContainsFunc(wanted, func(w string) bool { return w == "+" || strings.EqualFold(w, a.name) })
		if all && !named && slices.Contains(keptByDirectory, a.name) {
			continue
		}
		if !all && !slices.ContainsFunc(wanted, func(w string) bool { return strings.EqualFold(w, a.name) }) {
			continue
		}
		pa := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "attribute")
		pa.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, a.name, "type"))
		vals := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "values")
		for _, v := range a.values {
			if namesOnly {
				break
			}
			vals.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, v, "value"))
		}
		pa.AppendChild(vals)
		attrs.AppendChild(pa)
	}
	p.AppendChild(attrs)
	return p
}

// matches evaluates an LDAP filter on e. Values compare without regard to case; DN-valued
// attributes compare as DNs.
func matches(e *entry, f *ber.Packet) bool {
	if f == nil {
		return true
	}
	values := func(name string) []string {
		if strings.EqualFold(name, "dn") || strings.EqualFold(name, "distinguishedName") || strings.EqualFold(name, "entryDN") {
			return []string{e.dn}
		}
		if a := e.get(name); a != nil {
			return a.values
		}
		return nil
	}
	equal := func(v, want string) bool {
		return strings.EqualFold(v, want) || (strings.Contains(want, "=") && normDN(v) == normDN(want))
	}
	switch f.Tag {
	case ldap.FilterAnd:
		for _, c := range f.Children {
			if !matches(e, c) {
				return false
			}
		}
		return true
	case ldap.FilterOr:
		for _, c := range f.Children {
			if matches(e, c) {
				return true
			}
		}
		return false
	case ldap.FilterNot:
		return !matches(e, child(f, 0))
	case ldap.FilterPresent:
		if strings.EqualFold(text(f), "objectClass") {
			return true
		}
		return len(values(text(f))) > 0
	case ldap.FilterEqualityMatch, ldap.FilterApproxMatch:
		want := text(child(f, 1))
		return slices.ContainsFunc(values(text(child(f, 0))), func(v string) bool { return equal(v, want) })
	case ldap.FilterGreaterOrEqual, ldap.FilterLessOrEqual:
		want := strings.ToLower(text(child(f, 1)))
		return slices.ContainsFunc(values(text(child(f, 0))), func(v string) bool {
			c := strings.Compare(strings.ToLower(v), want)
			return c == 0 || (c > 0) == (f.Tag == ldap.FilterGreaterOrEqual)
		})
	case ldap.FilterSubstrings:
		return slices.ContainsFunc(values(text(child(f, 0))), func(v string) bool {
			v = strings.ToLower(v)
			for _, s := range child(f, 1).Children {
				part := strings.ToLower(text(s))
				switch s.Tag {
				case ldap.FilterSubstringsInitial:
					if !strings.HasPrefix(v, part) {
						return false
					}
					v = v[len(part):]
				case ldap.FilterSubstringsFinal:
					if !strings.HasSuffix(v, part) {
						return false
					}
					v = v[:len(v)-len(part)]
				default:
					i := strings.Index(v, part)
					if i < 0 {
						return false
					}
					v = v[i+len(part):]
				}
			}
			return true
		})
	}
	return false // extensible matches are not supported
}

func (d *Directory) add(op *ber.Packet) (uint16, string) {
	dn := text(child(op, 0))
	if d.find(dn) >= 0 {
		return ldap.LDAPResultEntryAlreadyExists, "the entry exists already"
	}
	if d.find(parentDN(dn)) < 0 {
		return ldap.LDAPResultNoSuchObject, "the parent entry does not exist"
	}
	e := &entry{dn: dn}
	var shown []string
	for _, a := range child(op, 1).Children {
		name := text(child(a, 0))
		var vals []string
		for _, v := range child(a, 1).Children {
			vals = append(vals, text(v))
		}
		e.set(name, vals)
		if !strings.EqualFold(name, "userPassword") && !strings.EqualFold(name, "objectClass") {
			shown = append(shown, name+"="+strings.Join(vals, "|"))
		}
	}
	// The entry's own name is one of its values, given or not.
	if parsed, err := ldap.ParseDN(dn); err == nil && len(parsed.RDNs) > 0 {
		for _, a := range parsed.RDNs[0].Attributes {
			if e.get(a.Type) == nil {
				e.set(a.Type, []string{a.Value})
			}
		}
	}
	if e.get("userPassword") != nil {
		e.set("pwdChangedTime", []string{ldapTime(time.Now())})
	}
	d.entries = append(d.entries, e)
	d.log("directory: added %s (%s)", dn, strings.Join(shown, ", "))
	return ldap.LDAPResultSuccess, ""
}

func (d *Directory) modify(op *ber.Packet) (uint16, string) {
	dn := text(child(op, 0))
	i := d.find(dn)
	if i < 0 {
		return ldap.LDAPResultNoSuchObject, "no such entry: " + dn
	}
	e := d.entries[i].clone()
	var shown []string
	for _, change := range child(op, 1).Children {
		kind, _ := child(change, 0).Value.(int64)
		mod := child(change, 1)
		name := text(child(mod, 0))
		var vals []string
		for _, v := range child(mod, 1).Children {
			vals = append(vals, text(v))
		}
		var current []string
		if a := e.get(name); a != nil {
			current = slices.Clone(a.values)
		}
		shownVals := strings.Join(vals, "|")
		if strings.EqualFold(name, "userPassword") {
			shownVals = "(a new password)"
		}
		if strings.EqualFold(name, "userPassword") && slices.ContainsFunc(vals, tooShort) {
			return ldap.LDAPResultConstraintViolation, "Password fails quality checking policy"
		}
		if strings.EqualFold(name, "pwdReset") {
			return ldap.LDAPResultUndefinedAttributeType, "pwdReset: attribute type undefined"
		}
		switch kind {
		case 0: // add
			for _, v := range vals {
				if !slices.Contains(current, v) {
					current = append(current, v)
				}
			}
			shown = append(shown, "add "+name+" "+shownVals)
		case 1: // delete
			if len(vals) == 0 {
				current = nil
			} else {
				current = slices.DeleteFunc(current, func(v string) bool { return slices.Contains(vals, v) })
			}
			shown = append(shown, "remove "+name+" "+shownVals)
		case 2: // replace
			current = vals
			shown = append(shown, "set "+name+" to "+shownVals)
		default:
			return ldap.LDAPResultUnwillingToPerform, "unsupported modification"
		}
		e.set(name, current)
	}
	d.entries[i] = e
	d.log("directory: changed %s: %s", dn, strings.Join(shown, "; "))
	return ldap.LDAPResultSuccess, ""
}

func (d *Directory) del(op *ber.Packet) (uint16, string) {
	dn := text(op)
	i := d.find(dn)
	if i < 0 {
		return ldap.LDAPResultNoSuchObject, "no such entry: " + dn
	}
	n := normDN(dn)
	if slices.ContainsFunc(d.entries, func(e *entry) bool { return parentDN(e.dn) == n }) {
		return ldap.LDAPResultNotAllowedOnNonLeaf, "the entry has entries under it"
	}
	d.entries = slices.Delete(d.entries, i, i+1)
	d.log("directory: deleted %s", dn)
	return ldap.LDAPResultSuccess, ""
}

func (d *Directory) rename(op *ber.Packet) (uint16, string) {
	dn, newRDN := text(child(op, 0)), text(child(op, 1))
	deleteOld, _ := child(op, 2).Value.(bool)
	i := d.find(dn)
	if i < 0 {
		return ldap.LDAPResultNoSuchObject, "no such entry: " + dn
	}
	parent := d.entries[i].dn
	if _, p, ok := strings.Cut(parent, ","); ok {
		parent = p
	}
	if sup := child(op, 3); sup != nil {
		parent = text(sup)
	}
	newDN := newRDN + "," + parent
	if at := d.find(newDN); at >= 0 && at != i {
		return ldap.LDAPResultEntryAlreadyExists, "an entry has that name already"
	}
	e := d.entries[i].clone()
	name, value, _ := strings.Cut(newRDN, "=")
	if deleteOld {
		if oldName, oldValue, ok := strings.Cut(strings.SplitN(e.dn, ",", 2)[0], "="); ok {
			if a := e.get(oldName); a != nil {
				e.set(oldName, slices.DeleteFunc(slices.Clone(a.values), func(v string) bool { return strings.EqualFold(v, oldValue) }))
			}
		}
	}
	if a := e.get(name); a == nil || !slices.Contains(a.values, value) {
		var vals []string
		if a != nil {
			vals = slices.Clone(a.values)
		}
		e.set(name, append(vals, value))
	}
	below, was := ","+normDN(e.dn), len(normRDNs(e.dn))
	e.dn = newDN
	d.entries[i] = e
	for j, x := range d.entries {
		if j != i && strings.HasSuffix(normDN(x.dn), below) {
			rdns := strings.Split(x.dn, ",")
			x = x.clone()
			x.dn = strings.Join(rdns[:len(rdns)-was], ",") + "," + newDN
			d.entries[j] = x
		}
	}
	d.log("directory: moved %s to %s", dn, newDN)
	return ldap.LDAPResultSuccess, ""
}

// tooShort says the directory refuses the password: it takes no password under 8 characters.
func tooShort(password string) bool { return len(password) < 8 }

// extended handles the password modify operation (RFC 3062), which sets userPassword.
func (d *Directory) extended(op *ber.Packet) (uint16, string) {
	if text(child(op, 0)) != "1.3.6.1.4.1.4203.1.11.1" {
		return ldap.LDAPResultProtocolError, "unsupported extended operation"
	}
	value := child(op, 1)
	if value == nil {
		return ldap.LDAPResultUnwillingToPerform, "give the user and the new password"
	}
	req, err := ber.DecodePacketErr(value.Data.Bytes())
	if err != nil {
		return ldap.LDAPResultProtocolError, "the request cannot be read"
	}
	var user, password string
	for _, c := range req.Children {
		switch c.Tag {
		case 0:
			user = c.Data.String()
		case 2:
			password = c.Data.String()
		}
	}
	i := d.find(user)
	if i < 0 || password == "" {
		return ldap.LDAPResultUnwillingToPerform, "give an existing user and a new password"
	}
	if tooShort(password) {
		return ldap.LDAPResultConstraintViolation, "Password fails quality checking policy"
	}
	e := d.entries[i].clone()
	e.set("userPassword", []string{password})
	d.entries[i] = e
	d.log("directory: set a new password for %s", user)
	return ldap.LDAPResultSuccess, ""
}

// ListenAndServe listens on address and serves until ctx ends; it returns the address it listens
// on once it does, and reports a serving error on errs.
func (d *Directory) ListenAndServe(ctx context.Context, address string, errs chan<- error) (string, error) {
	l, err := net.Listen("tcp", address)
	if err != nil {
		return "", fmt.Errorf("the demo directory cannot listen on %s: %w", address, err)
	}
	go func() {
		if err := d.Serve(ctx, l); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF) {
			errs <- err
		}
	}()
	return l.Addr().String(), nil
}

func filterText(f *ber.Packet) string {
	s, err := ldap.DecompileFilter(f)
	if err != nil {
		return "(a filter)"
	}
	return s
}
