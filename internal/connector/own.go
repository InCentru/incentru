// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
)

// An action the user adds beside an integration is a declaration like the integration's own, but
// nobody has reviewed it. So it runs apart from the connection's secrets: the integration's part of
// the run works out the address, the certificate checks and the sign-in, and the action's
// expressions see the connection without its secret fields. What the system answers and what the
// action returns have the secrets taken out, in case the system repeats them.

// extendable is a connector the user can add actions to.
type extendable interface {
	withActions(extra map[string]*contract.Action, seen Seen) (Connector, error)
}

// Extendable says whether actions can be added to c: it talks to its system in web requests, which
// is what an added action declares.
func Extendable(c Connector) bool {
	_, ok := c.(extendable)
	return ok
}

// OwnBase returns the address the requests of an action added beside c start from on the connection
// conn, without a sign-in written in it, or nil when it cannot be worked out.
func OwnBase(c Connector, conn map[string]any) *url.URL {
	base := ""
	switch c := c.(type) {
	case HTTP:
		base = str(conn["base_url"])
	case *Declarative:
		base = c.base(conn)
	case *Wasm:
		base = c.engine.base(conn)
	case wasmPoller:
		base = c.engine.base(conn)
	}
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return nil
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/")}
}

// base is the module's address on conn for an action without vars, "" when it cannot be worked out.
func (d *Declarative) base(conn map[string]any) string {
	r := &declRun{d: d, conn: withDefaults(d.m.ConnectionDefaults(), conn), input: map[string]any{},
		vars: map[string]any{}, resps: map[string]any{}, call: map[string]any{}}
	s, err := r.evalString(d.m.BaseURL)
	if err != nil {
		return ""
	}
	return s
}

// WithActions returns a registry where each connector has the actions extra gives for its key, by
// the key they go by (contract.OwnPrefix and a name). An action that cannot run is left out and
// reported; the connector and the other actions work without it. seen, which may be nil, is told by
// connector key what each run of one that worked was made of; the HTTP connector tells nothing.
func (r *Registry) WithActions(extra map[string]map[string]*contract.Action, seen func(connector, action string, run RunForm)) (*Registry, []error) {
	out := r.clone()
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(extra)) {
		c, ok := out.byKey[key]
		if !ok {
			continue
		}
		x, ok := c.(extendable)
		if !ok {
			errs = append(errs, fmt.Errorf("%s: no actions can be added to this integration", key))
			continue
		}
		good := map[string]*contract.Action{}
		for _, name := range slices.Sorted(maps.Keys(extra[key])) {
			a := extra[key][name]
			if !strings.HasPrefix(name, contract.OwnPrefix) {
				errs = append(errs, fmt.Errorf("%s: %s: an added action's key starts with %s", key, name, contract.OwnPrefix))
				continue
			}
			if err := compileActions(map[string]*contract.Action{name: a}); err != nil {
				errs = append(errs, fmt.Errorf("%s: %s: %w", key, name, err))
				continue
			}
			good[name] = a
		}
		if len(good) == 0 {
			continue
		}
		var tell Seen
		if seen != nil {
			tell = func(action string, run RunForm) { seen(key, action, run) }
		}
		with, err := x.withActions(good, tell)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
			continue
		}
		out.byKey[key] = with
	}
	return newRegistry(out), errs
}

func compileActions(actions map[string]*contract.Action) error {
	for _, expr := range expressions(&Module{Actions: actions}) {
		if _, err := program(expr); err != nil {
			return fmt.Errorf("expression %q: %w", expr, err)
		}
	}
	return nil
}

func (d *Declarative) withActions(extra map[string]*contract.Action, seen Seen) (Connector, error) {
	return d.extended(extra, seen), nil
}

func (d *Declarative) extended(extra map[string]*contract.Action, seen Seen) *Declarative {
	return &Declarative{m: d.m.Official().WithActions(extra), client: d.client, sleep: d.sleep, seen: seen}
}

func (w *Wasm) withActions(extra map[string]*contract.Action, seen Seen) (Connector, error) {
	engine := w.engine.extended(extra, seen)
	return &Wasm{m: engine.m, engine: engine, code: w.code}, nil
}

func (p wasmPoller) withActions(extra map[string]*contract.Action, seen Seen) (Connector, error) {
	c, err := p.Wasm.withActions(extra, seen)
	if err != nil {
		return nil, err
	}
	return wasmPoller{c.(*Wasm)}, nil
}

// PreviewPlan is the plan for showing the change of an action the user added; a module's code has
// none for its own.
func (w *Wasm) PreviewPlan(action string, input map[string]any) *PreviewPlan {
	if a := w.m.Actions[action]; a == nil || !a.Own {
		return nil
	}
	return w.engine.PreviewPlan(action, input)
}

// httpOwn holds the actions the user added to the HTTP connector.
type httpOwn struct {
	m     *Module
	extra map[string]*contract.Action
	mu    sync.Mutex
	// engines run the actions, by the header a connection sends its API key in.
	engines map[string]*Declarative
}

func (h HTTP) withActions(extra map[string]*contract.Action, _ Seen) (Connector, error) {
	h.own = &httpOwn{m: builtinModule("http").WithActions(extra), extra: extra, engines: map[string]*Declarative{}}
	return h, nil
}

// engine runs the added actions on conn.
func (h HTTP) engine(conn map[string]any) (*Declarative, error) {
	header := http.CanonicalHeaderKey(str(conn["api_key_header"]))
	if header == "" {
		header = "X-Api-Key"
	}
	h.own.mu.Lock()
	defer h.own.mu.Unlock()
	if d, ok := h.own.engines[header]; ok {
		return d, nil
	}
	d, err := compileDeclarative(apiModule(header).WithActions(h.own.extra))
	if err != nil {
		return nil, err
	}
	d.client = func(t clientTLS, timeout time.Duration) (*http.Client, error) {
		c := h.client(t.verify)
		c.Timeout = timeout
		return c, nil
	}
	h.own.engines[header] = d
	return d, nil
}

// PreviewPlan is the plan for showing the change of an action the user added.
func (h HTTP) PreviewPlan(action string, input map[string]any) *PreviewPlan {
	if h.own == nil || h.own.m.Actions[action] == nil || !h.own.m.Actions[action].Own {
		return nil
	}
	d, err := h.engine(nil)
	if err != nil {
		return nil
	}
	return d.PreviewPlan(action, input)
}

// apiModule is the http module with its address and its sign-ins written as a declarative module's,
// so that an added action runs on it. It signs a request as HTTP.authorize does.
func apiModule(keyHeader string) *Module {
	m := *builtinModule("http")
	is := func(how string) string { return "text(get(conn, 'auth_type', '')) == '" + how + "'" }
	m.BaseURL = "text(get(conn, 'base_url', ''))"
	m.VerifyTLS = "get(conn, 'verify_tls', true)"
	m.Auth = []contract.Auth{
		{Type: "header", When: is("bearer"), Header: "Authorization", Value: "'Bearer ' + text(get(conn, 'token', ''))"},
		{Type: "basic", When: is("basic"), Username: "text(get(conn, 'username', ''))", Password: "text(get(conn, 'password', ''))"},
		{Type: "header", When: is("api_key"), Header: keyHeader, Value: "text(get(conn, 'api_key', ''))"},
		{Type: "error", When: "!(text(get(conn, 'auth_type', '')) in ['', 'none'])", Error: "'unknown auth_type'"},
	}
	return &m
}

// --- one run ------------------------------------------------------------------------------------

// ownRun is what a run of an added action keeps apart from the action.
type ownRun struct {
	op *contract.Action
	// base is the integration's part of the run: it holds the whole connection, and it works out
	// the address and signs the requests. It sees neither the input nor the vars of the action,
	// because the address and the account of some integrations depend on their actions' vars.
	base *declRun
	// refused are the headers the action may not set, lower case.
	refused map[string]bool
	// forms notes what the answers were made of, or is nil.
	forms *ownForms

	mu sync.Mutex
	scrubber
}

// ownConnection is what an added action sees of a connection: visibleConnection, without the
// fields whose name says they hold a secret either.
func ownConnection(m *Module, conn map[string]any) map[string]any {
	out := visibleConnection(m, conn)
	maps.DeleteFunc(out, func(k string, _ any) bool { return masking.SecretShaped(k) })
	return out
}

// ownSecrets are the values ownConnection leaves out, by field.
func ownSecrets(m *Module, conn map[string]any) map[string]string {
	out := secretFields(m, conn)
	for _, f := range m.Connection.Fields {
		if v, ok := conn[f.Key]; ok && v != nil && masking.SecretShaped(f.Key) {
			out[f.Key] = scalarText(v)
		}
	}
	return out
}

// invokeOwn runs op, an action the user added.
func (d *Declarative) invokeOwn(ctx context.Context, op *contract.Action, call Call) (map[string]any, error) {
	official := d.m.Official()
	base := d.newRun(call.Connection, map[string]any{}, call.IdempotencyKey, false)
	var tag [16]byte
	_, _ = rand.Read(tag[:])
	own := &ownRun{op: op, base: base, refused: signingHeaders(official), scrubber: scrubber{
		tag: hex.EncodeToString(tag[:]), inputOnly: true, secrets: ownSecrets(official, base.conn), signIn: map[string]bool{}}}
	input, err := own.hideOpened(call.Input, call.Opened) // builds the scrubber too
	if err != nil {
		return nil, err
	}
	own.buildScrubber()
	if d.seen != nil {
		own.forms = newOwnForms(op, call.Input)
	}
	r := &declRun{d: d, conn: ownConnection(official, base.conn), input: input, vars: map[string]any{},
		resps: map[string]any{}, call: base.call, requests: base.requests, own: own}
	out, err := r.perform(ctx, op)
	if err != nil {
		return nil, own.scrubError(err)
	}
	if own.forms != nil {
		if run, ok := own.forms.done(); ok {
			d.seen(call.Action, run)
		}
	}
	return own.hide(out), nil
}

// module is the run that evaluates what the integration declares: r itself, or for an added action
// the integration's part of the run.
func (r *declRun) module() *declRun {
	if r.own != nil {
		return r.own.base
	}
	return r
}

// prepareOwn connects and signs in as the integration, and gives the action's run the address.
func (r *declRun) prepareOwn(ctx context.Context) error {
	b := r.own.base
	if err := b.prepare(ctx); err != nil {
		return err
	}
	r.client, r.base = b.client, b.base
	return nil
}

// allows refuses a request an added action may not send: one that changes something from an action
// that says it only reads, or one with a header that signs in or says how the request travels.
// CheckAction refuses the same before the action is kept.
func (o *ownRun) allows(req contract.Request, path string) error {
	if m := strings.ToUpper(req.Method); o.op.ReadOnly && !readMethod(m) {
		return invalidf("the action says it only reads, and a %s request can change something", m)
	}
	for name := range req.Headers {
		if signs(o.refused, name) {
			return invalidf("an added action cannot set the header %s", name)
		}
	}
	if strings.Contains(path, "@"+o.tag) {
		return invalidf("an added action cannot put a secret in a request's address")
	}
	return nil
}

// readMethod says a request with the method only reads. No method means GET.
func readMethod(m string) bool { return m == "" || m == http.MethodGet || m == http.MethodHead }

// signingHeaders are the headers no added action may set on m, lower case: those that sign in or
// say how a request travels, those some servers read as another method, and those the integration
// sets itself.
func signingHeaders(m *Module) map[string]bool {
	out := maps.Clone(methodOverride)
	for _, h := range refusedHeaders {
		out[h] = true
	}
	for _, h := range []string{"authorization", "proxy-authorization", "proxy-connection", "cookie", "forwarded",
		"x-forwarded-for", "x-forwarded-host", "x-forwarded-proto", "x-original-url", "x-rewrite-url"} {
		out[h] = true
	}
	for h := range m.Headers {
		out[strings.ToLower(h)] = true
	}
	for _, a := range m.Auth {
		if a.Header != "" {
			out[strings.ToLower(a.Header)] = true
		}
		for h := range a.Headers {
			out[strings.ToLower(h)] = true
		}
	}
	return out
}

// signs says name is one of the refused headers, or one a proxy reads.
func signs(refused map[string]bool, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return refused[name] || strings.HasPrefix(name, "proxy-") || strings.HasPrefix(name, "x-forwarded-")
}

// answer is a response as the action sees it: without the connection's secrets, what the sign-in
// added to the request, and the cookies the system sets.
func (o *ownRun) answer(parsed map[string]any) map[string]any {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.learnSignIn(o.base)
	if hs, ok := parsed["headers"].(map[string]any); ok {
		delete(hs, "set-cookie")
	}
	out, _ := o.scrubValue(parsed).(map[string]any)
	return out
}

// hide is v without the secrets.
func (o *ownRun) hide(v map[string]any) map[string]any {
	o.mu.Lock()
	defer o.mu.Unlock()
	out, _ := o.scrubValue(v).(map[string]any)
	return out
}

func (o *ownRun) scrubError(err error) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	var e *Error
	if !errors.As(err, &e) {
		return errors.New(o.scrubText(err.Error()))
	}
	clean := *e
	clean.Message, clean.Detail, clean.refused = o.scrubText(e.Message), o.scrubText(e.Detail), nil
	return &clean
}

// withoutHidden is the query q without the values that were taken out of an answer: a next page's
// address may repeat the sign-in, which the request gets again when it is signed.
func (o *ownRun) withoutHidden(q url.Values) string {
	for k, vs := range q {
		q[k] = slices.DeleteFunc(vs, func(v string) bool { return v == signInHidden || secretHidden.MatchString(v) })
	}
	return encodeQuery(q)
}

// fillText fills in the input's opened secrets that an added action placed in s.
func (r *declRun) fillText(s string) (string, error) {
	if r.own == nil {
		return s, nil
	}
	return r.own.fill(s)
}

// fillValue is fillText for every string in v.
func (r *declRun) fillValue(v any) (any, error) {
	if r.own == nil {
		return v, nil
	}
	return r.own.fillValueIn(v)
}
