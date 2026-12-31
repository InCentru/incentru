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

func (o *nodeOps) checkAddress(ctx context.Context, raw string) health.Item {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	item := health.Item{ID: "ai-address", Subject: raw, Problem: true}
	fail := func(msg string) health.Item { item.Text += msg; return item }
	u, e := aiaddress.Parse(raw)
	if e != nil {
		return fail(e.Error())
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
		return fail("Cannot reach " + raw + ". " + e.Error())
	}
	defer res.Body.Close()
	item.Text = raw + " is reachable. "
	if res.TLS != nil && len(res.TLS.VerifiedChains) > 0 {
		until := res.TLS.PeerCertificates[0].NotAfter
		item.Text += "Certificate valid until " + until.UTC().Format("2006-01-02") + ". "
	} else {
		item.Text += "Loopback HTTP has no certificate. "
	}
	var resource struct {
		Resource string
		Servers  []string `json:"authorization_servers"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&resource) != nil || resource.Resource != raw || len(resource.Servers) != 1 {
		return fail("Check the reverse proxy, Host and resource metadata.")
	}
	unauth, e := fetch("POST", raw)
	if e != nil {
		return fail(e.Error())
	}
	defer unauth.Body.Close()
	if unauth.StatusCode != 401 || !strings.Contains(unauth.Header.Get("WWW-Authenticate"), `resource_metadata="`+meta+`"`) {
		return fail("Missing sign-in challenge.")
	}
	state, e := o.identity()
	if e != nil {
		return fail("Cannot read the server identity.")
	}
	issuer := origin
	if state.Enrolled() {
		issuer = cloudtoken.Issuer(agent.SignInKeys(o.directory, state.OrgID))
		if issuer == "" || o.rulesInForce() == nil || o.rulesInForce().Broken() != nil {
			return fail("Check the organisation’s sign-in keys and rules.")
		}
	}
	if issuer != resource.Servers[0] {
		return fail("Unexpected sign-in server.")
	}
	authURL, _ := url.Parse(issuer)
	authURL.Path = "/.well-known/oauth-authorization-server" + strings.TrimSuffix(authURL.Path, "/")
	res, e = fetch("GET", authURL.String())
	if e != nil {
		return fail(e.Error())
	}
	defer res.Body.Close()
	var auth struct {
		Issuer    string
		Authorize string   `json:"authorization_endpoint"`
		Token     string   `json:"token_endpoint"`
		Methods   []string `json:"code_challenge_methods_supported"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&auth) != nil || auth.Issuer != issuer || auth.Authorize == "" || auth.Token == "" || !slices.Contains(auth.Methods, "S256") {
		return fail("Sign-in metadata is missing or incomplete.")
	}
	if !state.Enrolled() {
		info, _ := pairing.ReadServer(o.directory)
		if !slices.ContainsFunc(info.Apps, func(a pairing.App) bool { return !a.ApprovesOnly() }) {
			return fail("Pair an app with full rights to show a sign-in code.")
		}
	}
	item.Problem = false
	item.Text += "Sign-in challenge and metadata verified for " + issuer + "."
	return item
}
