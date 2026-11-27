// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"net/netip"
	"slices"
	"testing"
)

func TestReachesNamesTheHostsAConnectionConnectsTo(t *testing.T) {
	for name, c := range map[string]struct {
		c    Connector
		conn map[string]any
		want []string
	}{
		"http":   {HTTP{}, map[string]any{"base_url": "https://API.example.com:8443/v1/"}, []string{"api.example.com"}},
		"smtp":   {SMTP{}, map[string]any{"host": "mail.example.com."}, []string{"mail.example.com"}},
		"sql":    {SQL{}, map[string]any{"host": "10.0.0.5"}, []string{"10.0.0.5"}},
		"ldap":   {LDAP{}, map[string]any{"uri": "dc1.example.org:389"}, []string{"dc1.example.org"}},
		"echo":   {Echo{}, nil, []string{}},
		"no url": {HTTP{}, map[string]any{}, nil},
	} {
		got := Reaches(c.c, c.conn)
		if !slices.Equal(got, c.want) || (got == nil) != (c.want == nil) {
			t.Errorf("%s: Reaches = %#v, want %#v", name, got, c.want)
		}
	}
}

func TestEgressAllowlistAllows(t *testing.T) {
	l, err := ParseEgressAllow([]string{"api.example.com", "*.example.org", "203.0.113.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "files.example.net" {
			return []netip.Addr{netip.MustParseAddr("203.0.113.9")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("198.51.100.1")}, nil
	}
	for host, want := range map[string]bool{
		"api.example.com": true, "API.example.com.": true, "crm.example.org": true,
		"files.example.net": true, "other.example.net": false, "203.0.113.4": true, "198.51.100.7": false,
	} {
		if got, err := l.Allows(context.Background(), host, lookup); err != nil || got != want {
			t.Errorf("Allows(%q) = %v, %v; want %v", host, got, err, want)
		}
	}
}

func TestPublicAddr(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "10.1.2.3": false, "127.0.0.1": false, "100.64.1.1": false, "::ffff:192.168.1.1": false} {
		if PublicAddr(netip.MustParseAddr(ip)) != want {
			t.Errorf("PublicAddr(%s) != %v", ip, want)
		}
	}
}

func TestDeclarativeReachesItsBaseURL(t *testing.T) {
	got := Reaches(declarative(t, "llm"), map[string]any{"base_url": "https://llm.example.com/v1"})
	if !slices.Equal(got, []string{"llm.example.com"}) {
		t.Errorf("Reaches = %#v", got)
	}
}
