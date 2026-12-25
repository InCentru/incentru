// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/recognise"
	"github.com/InCentru/incentru/internal/signin"
)

// websiteKey is the connector that watches any website from its address alone.
const websiteKey = "website"

// indexWait bounds fetching the marketplace index when none is kept on this machine.
const indexWait = 5 * time.Second

// known is a system that can be recognised: from its module on this computer, or from the
// marketplace's index.
type known struct {
	rule marketplace.IndexRecognise
	name string
	// mod is nil when the integration is not on this computer; offer is then its index entry.
	mod   *connector.Module
	offer *marketplace.IndexEntry
}

// Recognise reads the site at address and says which systems are there, by the rules of the
// integrations on this computer and of those the marketplace offers.
func (o *nodeOps) Recognise(ctx context.Context, address string) (client.Recognised, error) {
	inForce, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.Recognised{}, err
	}
	src := marketSource(o.directory, o.getenv)
	ix, _ := src.Cached()
	if ix == nil {
		// Without the marketplace, the integrations on this computer still say what they know.
		wait, cancel := context.WithTimeout(ctx, indexWait)
		ix, _, _ = src.Index(wait)
		cancel()
	}
	all := knownSystems(registry, ix, func(key string) bool {
		return inForce.Connectors == nil || slices.Contains(*inForce.Connectors, key)
	})
	var rules []recognise.Rule
	for _, key := range slices.Sorted(maps.Keys(all)) {
		// One this build cannot read is left out: the others still count.
		if r, err := connector.NewRecogniser(all[key].rule.Recognise); err == nil {
			rules = append(rules, recognise.Rule{Key: key, Recogniser: r})
		}
	}
	web, err := connector.SignInClient(&connector.Module{}, nil, 15*time.Second)
	if err != nil {
		return client.Recognised{}, err
	}
	found, err := recognise.Look(ctx, web, address, rules)
	if err != nil {
		var e *recognise.Error
		if errors.As(err, &e) {
			return client.Recognised{}, client.Problemf(http.StatusBadRequest, e.Format, e.Args...)
		}
		return client.Recognised{}, err
	}
	defer found.Client.CloseIdleConnections()
	_, data, err := o.open()
	if err != nil {
		return client.Recognised{}, err
	}
	lang := i18n.From(ctx)
	out := client.Recognised{Address: found.Address, Moved: found.Moved, Says: says(lang, found.Systems, all), Systems: []client.RecognisedSystem{}}
	if m := registry.Module(websiteKey); m != nil {
		out.Systems = append(out.Systems, client.RecognisedSystem{Key: websiteKey, Name: m.Name, Here: true,
			Logo: connectorLogo(registry, websiteKey), Set: map[string]any{"addresses": found.Address}, Have: watched(data.Connections, found.Address)})
	}
	problems := map[string]string{}
	for _, f := range found.Systems {
		k := all[f.Key]
		s := client.RecognisedSystem{Key: f.Key, Name: k.name, Here: k.mod != nil, Set: f.Set, Have: added(data.Connections, f)}
		if k.mod != nil {
			s.Logo, s.SignIn = connectorLogo(registry, f.Key), oneApproval(k.mod, f.Set)
			if s.SignIn != "" {
				s.SignInNote = k.mod.T(lang, k.mod.Connection.SignIn.Note)
			}
		} else {
			if k.offer.Logo != "" && connector.CheckLogo([]byte(k.offer.Logo)) == nil {
				s.Logo = "/api/integrations/" + url.PathEscape(f.Key) + "/logo"
			}
			if k.offer.SignIn != contract.SignInOAuth {
				s.SignIn, s.SignInNote = k.offer.SignIn, cmp.Or(k.offer.SignInNotes[lang], k.offer.SignInNote)
			}
		}
		if s.SignIn != "" {
			s.Group = s.SignIn + " " + f.Address
			if _, asked := problems[s.Group]; !asked {
				problems[s.Group] = whyNoButton(ctx, found.Client, lang, s.SignIn, f.Address)
			}
			s.Problem = problems[s.Group]
		}
		out.Systems = append(out.Systems, s)
	}
	return out, nil
}

// knownSystems are the systems that can be recognised, by connector key. A module on this
// computer says how it is recognised; the index speaks for one that does not, and for the
// integrations that are not here and can be installed.
func knownSystems(registry *connector.Registry, ix *marketplace.Index, allowed func(string) bool) map[string]known {
	out := map[string]known{}
	here := map[string]*connector.Module{}
	for _, d := range registry.Declared() {
		c, ok := registry.Get(d.GetKey())
		if !ok {
			continue
		}
		m := connector.ModuleOf(c)
		if m == nil {
			continue
		}
		here[m.Key] = m
		if m.Recognise != nil {
			out[m.Key] = known{rule: marketplace.IndexRecognise{Recognise: *m.Recognise, Words: m.Translations}, name: m.Name, mod: m}
		}
	}
	if ix == nil {
		return out
	}
	for i := range ix.Integrations {
		e := &ix.Integrations[i]
		if _, done := out[e.Key]; done || e.Recognise == nil || !allowed(e.Key) {
			continue
		}
		if m := here[e.Key]; m != nil {
			rule := *e.Recognise
			rule.Set = map[string]string{}
			for field, expr := range e.Recognise.Settings() {
				if f, ok := m.Field(field); ok && !f.Secret {
					rule.Set[field] = expr
				}
			}
			if len(rule.Set) > 0 {
				out[e.Key] = known{rule: rule, name: m.Name, mod: m}
			}
			continue
		}
		if _, _, _, err := integrations.Pick(ix, e.Key, ""); err == nil {
			out[e.Key] = known{rule: *e.Recognise, name: e.Name, offer: e}
		}
	}
	return out
}

// says puts what was found in one sentence.
func says(lang string, found []recognise.System, all map[string]known) string {
	isFound := func(key string) bool {
		return slices.ContainsFunc(found, func(s recognise.System) bool { return s.Key == key })
	}
	var whole, parts []string
	for _, s := range found {
		r := all[s.Key].rule
		if r.On != "" && isFound(r.On) {
			parts = append(parts, r.T(lang, r.With))
		} else {
			whole = append(whole, r.T(lang, r.Is))
		}
	}
	list := func(words []string) string {
		out := words[0]
		for _, w := range words[1:] {
			out = i18n.T(lang, "%s and %s", out, w)
		}
		return out
	}
	switch {
	case len(whole) == 0:
		return i18n.T(lang, "A website answers there. incentru doesn't recognise the system behind it.")
	case len(parts) == 0:
		return i18n.T(lang, "This is %s.", list(whole))
	}
	return i18n.T(lang, "This is %s with %s.", list(whole), list(parts))
}

// oneApproval is the type of m's sign-in when it makes a password and, with set filled in, leaves
// nothing else to type; "" otherwise.
func oneApproval(m *connector.Module, set map[string]any) string {
	s := m.Connection.SignIn
	if s == nil || s.TheType() == contract.SignInOAuth {
		return ""
	}
	defaults := m.ConnectionDefaults()
	for _, f := range m.Connection.Fields {
		_, filled := set[f.Key]
		_, has := defaults[f.Key]
		if f.Required && !filled && !has && !slices.Contains(slices.Collect(maps.Values(s.Store)), f.Key) {
			return ""
		}
	}
	return s.TheType()
}

// whyNoButton asks a WordPress site whether its button can work, before the person presses it,
// and returns the reason when it cannot. Asking a Nextcloud would start a sign-in there, so it is
// only asked once the person presses the button.
func whyNoButton(ctx context.Context, web *http.Client, lang, kind, address string) string {
	if kind != contract.SignInWordPress {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := signin.Start(ctx, web, kind, address, "http://127.0.0.1/", "")
	var e *signin.Error
	if !errors.As(err, &e) || !e.ByHand {
		return ""
	}
	return i18n.T(lang, e.Format, e.Args...)
}

// added is the name of the connection that already has the settings the address of s gave, or "".
func added(list []local.Connection, s recognise.System) string {
	same := func(a, b any) bool {
		return strings.EqualFold(strings.TrimRight(fmt.Sprint(a), "/"), strings.TrimRight(fmt.Sprint(b), "/"))
	}
	for _, c := range list {
		if c.Connector != s.Key || len(s.Set) == 0 {
			continue
		}
		all := true
		for field, v := range s.Set {
			all = all && c.Config[field] != nil && same(c.Config[field], v)
		}
		if all {
			return c.Name
		}
	}
	return ""
}

// watched is the name of the website connection that already checks address, or "".
func watched(list []local.Connection, address string) string {
	bare := func(s string) string {
		if _, rest, ok := strings.Cut(s, "://"); ok {
			s = rest
		}
		return strings.ToLower(strings.TrimRight(s, "/"))
	}
	for _, c := range list {
		text, _ := c.Config["addresses"].(string)
		if c.Connector != websiteKey {
			continue
		}
		for _, a := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r\n,;", r) }) {
			if bare(a) == bare(address) {
				return c.Name
			}
		}
	}
	return ""
}
