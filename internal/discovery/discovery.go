// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package discovery lets the incentru app find incentru servers on the local network, so the
// person does not have to type a server's address.
//
// A server answers multicast DNS service discovery queries (RFC 6762 and RFC 6763) for the
// service _incentru._tcp.local. with its name, its pairing port and its pairing key
// fingerprint. The app asks with legacy unicast queries (RFC 6762 section 6.7): it sends from a
// port of its own, so it never needs UDP port 5353 and never competes with the system's own
// mDNS service.
//
// Nothing here is authenticated. What the app finds is only a hint for the address field:
// pairing still needs the one-time code, whose proof fails against any other server.
package discovery

import (
	"net"
	"net/netip"
	"slices"
	"strings"
)

const (
	// Service is the DNS-SD service name servers announce.
	Service = "_incentru._tcp.local."
	// servicesName is the DNS-SD name that lists every service type on the network.
	servicesName = "_services._dns-sd._udp.local."
	// mdnsPort is the multicast DNS port.
	mdnsPort = 5353
)

// group is the IPv4 multicast DNS group and port.
var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: mdnsPort}

// Announcement is what a server tells the apps on its network.
type Announcement struct {
	Name string // the server's name, as a paired app shows it
	Key  string // the fingerprint of the server's pairing key
	Port int    // the port the server listens on for apps
	// IP is the one address the server listens on for apps. The zero value means every
	// address: the server then gives each network the private addresses it has on it.
	IP netip.Addr
}

// Found is a server found on the network.
type Found struct {
	Name    string
	Key     string
	Address string // host, or host:port when the port is not the default pairing port
}

// virtualBridges are the name prefixes of the network interfaces that container and virtual
// machine software makes on Linux: other devices on the network cannot reach their addresses.
var virtualBridges = []string{"docker", "br-", "veth", "virbr", "cni", "podman", "lxcbr", "lxdbr"}

// LANInterfaces are the network interfaces that are up and running and reach other devices:
// loopback and the bridges of container and virtual machine software are left out.
func LANInterfaces() []net.Interface {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.Interface
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagRunning == 0 || i.Flags&net.FlagLoopback != 0 ||
			slices.ContainsFunc(virtualBridges, func(p string) bool { return strings.HasPrefix(i.Name, p) }) {
			continue
		}
		out = append(out, i)
	}
	return out
}

// multicastInterfaces are the LAN interfaces that can send and receive multicast.
func multicastInterfaces() []net.Interface {
	var out []net.Interface
	for _, i := range LANInterfaces() {
		if i.Flags&net.FlagMulticast != 0 {
			out = append(out, i)
		}
	}
	return out
}

// sharedSpace is 100.64.0.0/10, the shared address space of RFC 6598, which carrier networks
// and private overlay networks hand out.
var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

// IsPrivate reports whether a is a private IPv4 address: RFC 1918 or 100.64.0.0/10.
func IsPrivate(a netip.Addr) bool {
	a = a.Unmap()
	return a.Is4() && (a.IsPrivate() || sharedSpace.Contains(a))
}

// privateAddrs are the private IPv4 addresses among addrs, once each.
func privateAddrs(addrs []net.Addr) []netip.Addr {
	var out []netip.Addr
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if ok && IsPrivate(ip) && !slices.Contains(out, ip.Unmap()) {
			out = append(out, ip.Unmap())
		}
	}
	return out
}

// onLink reports whether src is on one of the networks of addrs.
func onLink(src netip.Addr, addrs []net.Addr) bool {
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.Contains(net.IP(src.AsSlice())) {
			return true
		}
	}
	return false
}
