// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

// packetConn is the part of *ipv4.PacketConn the responder uses.
type packetConn interface {
	ReadFrom(b []byte) (int, *ipv4.ControlMessage, net.Addr, error)
	WriteTo(b []byte, cm *ipv4.ControlMessage, dst net.Addr) (int, error)
}

// responder answers the queries for one announcement.
type responder struct {
	a   Announcement
	log *slog.Logger
	// addrs are the addresses to give for the interface with the given index; 0 means the
	// interface is not known.
	addrs func(ifIndex int) []netip.Addr
	// onLink reports whether src is on a network of the interface with the given index.
	onLink func(src netip.Addr, ifIndex int) bool
}

// Announce answers the multicast DNS queries for a on every local network interface until ctx
// is done, then tells the network the server is gone. It returns at once with an error when it
// cannot listen on the multicast DNS port.
func Announce(ctx context.Context, a Announcement, log *slog.Logger) error {
	c, err := net.ListenMulticastUDP("udp4", nil, group)
	if err != nil {
		return err
	}
	pc := ipv4.NewPacketConn(c)
	_ = pc.SetMulticastTTL(255)
	_ = pc.SetMulticastLoopback(true)
	// Control messages give the interface a query came in on. Some systems lack them; the
	// responder then treats every local network as the one.
	_ = pc.SetControlMessage(ipv4.FlagInterface|ipv4.FlagDst, true)
	join := func() {
		for _, ifi := range multicastInterfaces() {
			_ = pc.JoinGroup(&ifi, group) // fails harmlessly when already joined
		}
	}
	join()

	done := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Minute) // networks come and go: join the new ones
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				goodbye(pc, a)
				c.Close()
				close(done)
				return
			case <-t.C:
				join()
			}
		}
	}()
	r := &responder{a: a, log: log, addrs: interfaceAddrs(a), onLink: interfaceOnLink}
	r.serve(pc)
	<-done
	return nil
}

// goodbye tells every network that a's records are gone (RFC 6762 10.1).
func goodbye(pc *ipv4.PacketConn, a Announcement) {
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{Response: true, Authoritative: true},
		Answers: []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(Service), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET},
			Body:   &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName(instanceName(a.Key))},
		}},
	}
	b, err := msg.Pack()
	if err != nil {
		return
	}
	for _, ifi := range multicastInterfaces() {
		if pc.SetMulticastInterface(&ifi) == nil {
			_, _ = pc.WriteTo(b, nil, group)
		}
	}
}

// serve answers queries on conn until reading from it fails, as when it is closed.
func (r *responder) serve(conn packetConn) {
	buf := make([]byte, 9000)
	for {
		n, cm, from, err := conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return
			}
			continue // a packet too large for the buffer, and the like
		}
		src, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}
		ifIndex := 0
		if cm != nil {
			ifIndex = cm.IfIndex
		}
		out, dst, outCM := r.reply(buf[:n], src, ifIndex)
		if out != nil {
			_, _ = conn.WriteTo(out, outCM, dst)
		}
	}
}

// reply is the answer to the query msg that came from src on the interface ifIndex, where it
// goes, and the control message to send it with; a nil answer means none is sent.
func (r *responder) reply(msg []byte, src *net.UDPAddr, ifIndex int) ([]byte, net.Addr, *ipv4.ControlMessage) {
	var p dnsmessage.Parser
	h, err := p.Start(msg)
	if err != nil || h.Response || h.OpCode != 0 {
		return nil, nil, nil
	}
	qs, err := p.AllQuestions()
	if err != nil || len(qs) == 0 {
		return nil, nil, nil
	}
	srcIP, ok := netip.AddrFromSlice(src.IP)
	if !ok {
		return nil, nil, nil
	}
	srcIP = srcIP.Unmap()
	legacy := src.Port != mdnsPort
	qu := false
	for _, q := range qs {
		qu = qu || q.Class&unicastResponse != 0
	}
	unicast := legacy || qu
	// A unicast reply goes only to a sender on a network of this machine, so the server cannot
	// be used to send traffic to a forged address elsewhere (RFC 6762 11).
	if unicast && !srcIP.IsLoopback() && !r.onLink(srcIP, ifIndex) {
		return nil, nil, nil
	}
	var a4 []netip4
	for _, ip := range r.addrs(ifIndex) {
		if ip.Is4() {
			a4 = append(a4, ip.As4())
		}
	}
	recordTTL := uint32(ttl)
	if legacy {
		recordTTL = legacyTTL
	}
	ans, extra := answers(qs, r.a, a4, recordTTL, !unicast)
	if len(ans) == 0 {
		return nil, nil, nil
	}
	out := dnsmessage.Message{
		Header:      dnsmessage.Header{Response: true, Authoritative: true},
		Answers:     ans,
		Additionals: extra,
	}
	if legacy {
		// A legacy resolver matches the reply to its query by ID and question.
		out.Header.ID = h.ID
		out.Questions = qs
	}
	b, err := out.Pack()
	if err != nil {
		r.log.Debug("cannot build the discovery reply", "error", err)
		return nil, nil, nil
	}
	if unicast {
		return b, src, nil
	}
	var cm *ipv4.ControlMessage
	if ifIndex != 0 {
		cm = &ipv4.ControlMessage{IfIndex: ifIndex}
	}
	return b, group, cm
}

// interfaceAddrs gives a's address when it has one, or else the private addresses of the
// interface, or of every local network interface when the interface is not known.
func interfaceAddrs(a Announcement) func(int) []netip.Addr {
	return func(ifIndex int) []netip.Addr {
		if a.IP.IsValid() {
			return []netip.Addr{a.IP}
		}
		var addrs []net.Addr
		for _, ifi := range interfacesFor(ifIndex) {
			if as, err := ifi.Addrs(); err == nil {
				addrs = append(addrs, as...)
			}
		}
		return privateAddrs(addrs)
	}
}

// interfaceOnLink reports whether src is on a network of the interface, or of any local
// network interface when the interface is not known.
func interfaceOnLink(src netip.Addr, ifIndex int) bool {
	for _, ifi := range interfacesFor(ifIndex) {
		if as, err := ifi.Addrs(); err == nil && onLink(src, as) {
			return true
		}
	}
	return false
}

func interfacesFor(ifIndex int) []net.Interface {
	if ifIndex != 0 {
		if ifi, err := net.InterfaceByIndex(ifIndex); err == nil {
			return []net.Interface{*ifi}
		}
	}
	return LANInterfaces()
}
