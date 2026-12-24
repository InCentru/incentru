// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
)

// signInPlaceholder is a {key} placeholder of a sign-in address.
var signInPlaceholder = regexp.MustCompile(`\{([^{}]*)\}`)

// SignInSetup gives the sign-in of start's connector, its placeholders filled from the form's
// settings, then the connection's own when one is being edited, then the connector's defaults.
func (o *nodeOps) SignInSetup(ctx context.Context, start client.SignInStart) (client.SignInSetup, error) {
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.SignInSetup{}, err
	}
	key := start.Connector
	values := map[string]any{}
	if start.Connection != "" {
		_, data, err := o.open()
		if err != nil {
			return client.SignInSetup{}, err
		}
		i := data.Find(start.Connection)
		if i < 0 {
			return client.SignInSetup{}, client.Problemf(http.StatusNotFound, "There is no system called %q.", start.Connection)
		}
		key = data.Connections[i].Connector
		for k, v := range data.Connections[i].Config {
			if !local.IsSecret(v) {
				values[k] = v
			}
		}
	}
	c, ok := registry.Get(key)
	if !ok {
		return client.SignInSetup{}, client.Problemf(http.StatusNotFound, "There is no integration called %q on this computer.", key)
	}
	mod := connector.ModuleOf(c)
	if mod == nil || mod.Connection.SignIn == nil {
		return client.SignInSetup{}, client.Problemf(http.StatusBadRequest, "%s offers no sign-in. Paste a key or password instead.", key)
	}
	if len(start.With) > 0 && mod.Connection.SignIn.TheType() == contract.SignInOAuth {
		return client.SignInSetup{}, client.Problemf(http.StatusBadRequest, "%s signs in for itself only.", key)
	}
	defaults := mod.ConnectionDefaults()
	maps.Copy(defaults, values)
	maps.Copy(defaults, start.Set)
	var missing string
	fill := func(s string) string {
		return signInPlaceholder.ReplaceAllStringFunc(s, func(p string) string {
			name := p[1 : len(p)-1]
			f, ok := mod.Field(name)
			v, set := defaults[name]
			if !ok || f.Secret || !set || v == nil || fmt.Sprint(v) == "" {
				if missing == "" {
					missing = cmp.Or(f.Label, name)
				}
				return ""
			}
			s := fmt.Sprint(v)
			if f.Type == "url" {
				for len(s) > 0 && s[len(s)-1] == '/' {
					s = s[:len(s)-1]
				}
			}
			return s
		})
	}
	s := mod.Connection.SignIn
	out := client.SignInSetup{Type: s.TheType(), Address: fill(s.Address),
		AuthorizeURL: fill(s.AuthorizeURL), TokenURL: fill(s.TokenURL), ClientID: fill(s.ClientID),
		ClientSecret: s.ClientSecret, Scopes: s.Scopes, Params: s.Params,
		Fills: map[string]client.SignInFill{key: signInFill(mod)}}
	if missing != "" {
		return client.SignInSetup{}, client.Problemf(http.StatusBadRequest, "Fill in %s first.", missing)
	}
	for _, other := range start.With {
		c, ok := registry.Get(other)
		if !ok {
			return client.SignInSetup{}, client.Problemf(http.StatusNotFound, "There is no integration called %q on this computer.", other)
		}
		m := connector.ModuleOf(c)
		// It takes the address that answered, so it is the same site by itself.
		if m == nil || m.Connection.SignIn == nil || m.Connection.SignIn.TheType() != out.Type || signInFill(m).AddressField == "" {
			return client.SignInSetup{}, client.Problemf(http.StatusBadRequest, "%s signs in for itself only.", other)
		}
		out.Fills[other] = signInFill(m)
	}
	if out.HTTP, err = connector.SignInClient(mod, defaults, 15*time.Second); err != nil {
		return client.SignInSetup{}, client.Problemf(http.StatusBadRequest, "The system's certificate settings are not right: %v", err)
	}
	return out, nil
}

// signInFill says how a module's fields keep what its sign-in gives.
func signInFill(mod *connector.Module) client.SignInFill {
	s := mod.Connection.SignIn
	out := client.SignInFill{Store: s.Store, Secret: map[string]bool{}}
	for _, field := range s.Store {
		if f, ok := mod.Field(field); ok && f.Secret {
			out.Secret[field] = true
		}
	}
	if m := signInPlaceholder.FindStringSubmatch(s.Address); m != nil && m[0] == s.Address {
		out.AddressField = m[1]
	}
	return out
}
