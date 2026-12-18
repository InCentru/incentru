// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"io"
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

const testKey = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGHIJKLMNOPQRST"

func testResponder(a Announcement, linked bool) *responder {
	return &responder{
		a:      a,
		log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		addrs:  func(int) []netip.Addr { return []netip.Addr{netip.MustParseAddr("192.168.1.20")} },
		onLink: func(netip.Addr, int) bool { return linked },
	}
}

func query(t *testing.T, name string, typ dnsmessage.Type, class dnsmessage.Class) []byte {
	t.Helper()
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: 77},
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name), Type: typ, Class: class}}}
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReplyRoundTrip(t *testing.T) {
	for _, name := range []string{"Example Org server", "Serverul de la birou ăîșț", "a=b name"} {
		a := Announcement{Name: name, Key: testKey, Port: 7438}
		r := testResponder(a, true)
		src := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 30), Port: 50000}
		out, dst, _ := r.reply(query(t, Service, dnsmessage.TypePTR, dnsmessage.ClassINET), src, 2)
		if out == nil || dst.String() != src.String() {
			t.Fatalf("%q: reply %v to %v, want one to the sender", name, out, dst)
		}
		got := parseReply(out)
		if len(got) != 1 || got[0].name != name || got[0].key != testKey || got[0].port != 7438 {
			t.Fatalf("%q: parsed %+v", name, got)
		}
		var p dnsmessage.Parser
		h, _ := p.Start(out)
		if h.ID != 77 {
			t.Errorf("legacy reply ID %d, want the query's", h.ID)
		}
	}
}

func TestReplyMatchesNamesWithoutCase(t *testing.T) {
	r := testResponder(Announcement{Name: "s", Key: testKey, Port: 7438}, true)
	src := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 30), Port: 50000}
	if out, _, _ := r.reply(query(t, "_InCentru._TCP.Local.", dnsmessage.TypePTR, dnsmessage.ClassINET), src, 0); len(parseReply(out)) != 1 {
		t.Error("no answer to a query in other case")
	}
	if out, _, _ := r.reply(query(t, "INCENTRU-ABCDEFGHIJ._incentru._tcp.local.", dnsmessage.TypeSRV, dnsmessage.ClassINET), src, 0); out == nil {
		t.Error("no answer to an SRV query for the instance")
	}
	if out, _, _ := r.reply(query(t, "_other._tcp.local.", dnsmessage.TypePTR, dnsmessage.ClassINET), src, 0); out != nil {
		t.Error("answered a query for another service")
	}
	if out, _, _ := r.reply(query(t, Service, dnsmessage.TypeA, dnsmessage.ClassINET), src, 0); out != nil {
		t.Error("answered an A query for the service name")
	}
}

func TestNoUnicastReplyOffLink(t *testing.T) {
	r := testResponder(Announcement{Name: "s", Key: testKey, Port: 7438}, false)
	src := &net.UDPAddr{IP: net.IPv4(203, 0, 113, 5), Port: 50000}
	if out, _, _ := r.reply(query(t, Service, dnsmessage.TypePTR, dnsmessage.ClassINET), src, 2); out != nil {
		t.Error("sent a unicast reply to a sender on no local network")
	}
	// A multicast query from port 5353 is answered to the group, which stays on the link.
	src.Port = mdnsPort
	if out, dst, _ := r.reply(query(t, Service, dnsmessage.TypePTR, dnsmessage.ClassINET), src, 2); out == nil || dst != group {
		t.Errorf("multicast query: reply to %v", dst)
	}
}

func TestServeOverLoopback(t *testing.T) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	r := testResponder(Announcement{Name: "Example Org", Key: testKey, Port: 9000}, false)
	go r.serve(ipv4.NewPacketConn(c))
	defer c.Close()

	b, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	q, err := browseQuery()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.WriteTo(q, c.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	_ = b.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	got := collect(b)
	want := Found{Name: "Example Org", Key: testKey, Address: "127.0.0.1:9000"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("found %+v, want %+v", got, want)
	}
}

func TestInstanceLabel(t *testing.T) {
	if got := instanceLabel(testKey); got != "incentru-abcdefghij" {
		t.Errorf("label %q", got)
	}
}
