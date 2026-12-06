// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"net"
	"net/url"
	"strings"
)

// Reacher is a connector that can tell, from a connection's fields alone, which hosts its calls
// connect to.
type Reacher interface {
	Reaches(conn map[string]any) []string
}

// Reaches returns the hosts a call on the connection connects to: lower-case, without port or
// trailing dot. nil means the connector cannot tell; an empty list means it reaches no host.
func Reaches(c Connector, conn map[string]any) []string {
	r, ok := c.(Reacher)
	if !ok {
		return nil
	}
	return r.Reaches(conn)
}

// hostOf returns the host of a URL or host[:port], normalised; "" when there is none.
func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		raw = u.Hostname()
	} else if h, _, err := net.SplitHostPort(raw); err == nil {
		raw = h
	}
	return strings.TrimSuffix(strings.ToLower(strings.Trim(raw, "[]")), ".")
}

// hosts keeps the non-empty hosts, each once; nil when none is known.
func hosts(raw ...string) []string {
	var out []string
	for _, r := range raw {
		h := hostOf(r)
		if h == "" {
			return nil
		}
		dup := false
		for _, o := range out {
			dup = dup || o == h
		}
		if !dup {
			out = append(out, h)
		}
	}
	return out
}

// Reaches returns the host of base_url: a call's path cannot leave it.
func (HTTP) Reaches(conn map[string]any) []string { return hosts(str(conn["base_url"])) }

// Reaches returns the mail server's host.
func (SMTP) Reaches(conn map[string]any) []string { return hosts(str(conn["host"])) }

// Reaches returns the database server's host.
func (SQL) Reaches(conn map[string]any) []string { return hosts(str(conn["host"])) }

// Reaches returns the directory server's host.
func (LDAP) Reaches(conn map[string]any) []string {
	raw := strings.TrimSpace(str(conn["uri"]))
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "ldap://" + raw
	}
	return hosts(raw)
}

// Reaches returns nothing: echo answers by itself.
func (Echo) Reaches(map[string]any) []string { return []string{} }

// Reaches returns nothing: noop answers by itself.
func (Noop) Reaches(map[string]any) []string { return []string{} }

// Reaches returns nothing: a secret is opened on this machine.
func (Secret) Reaches(map[string]any) []string { return []string{} }

// Reaches returns the host of the manifest's base URL and, when the connection signs in through a
// token endpoint, that endpoint's host. nil when an expression cannot be worked out from the
// connection's fields.
func (d *Declarative) Reaches(conn map[string]any) []string {
	r := &declRun{d: d, conn: withDefaults(d.m.ConnectionDefaults(), conn), input: map[string]any{},
		vars: map[string]any{}, resps: map[string]any{}, call: map[string]any{}}
	base, err := r.evalString(d.m.BaseURL)
	if err != nil {
		return nil
	}
	urls := []string{base}
	for _, a := range d.m.Auth {
		if a.When != "" {
			ok, err := r.eval(a.When, nil)
			if err != nil {
				return nil
			}
			if ok != true {
				continue
			}
		}
		switch a.Type {
		case "oauth2_client_credentials", "oauth2_password", "jwt_bearer":
			u, err := r.evalString(a.TokenURL)
			if err != nil {
				return nil
			}
			if a.Type == "jwt_bearer" {
				key, _ := r.evalString(a.ServiceAccount)
				var k struct {
					TokenURI string `json:"token_uri"`
				}
				if json.Unmarshal([]byte(key), &k) == nil && k.TokenURI != "" {
					u = k.TokenURI
				}
			}
			urls = append(urls, u)
		}
		break
	}
	return hosts(urls...)
}
