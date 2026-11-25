// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
)

// allowlist is the owner's egress lock: the only hosts actions reach.
type allowlist struct {
	names    []string // exact host names
	suffixes []string // from *.suffix entries, kept with the leading dot
	prefixes []netip.Prefix
}

// egressAllow is set once at start-up, before any action runs (SetEgressAllow).
var egressAllow atomic.Pointer[allowlist]

// refusalHook is told when the allowlist refuses a connection (SetRefusalHook).
var refusalHook atomic.Pointer[func(ctx context.Context, lock, what string)]

// SetEgressAllow locks actions to the hosts listed: exact host names, *.suffix names (which
// match names under the suffix), IPs or CIDRs. Host-name entries match the name an action
// dials; IP and CIDR entries match the addresses it resolves to. nil lifts the lock. The
// link-local and public-only rules of GuardedDialer still apply.
func SetEgressAllow(entries []string) error {
	if entries == nil {
		egressAllow.Store(nil)
		return nil
	}
	var l allowlist
	for _, e := range entries {
		e = strings.ToLower(strings.TrimSpace(e))
		if p, err := netip.ParsePrefix(e); err == nil {
			l.prefixes = append(l.prefixes, p.Masked())
		} else if ip, err := netip.ParseAddr(e); err == nil {
			ip = ip.Unmap()
			l.prefixes = append(l.prefixes, netip.PrefixFrom(ip, ip.BitLen()))
		} else if strings.HasPrefix(e, "*.") && len(e) > 2 {
			l.suffixes = append(l.suffixes, e[1:])
		} else if e != "" && !strings.ContainsAny(e, "*/: ") {
			l.names = append(l.names, strings.TrimSuffix(e, "."))
		} else {
			return fmt.Errorf("the egress allowlist entry %q is not a host name, *.suffix, IP or CIDR", e)
		}
	}
	egressAllow.Store(&l)
	return nil
}

// SetRefusalHook tells f each time the egress allowlist refuses a connection; ctx is the
// action's. nil removes it.
func SetRefusalHook(f func(ctx context.Context, lock, what string)) {
	if f == nil {
		refusalHook.Store(nil)
		return
	}
	refusalHook.Store(&f)
}

// EgressRefused is the error of a connection the owner's egress allowlist refuses.
type EgressRefused struct{ Host string }

func (e *EgressRefused) Error() string {
	return fmt.Sprintf("this node's owner allows actions to reach listed hosts only, and %s is not one", e.Host)
}

func (l *allowlist) name(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if slices.Contains(l.names, host) {
		return true
	}
	for _, s := range l.suffixes {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

func (l *allowlist) addr(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range l.prefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// GuardedDial connects as GuardedDialer does, and also keeps to the owner's egress allowlist
// when one is set (SetEgressAllow).
func GuardedDial(ctx context.Context, network, address string) (net.Conn, error) {
	d := GuardedDialer()
	l := egressAllow.Load()
	if l == nil {
		return d.DialContext(ctx, network, address)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	refuse := func() (net.Conn, error) {
		if f := refusalHook.Load(); f != nil {
			(*f)(ctx, "egress_allow", "a connection to "+host)
		}
		return nil, &EgressRefused{Host: host}
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !l.addr(ip) {
			return refuse()
		}
		return d.DialContext(ctx, network, address)
	}
	if l.name(host) {
		return d.DialContext(ctx, network, address)
	}
	if len(l.prefixes) == 0 {
		return refuse()
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, ip := range ips {
		if !l.addr(ip) {
			continue
		}
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return refuse()
	}
	return nil, errors.Join(errs...)
}
