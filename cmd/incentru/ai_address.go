// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aiaddress"
	"github.com/InCentru/incentru/internal/aisignin"
	"github.com/InCentru/incentru/internal/cloudtoken"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/rules"
)

func settingsAIAddress(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings ai-address", stderr)
	raw := l.flags.String("url", "", "public HTTPS address, including the MCP path")
	listen := l.flags.String("listen", "", "address behind the reverse proxy")
	off := l.flags.Bool("off", false, "turn the address off")
	rest, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(rest) > 0 || *off && (*raw != "" || *listen != "") {
		return complain(stderr, 2, "use --url URL [--listen ADDRESS] or --off")
	}
	dir := stateDir(*l.dir, getenv)
	if *l.dir == "" && !isServer(dir, getenv) {
		return complain(stderr, 2, "set the AI address on the server, or give its --state-dir")
	}
	store, e := local.Open(dir)
	if e != nil {
		return complain(stderr, 1, "%v", e)
	}
	data, e := store.Load()
	if e != nil {
		return complain(stderr, 1, "%v", e)
	}
	a := data.Settings.AIAddress
	if *off {
		a = local.AIAddress{}
	} else if *raw != "" || *listen != "" {
		if *raw != "" {
			a.URL = *raw
		}
		if _, e := aiaddress.Parse(a.URL); e != nil {
			return complain(stderr, 2, "%v", e)
		}
		if *listen != "" {
			addr, e := net.ResolveTCPAddr("tcp", *listen)
			if e != nil || addr.Port == 0 {
				return complain(stderr, 2, "give a listen address with a port")
			}
			a.Listen = *listen
		}
	}
	if a != data.Settings.AIAddress {
		data.Settings.AIAddress = a
		if e := store.Save(data); e != nil {
			return complain(stderr, 1, "%v", e)
		}
	}
	if a.URL == "" {
		fmt.Fprintln(stdout, "AI address off")
	} else {
		fmt.Fprintf(stdout, "AI address %s (listening on %s)\n", a.URL, listenAI(a, getenv))
	}
	return 0
}

func listenAI(a local.AIAddress, getenv func(string) string) string {
	if a.Listen != "" {
		return a.Listen
	}
	if inContainer(getenv) {
		return ":7439"
	}
	return "127.0.0.1:7439"
}

type aiListener struct {
	address local.AIAddress
	org     string
	owner   *aisignin.Server
	close   func()
}
type aiService struct{ active atomic.Pointer[aiListener] }

func (o *nodeOps) AIAddress() (string, *aisignin.Server) {
	a := o.ai.active.Load()
	if a == nil {
		return "", nil
	}
	return a.address.URL, a.owner
}
func (o *nodeOps) AppsChanged() {
	if _, s := o.AIAddress(); s != nil {
		s.Prune()
	}
}
func (o *nodeOps) serveAI(ctx context.Context, pair *pairing.Server, beside bool) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	stop := func() {
		if a := o.ai.active.Swap(nil); a != nil {
			a.close()
		}
	}
	defer stop()
	failed := ""
	for {
		state, err := o.identity()
		_, data, e := o.open()
		addr := data.Settings.AIAddress
		if err != nil || e != nil || beside && !state.Enrolled() || state.Enrolled() && state.OrgID == "" {
			addr = local.AIAddress{}
		}
		if a := o.ai.active.Load(); a != nil && (a.address != addr || a.org != state.OrgID) {
			stop()
		}
		if addr.URL != "" && o.ai.active.Load() == nil {
			a, err := o.startAI(ctx, addr, state.OrgID, pair)
			if err == nil {
				o.ai.active.Store(a)
				failed = ""
			} else if err.Error() != failed {
				// Tried again at each tick, and logged once.
				failed = err.Error()
				o.log.Warn("cannot serve the AI address", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (o *nodeOps) startAI(parent context.Context, a local.AIAddress, org string, pair *pairing.Server) (*aiListener, error) {
	ctx, cancel := context.WithCancel(parent)
	ready := false
	defer func() {
		if !ready {
			cancel()
		}
	}()
	u, e := aiaddress.Parse(a.URL)
	if e != nil {
		return nil, e
	}
	host := &mcpHost{ctx: ctx, dir: o.directory, locksFile: o.locksFile, explicit: true, org: org != "", getenv: o.getenv, log: o.log}
	l := &aiListener{address: a, org: org}
	cfg := aiaddress.Config{URL: a.URL, Dir: o.directory, Session: host.network}
	same := func() bool {
		st, e := o.identity()
		return ctx.Err() == nil && e == nil && st.Enrolled() == (org != "") && st.OrgID == org
	}
	if org == "" {
		full := func(fp string) bool {
			return same() && slices.ContainsFunc(pair.Apps(), func(app pairing.App) bool { return app.Fingerprint == fp && !app.ApprovesOnly() })
		}
		owner, e := aisignin.Open(o.directory, a.URL, full)
		if e != nil {
			return nil, e
		}
		owner.Prune()
		l.owner = owner
		cfg.Authorization = owner
		cfg.Verify = owner.Verify
		cfg.Allowed = func(p aiaddress.Principal) bool { return owner.Allowed(p) && o.rulesInForce() == nil }
		cfg.Issuer = func() string { return u.Scheme + "://" + u.Host }
	} else {
		source := rules.Required(o.directory)
		cfg.Issuer = func() string { return cloudtoken.Issuer(agent.SignInKeys(o.directory, org)) }
		cfg.Verify = func(token string) (aiaddress.Principal, time.Time, bool) {
			return cloudtoken.Verify(agent.SignInKeys(o.directory, org), org, a.URL, token, time.Now())
		}
		cfg.Allowed = func(p aiaddress.Principal) bool { return same() && source.Current().HasPerson(p.Person) }
	}
	h, e := aiaddress.New(ctx, cfg)
	if e != nil {
		return nil, e
	}
	ln, e := net.Listen("tcp", listenAI(a, o.getenv))
	if e != nil {
		return nil, e
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 32768}
	l.close = func() { cancel(); _ = srv.Close(); h.Wait(); host.close() }
	ready = true
	go func() {
		if e := srv.Serve(ln); e != nil && e != http.ErrServerClosed {
			o.log.Warn("AI address stopped", "error", e)
			if o.ai.active.CompareAndSwap(l, nil) {
				l.close()
			}
		}
	}()
	return l, nil
}
