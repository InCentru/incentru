// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"sync"

	"cel.dev/cel-go/common/ast"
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

// ActionReacher is a connector whose hosts can depend on the action called.
type ActionReacher interface {
	ReachesAction(conn map[string]any, action string) []string
}

// ReachesAction returns the hosts a call of action on the connection connects to, as Reaches does.
// A connector whose hosts do not depend on the action answers as Reaches.
func ReachesAction(c Connector, conn map[string]any, action string) []string {
	if r, ok := c.(ActionReacher); ok {
		return r.ReachesAction(conn, action)
	}
	return Reaches(c, conn)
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
func (d *Declarative) Reaches(conn map[string]any) []string { return d.reaches(conn, nil) }

// ReachesAction returns the hosts a call of action connects to, as Reaches does, with the action's
// vars worked out first, so that a base URL or sign-in that reads them names the hosts of that
// action. A var that needs what the call sends or what a request answers is unknown; when the base
// URL or sign-in reads the vars and one is unknown, the hosts are too (nil). An action the module
// does not have answers as Reaches.
//
// An action the user added runs on the address and sign-in of a connection as they are without any
// action's vars, so it answers as Reaches too.
func (d *Declarative) ReachesAction(conn map[string]any, action string) []string {
	op := d.m.Actions[action]
	if op != nil && op.Own {
		op = nil
	}
	return d.reaches(conn, op)
}

// reaches works out the hosts with op's vars, or with none when op is nil.
func (d *Declarative) reaches(conn map[string]any, op *DeclOp) []string {
	r := &declRun{d: d, conn: withDefaults(d.m.ConnectionDefaults(), conn), input: map[string]any{},
		vars: map[string]any{}, resps: map[string]any{}, call: map[string]any{}}
	unknownVars := false
	if op != nil {
		for _, v := range op.Vars {
			if readsAny(v.Expr, "input", "r", "call", "token") || (unknownVars && readsAny(v.Expr, "v")) {
				unknownVars = true
				continue
			}
			val, err := r.eval(v.Expr, nil)
			if err != nil {
				unknownVars = true
				continue
			}
			r.vars[v.Name] = val
		}
	}
	// known reports whether expr can be worked out: it does not read a var that is unknown.
	known := func(expr string) bool { return !unknownVars || !readsAny(expr, "v") }
	if !known(d.m.BaseURL) {
		return nil
	}
	base, err := r.evalString(d.m.BaseURL)
	if err != nil {
		return nil
	}
	urls := []string{base}
	for _, a := range d.m.Auth {
		if a.When != "" {
			if !known(a.When) {
				return nil
			}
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
			if !known(a.TokenURL) {
				return nil
			}
			u, err := r.evalString(a.TokenURL)
			if err != nil {
				return nil
			}
			if a.Type == "jwt_bearer" {
				if !known(a.ServiceAccount) {
					return nil
				}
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

// readsCache holds, by expression, the variables it names.
var readsCache sync.Map // expression → map[string]bool

// readsAny reports whether expr names one of the variables names. An expression that does not
// parse counts as reading them all. A comprehension's own variable with one of these names also
// counts, which errs on the side of not knowing.
func readsAny(expr string, names ...string) bool {
	if strings.TrimSpace(expr) == "" {
		return false
	}
	var idents map[string]bool
	if c, ok := readsCache.Load(expr); ok {
		idents, _ = c.(map[string]bool)
	} else {
		if e, err := env(); err == nil {
			if a, iss := e.Parse(expr); iss.Err() == nil {
				idents = map[string]bool{}
				ast.PreOrderVisit(a.NativeRep().Expr(), ast.NewExprVisitor(func(x ast.Expr) {
					if x.Kind() == ast.IdentKind {
						idents[x.AsIdent()] = true
					}
				}))
			}
		}
		readsCache.Store(expr, idents)
	}
	if idents == nil {
		return true
	}
	for _, n := range names {
		if idents[n] {
			return true
		}
	}
	return false
}
