// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aiaddress"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/cloudtoken"
	"github.com/InCentru/incentru/internal/health"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/pairing"
)

func runDoctor(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("doctor", stderr)
	rest, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		return complain(stderr, 2, "doctor takes options only")
	}
	dir := stateDir(*l.dir, getenv)
	o := &nodeOps{directory: dir, locksFile: *l.locksFile, explicitDir: *l.dir != "", getenv: getenv, log: quietLog(), base: ctx, server: isServer(dir, getenv)}
	v, e := o.Health(ctx, client.HealthLocal{}, true)
	if e != nil {
		return complain(stderr, 1, "%v", e)
	}
	fmt.Fprintln(stdout, "Checks from this machine only.")
	for _, a := range v.Areas {
		fmt.Fprintln(stdout, a.Title, "—", a.Summary)
		for _, it := range a.Items {
			fmt.Fprintln(stdout, " ", it.Text)
		}
	}
	if v.Problems() > 0 {
		return 1
	}
	return 0
}

// addressCheck is what a check of the address for AI tools found, in words for any language.
type addressCheck struct {
	address string
	problem bool
	said    []i18n.Msg
}

func (c *addressCheck) item(lang string) *health.Item {
	words := make([]string, len(c.said))
	for i, m := range c.said {
		words[i] = m.In(lang, nil)
	}
	return &health.Item{ID: "ai-address", Subject: c.address, Problem: c.problem, Text: strings.Join(words, " ")}
}

// checkAddress goes to the address as an AI tool would, from this machine.
func (o *nodeOps) checkAddress(ctx context.Context, raw string) *addressCheck {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c := &addressCheck{address: raw, problem: true}
	say := func(m i18n.Msg) { c.said = append(c.said, m) }
	end := func(m i18n.Msg) *addressCheck { say(m); return c }
	why := func(err error) i18n.Msg { return i18n.V(err.Error()) }
	u, e := aiaddress.Parse(raw)
	if e != nil {
		return end(why(e))
	}
	hc := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	fetch := func(method, address string) (*http.Response, error) {
		r, e := http.NewRequestWithContext(ctx, method, address, nil)
		if e != nil {
			return nil, e
		}
		r.Header.Set("Accept", "application/json, text/event-stream")
		if method == "POST" {
			r.Header.Set("Content-Type", "application/json")
		}
		return hc.Do(r)
	}
	origin := u.Scheme + "://" + u.Host
	meta := origin + "/.well-known/oauth-protected-resource" + u.Path
	res, e := fetch("GET", meta)
	if e != nil {
		return end(i18n.F("Cannot reach %s: %s.", i18n.V(raw), why(e)))
	}
	defer res.Body.Close()
	say(i18n.F("%s is reachable.", i18n.V(raw)))
	if res.TLS != nil && len(res.TLS.VerifiedChains) > 0 {
		until := res.TLS.PeerCertificates[0].NotAfter
		say(i18n.F("Its certificate is valid until %s.", i18n.V(until.UTC().Format("2006-01-02"))))
	} else {
		say(i18n.F("It has no certificate, because it is an address of this machine only."))
	}
	var resource struct {
		Resource string
		Servers  []string `json:"authorization_servers"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&resource) != nil || resource.Resource != raw || len(resource.Servers) != 1 {
		return end(i18n.F("Another answer than incentru's came back. Check that the reverse proxy forwards the whole address and keeps the Host header."))
	}
	unauth, e := fetch("POST", raw)
	if e != nil {
		return end(why(e))
	}
	defer unauth.Body.Close()
	if unauth.StatusCode != 401 || !strings.Contains(unauth.Header.Get("WWW-Authenticate"), `resource_metadata="`+meta+`"`) {
		return end(i18n.F("It does not ask AI tools to sign in. Check that the reverse proxy passes every request and header on."))
	}
	state, e := o.identity()
	if e != nil {
		return end(i18n.F("The server's identity cannot be read."))
	}
	issuer := origin
	if state.Enrolled() {
		issuer = cloudtoken.Issuer(agent.SignInKeys(o.directory, state.OrgID))
		if issuer == "" || o.rulesInForce() == nil || o.rulesInForce().Broken() != nil {
			return end(i18n.F("Nobody can sign in yet: the organisation's sign-in keys or its rules are missing here."))
		}
	}
	if issuer != resource.Servers[0] {
		return end(i18n.F("It sends people to another sign-in server than this one uses."))
	}
	authURL, _ := url.Parse(issuer)
	authURL.Path = "/.well-known/oauth-authorization-server" + strings.TrimSuffix(authURL.Path, "/")
	res, e = fetch("GET", authURL.String())
	if e != nil {
		return end(why(e))
	}
	defer res.Body.Close()
	var auth struct {
		Issuer    string
		Authorize string   `json:"authorization_endpoint"`
		Token     string   `json:"token_endpoint"`
		Methods   []string `json:"code_challenge_methods_supported"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&auth) != nil || auth.Issuer != issuer || auth.Authorize == "" || auth.Token == "" || !slices.Contains(auth.Methods, "S256") {
		return end(i18n.F("The sign-in server does not say how to sign in."))
	}
	if !state.Enrolled() {
		info, _ := pairing.ReadServer(o.directory)
		if !slices.ContainsFunc(info.Apps, func(a pairing.App) bool { return !a.ApprovesOnly() }) {
			return end(i18n.F("Pair an app with full rights, which shows the code to sign in with."))
		}
	}
	c.problem = false
	return end(i18n.F("People sign in at %s.", i18n.V(issuer)))
}
