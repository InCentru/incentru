// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package aisignin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

type client struct {
	ID        string   `json:"client_id,omitempty"`
	Name      string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
	Auth      string   `json:"token_endpoint_auth_method,omitempty"`
}

// shownName is the client's name as people see it. The client chose it, so it is one short line
// and cannot push the address below it out of sight.
func shownName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64]) + "…"
	}
	return name
}

func loopback(host string) bool { return host == "localhost" || net.ParseIP(host).IsLoopback() }
func validRedirect(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "#\\") && (u.Scheme == "https" || u.Scheme == "http" && loopback(u.Hostname()))
}
func (c client) allows(raw string) bool {
	if !validRedirect(raw) {
		return false
	}
	u, _ := url.Parse(raw)
	for _, uri := range c.Redirects {
		if raw == uri {
			return true
		}
		if loopback(u.Hostname()) && validRedirect(uri) {
			v, _ := url.Parse(uri)
			if u.Hostname() == v.Hostname() {
				v.Host = u.Host
				if v.String() == raw {
					return true
				}
			}
		}
	}
	return false
}

func (s *Server) clientID(c client) string {
	c.ID = ""
	data, _ := json.Marshal(c)
	h := hmac.New(sha256.New, s.state.Key)
	h.Write(data)
	return enc.EncodeToString(data) + "." + enc.EncodeToString(h.Sum(nil))
}
func (s *Server) client(ctx context.Context, id string) (c client, ok bool) {
	if !strings.HasPrefix(id, "https://") {
		payload, _, _ := strings.Cut(id, ".")
		b, err := enc.DecodeString(payload)
		if err != nil || json.Unmarshal(b, &c) != nil || !hmac.Equal([]byte(s.clientID(c)), []byte(id)) {
			return c, false
		}
		c.ID = id
		return c, true
	}
	u, err := url.Parse(id)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Path == "" || u.Path == "/" || u.Fragment != "" {
		return c, false
	}
	req, err := http.NewRequestWithContext(ctx, "GET", id, nil)
	if err != nil {
		return c, false
	}
	res, err := s.metadata.Do(req)
	if err != nil {
		return c, false
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	return c, err == nil && res.StatusCode == 200 && len(b) <= 65536 && json.Unmarshal(b, &c) == nil && c.ID == id
}
func metadataClient() *http.Client {
	// Control receives the resolved IP for this exact connection, including on retries.
	d := net.Dialer{ControlContext: func(_ context.Context, _, addr string, _ syscall.RawConn) error {
		a, e := netip.ParseAddrPort(addr)
		if e != nil || !public(a.Addr().Unmap()) {
			return errors.New("client address is not public")
		}
		return nil
	}}
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func public(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(prefix).Contains(ip) {
			return false
		}
	}
	return true
}
