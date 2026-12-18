// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"

	"github.com/InCentru/incentru/internal/pairing"
)

// maxFound is the most servers one search lists.
const maxFound = 50

// Browse asks every local network for incentru servers and lists those that answer within
// wait, sorted by name. The address of each is where its answer came from.
func Browse(ctx context.Context, wait time.Duration) ([]Found, error) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	pc := ipv4.NewPacketConn(c)
	_ = pc.SetMulticastTTL(255)
	_ = pc.SetMulticastLoopback(true) // a server on this machine answers too

	query, err := browseQuery()
	if err != nil {
		return nil, err
	}
	send := func() error {
		var sent bool
		var lastErr error
		for _, ifi := range multicastInterfaces() {
			if err := pc.SetMulticastInterface(&ifi); err != nil {
				lastErr = err
				continue
			}
			if _, err := pc.WriteTo(query, nil, group); err != nil {
				lastErr = err
				continue
			}
			sent = true
		}
		if !sent && lastErr != nil {
			return lastErr
		}
		return nil
	}
	if err := send(); err != nil {
		return nil, err
	}

	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetReadDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = c.SetReadDeadline(time.Now()) })
	defer stop()
	// Multicast is lost now and then: ask once more halfway.
	again := time.AfterFunc(wait/2, func() { _ = send() })
	defer again.Stop()

	return collect(c), nil
}

// browseQuery is a PTR query for the service, with a random ID.
func browseQuery() ([]byte, error) {
	var id [2]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	q := dnsmessage.Message{
		Header: dnsmessage.Header{ID: binary.BigEndian.Uint16(id[:]) | 1},
		Questions: []dnsmessage.Question{{
			Name: dnsmessage.MustNewName(Service), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET,
		}},
	}
	return q.Pack()
}

// collect reads replies from c until reading fails, as when its deadline passes, and lists
// the servers they describe.
func collect(c net.PacketConn) []Found {
	buf := make([]byte, 9001)
	var found []Found
	for len(found) < maxFound {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) || isTimeout(err) {
				break
			}
			continue
		}
		src, ok := from.(*net.UDPAddr)
		if !ok || n > 9000 {
			continue
		}
		ip, ok := netip.AddrFromSlice(src.IP)
		if !ok {
			continue
		}
		for _, s := range parseReply(buf[:n]) {
			f := Found{Name: s.name, Key: s.key, Address: address(ip.Unmap(), s.port)}
			if !slices.ContainsFunc(found, func(g Found) bool { return pairing.SameFingerprint(g.Key, f.Key) }) {
				found = append(found, f)
			}
		}
	}
	if len(found) > maxFound {
		found = found[:maxFound]
	}
	slices.SortFunc(found, func(a, b Found) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Address, b.Address)
	})
	return found
}

// address writes ip and port the way a person types a server's address: the port only when
// it is not the default one.
func address(ip netip.Addr, port int) string {
	if port == pairing.DefaultPort {
		return ip.String()
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port))
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
