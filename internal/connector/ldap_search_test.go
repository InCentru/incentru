// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bufio"
	"context"
	"fmt"
	"maps"
	"net"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"
)

// largeDirectory answers searches over a network connection as Active Directory does: at most
// 1,000 entries at once, a cookie that only holds on the connection it was given on, and at most
// 1,500 values of an attribute at once. When most is set, it gives only so many entries to one
// search, however many pages that takes, as OpenLDAP does. ad is whether it says that it is Active
// Directory.
type largeDirectory struct {
	most           int
	ad             bool
	people, groups []*ldap.Entry
	open, pages    atomic.Int32
}

func newLargeDirectory(people, members int) *largeDirectory {
	d := &largeDirectory{}
	dns := make([]string, people)
	for i := range dns {
		dns[i] = fmt.Sprintf("CN=Person %d,DC=example,DC=org", i)
		d.people = append(d.people, ldap.NewEntry(dns[i], map[string][]string{"cn": {fmt.Sprintf("Person %d", i)}, "userAccountControl": {"512"}}))
	}
	d.groups = []*ldap.Entry{ldap.NewEntry("CN=Everyone,DC=example,DC=org", map[string][]string{"objectClass": {"group"}, "cn": {"Everyone"}, "member": dns[:members]}),
		ldap.NewEntry("CN=Few,DC=example,DC=org", map[string][]string{"objectClass": {"group"}, "cn": {"Few"}, "member": dns[:2]})}
	return d
}

func (d *largeDirectory) dial(context.Context, string, string) (net.Conn, error) {
	here, there := net.Pipe()
	d.open.Add(1)
	go func() { defer d.open.Add(-1); d.serve(there) }()
	return here, nil
}

func (d *largeDirectory) serve(conn net.Conn) {
	defer conn.Close()
	in, cookies := bufio.NewReader(conn), map[string][]*ldap.Entry{}
	for {
		packet, err := ber.ReadPacket(in)
		if err != nil || len(packet.Children) < 2 {
			return
		}
		op := packet.Children[1]
		out := bufio.NewWriterSize(conn, 1<<16)
		send := func(p *ber.Packet, controls ...*ber.Packet) {
			m := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
			m.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, packet.Children[0].Value, ""))
			m.AppendChild(p)
			if len(controls) > 0 {
				c := ber.Encode(ber.ClassContext, ber.TypeConstructed, 0, nil, "")
				c.AppendChild(controls[0])
				m.AppendChild(c)
			}
			_, _ = out.Write(m.Bytes())
		}
		done := func(tag ber.Tag, code int64) *ber.Packet {
			p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "")
			p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, ""))
			for range 2 {
				p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
			}
			return p
		}
		switch op.Tag {
		case ldap.ApplicationBindRequest:
			send(done(ldap.ApplicationBindResponse, 0))
		case ldap.ApplicationSearchRequest:
			d.search(packet, cookies, send, done)
		case ldap.ApplicationExtendedRequest: // who am I
			send(done(ldap.ApplicationExtendedResponse, ldap.LDAPResultProtocolError))
		default:
			return
		}
		if out.Flush() != nil {
			return
		}
	}
}

func (d *largeDirectory) search(packet *ber.Packet, cookies map[string][]*ldap.Entry, send func(*ber.Packet, ...*ber.Packet), done func(ber.Tag, int64) *ber.Packet) {
	op := packet.Children[1]
	base, limit := op.Children[0].Data.String(), int(op.Children[3].Value.(int64))
	filter, _ := ldap.DecompileFilter(op.Children[6])
	var wanted []string
	for _, a := range op.Children[7].Children {
		wanted = append(wanted, a.Data.String())
	}
	if base == "" {
		root := map[string][]string{"defaultNamingContext": {"DC=example,DC=org"}}
		if d.ad {
			root["supportedCapabilities"] = []string{adCapability}
		}
		send(dirEntry(ldap.NewEntry("", root), wanted))
		send(done(ldap.ApplicationSearchResultDone, 0))
		return
	}
	var found []*ldap.Entry
	for _, e := range append(append([]*ldap.Entry{}, d.groups...), d.people...) {
		person := e.GetAttributeValue("userAccountControl") != ""
		if op.Children[1].Value.(int64) == ldap.ScopeBaseObject && e.DN == base || base == "DC=example,DC=org" && person == strings.Contains(filter, "person") {
			found = append(found, e)
		}
	}
	page, paged := 1000, false
	if len(packet.Children) > 2 {
		c, _ := ldap.DecodeControl(packet.Children[2].Children[0])
		if p, ok := c.(*ldap.ControlPaging); ok {
			page, paged = min(page, int(p.PagingSize)), true
			if len(p.Cookie) > 0 {
				if found, ok = cookies[string(p.Cookie)]; !ok {
					send(done(ldap.ApplicationSearchResultDone, ldap.LDAPResultUnwillingToPerform))
					return
				}
			}
			d.pages.Add(1)
		}
	}
	if limit > 0 {
		page = min(page, limit)
	}
	n, given := min(page, len(found)), 0
	if d.most > 0 {
		for _, e := range append(append([]*ldap.Entry{}, d.groups...), d.people...) {
			if person := e.GetAttributeValue("userAccountControl") != ""; person == strings.Contains(filter, "person") {
				given++
			}
		}
		given -= len(found) // in the pages before this one
		n = min(n, max(d.most-given, 0))
	}
	for _, e := range found[:n] {
		send(dirEntry(e, wanted))
	}
	switch {
	case d.most > 0 && given+n == d.most && n < len(found):
		send(done(ldap.ApplicationSearchResultDone, ldap.LDAPResultSizeLimitExceeded))
	case paged:
		c := ldap.NewControlPaging(0)
		if n < len(found) && page > 0 {
			key := strconv.Itoa(len(found) - n)
			cookies[key] = found[n:]
			c.SetCookie([]byte(key))
		}
		send(done(ldap.ApplicationSearchResultDone, 0), c.Encode())
	case n < len(found):
		send(done(ldap.ApplicationSearchResultDone, ldap.LDAPResultSizeLimitExceeded))
	default:
		send(done(ldap.ApplicationSearchResultDone, 0))
	}
}

func dirEntry(e *ldap.Entry, wanted []string) *ber.Packet {
	str := func(s string) *ber.Packet {
		return ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, s, "")
	}
	p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationSearchResultEntry, nil, "")
	p.AppendChild(str(e.DN))
	attrs := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
	add := func(name string, values []string) {
		a, set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, ""), ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "")
		for _, v := range values {
			set.AppendChild(str(v))
		}
		a.AppendChild(str(name))
		a.AppendChild(set)
		attrs.AppendChild(a)
	}
	for _, w := range wanted {
		name, at, ranged := strings.Cut(w, ";range=")
		values := e.GetAttributeValues(name)
		from, _ := strconv.Atoi(strings.TrimSuffix(at, "-*"))
		if len(values) <= from {
			continue
		}
		if !ranged && len(values) <= 1500 {
			add(name, values)
			continue
		}
		if !ranged {
			add(name, nil)
		}
		to, last := from+1500, strconv.Itoa(from+1499)
		if to >= len(values) {
			to, last = len(values), "*"
		}
		add(fmt.Sprintf("%s;range=%d-%s", name, from, last), values[from:to])
	}
	p.AppendChild(attrs)
	return p
}

var largeConn = map[string]any{"uri": "ldap://ldap.example.org", "directory_type": "active_directory",
	"bind_dn": "CN=reader,DC=example,DC=org", "bind_password": "pw"}

func (d *largeDirectory) read(t *testing.T, conn, in map[string]any) map[string]any {
	t.Helper()
	out, err := LDAP{Dial: d.dial}.search(context.Background(), conn, in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (d *largeDirectory) closed(t *testing.T) {
	t.Helper()
	for range 200 {
		if d.open.Load() == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%d connections are still open", d.open.Load())
}

// The connection names no place to search, so the search looks in the whole directory.
func TestSearchReadsALargeDirectoryInPages(t *testing.T) {
	d := newLargeDirectory(2300, 10)
	seen, page := map[string]bool{}, ""
	for n := 1; ; n++ {
		out := d.read(t, largeConn, map[string]any{"filter": "(objectClass=person)", "attributes": []any{"cn"}, "size_limit": 900, "page_size": 1000, "page": page})
		for _, e := range out["entries"].([]any) {
			seen[e.(map[string]any)["dn"].(string)] = true
		}
		next, more := out["next"].(string)
		if more != (out["more"] == true) || more != (n < 3) {
			t.Fatalf("page %d of %v entries: next %v, more %v", n, out["count"], more, out["more"])
		}
		if !more {
			break
		}
		page = next
	}
	if len(seen) != 2300 {
		t.Fatalf("read %d of 2300 people", len(seen))
	}
	d.closed(t)
}

func TestSearchStopsAtItsLimitAndSaysThereIsMore(t *testing.T) {
	d := newLargeDirectory(2300, 10)
	out := d.read(t, largeConn, map[string]any{"filter": "(objectClass=person)", "attributes": []any{"cn"}, "size_limit": 700})
	if out["count"] != 700 || out["more"] != true || out["next"] != nil {
		t.Fatalf("count %v, more %v, next %v", out["count"], out["more"], out["next"])
	}
	if n := d.pages.Load(); n != 2 {
		t.Fatalf("read %d pages of 500 for 700 entries", n)
	}
	d.closed(t)
	if out := d.read(t, largeConn, map[string]any{"filter": "(objectClass=group)", "attributes": []any{"cn"}}); out["count"] != 2 || out["more"] != false {
		t.Fatalf("count %v, more %v", out["count"], out["more"])
	}
}

func TestSearchGivesEveryMemberOfALargeGroup(t *testing.T) {
	d := newLargeDirectory(4000, 4000)
	in := map[string]any{"filter": "(objectClass=group)", "attributes": []any{"cn", "member"}}
	members := func(out map[string]any, i int) (int, any) {
		e := out["entries"].([]any)[i].(map[string]any)
		m, _ := e["attributes"].(map[string]any)["member"].([]any)
		return len(m), e["more_values"]
	}
	out := d.read(t, largeConn, in)
	if n, more := members(out, 0); n != 1500 || fmt.Sprint(more) != "[member]" {
		t.Fatalf("one answer: %d members, more values of %v", n, more)
	}
	if n, more := members(out, 1); n != 2 || more != nil {
		t.Fatalf("a small group: %d members, more values of %v", n, more)
	}
	in["page"] = ""
	if n, more := members(d.read(t, largeConn, in), 0); n != 4000 || more != nil {
		t.Fatalf("in pages: %d members, more values of %v", n, more)
	}
}

func TestSearchPageIsOnlyForItsConnection(t *testing.T) {
	d := newLargeDirectory(20, 1)
	in := map[string]any{"filter": "(objectClass=person)", "size_limit": 15, "page": ""}
	in["page"] = d.read(t, largeConn, in)["next"]
	other := map[string]any{"uri": "ldap://ldap.example.org", "bind_dn": "CN=other,DC=example,DC=org", "bind_password": "pw"}
	if _, err := (LDAP{Dial: d.dial}).search(context.Background(), other, in); err == nil {
		t.Fatal("another connection read the page")
	}
	if out := d.read(t, largeConn, in); out["count"] != 5 || out["next"] != nil {
		t.Fatalf("the last page: %v entries, next %v", out["count"], out["next"])
	}
	if _, err := (LDAP{Dial: d.dial}).search(context.Background(), largeConn, in); err == nil {
		t.Fatal("a page was read twice")
	}
	d.closed(t)
}

func TestIndexListsAllOfALargeDirectory(t *testing.T) {
	d := newLargeDirectory(6000, 5200)
	spec := Builtin().Module("ldap").Index
	for i, want := range []int{6000, 2} {
		n, members := 0, 0
		got, err := ListIndex(context.Background(), &spec.Kinds[i], largeConn, time.Time{}, func(ctx context.Context, action string, in map[string]any) (map[string]any, error) {
			return LDAP{Dial: d.dial}.search(ctx, largeConn, in)
		}, func(page []IndexRow) bool {
			for _, r := range page {
				if m, _ := r.Fields["members"].([]any); len(m) > members {
					members = len(m)
				}
			}
			n += len(page)
			return true
		})
		if err != nil || !got.Whole || got.Short || n != want || i == 1 && members != 5200 {
			t.Fatalf("%s: %d of %d, whole %v, at most %d members, %v", spec.Kinds[i].Label, n, want, got.Whole, members, err)
		}
	}
	d.closed(t)
}

func TestIndexSaysThatTheDirectoryGaveOnlyAPart(t *testing.T) {
	d := newLargeDirectory(1200, 2)
	d.most = 500
	n := 0
	got, err := ListIndex(context.Background(), &Builtin().Module("ldap").Index.Kinds[0], largeConn, time.Time{}, func(ctx context.Context, action string, in map[string]any) (map[string]any, error) {
		return LDAP{Dial: d.dial}.search(ctx, largeConn, in)
	}, func(page []IndexRow) bool { n += len(page); return true })
	if err != nil || got != (Listed{Short: true}) || n != 500 {
		t.Fatalf("%d people, %+v, %v", n, got, err)
	}
	d.closed(t)
}

func TestLDAPTestTellsTheTypeOfDirectory(t *testing.T) {
	for _, c := range []struct {
		ad     bool
		chosen string
		want   any
	}{
		{true, "", map[string]any{"directory_type": "active_directory"}},
		{true, "active_directory", nil},
		{true, "other", nil},
		{false, "", nil},
	} {
		d := newLargeDirectory(3, 1)
		d.ad = c.ad
		conn := maps.Clone(largeConn)
		conn["directory_type"] = c.chosen
		out, err := LDAP{Dial: d.dial}.Test(context.Background(), conn)
		if err != nil || !reflect.DeepEqual(out["settings"], c.want) {
			t.Errorf("Active Directory %v, chosen %q: settings %v, want %v (%v)", c.ad, c.chosen, out["settings"], c.want, err)
		}
		d.closed(t)
	}
}

// Nobody said that this is Active Directory: its people and groups are listed all the same.
func TestIndexListsADirectoryOfAnyType(t *testing.T) {
	spec := Builtin().Module("ldap").Index
	for i, class := range []string{"(objectClass=user)", "(objectClass=group)"} {
		_, err := ListIndex(context.Background(), &spec.Kinds[i], map[string]any{}, time.Time{}, func(_ context.Context, _ string, in map[string]any) (map[string]any, error) {
			if f, _ := in["filter"].(string); !strings.Contains(f, class) {
				t.Errorf("%s are looked for with %s", spec.Kinds[i].Label, f)
			} else if _, err := ldap.CompileFilter(f); err != nil {
				t.Error(err)
			}
			return map[string]any{}, nil
		}, func([]IndexRow) bool { return true })
		if err != nil {
			t.Error(err)
		}
	}
}

func TestLDAPTestCountsEveryone(t *testing.T) {
	d := newLargeDirectory(12005, 1)
	c, err := LDAP{Dial: d.dial}.open(context.Background(), largeConn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, counts, over, _ := ldapChecks(c, largeConn); counts["people"] != 12005 || counts["groups"] != 2 || len(over) != 0 {
		t.Fatalf("counts %v, stopped early: %v", counts, over)
	}
	if n, over, err := countEntries(c, "DC=example,DC=org", "(objectClass=person)", time.Now()); n != 1000 || !over || err != nil {
		t.Fatalf("out of time: %d, stopped early %v, %v", n, over, err)
	}
}

func TestLDAPBeforeIncludesEveryMemberOfALargeGroup(t *testing.T) {
	d := newLargeDirectory(4000, 4000)
	c, err := (LDAP{Dial: d.dial}).open(t.Context(), largeConn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	before, ok := readBefore(c, d.groups[0].DN, []string{"member"})
	if !ok || len(before["member"].([]any)) != 4000 {
		t.Fatal("incomplete membership before the change")
	}
}
