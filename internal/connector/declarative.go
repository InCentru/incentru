// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"cel.dev/cel-go/ext"

	"github.com/InCentru/incentru/contract"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// A declarative connector is a manifest: how to authenticate, which requests each action makes and
// how its output is built from their responses. Expressions in a manifest are CEL, over:
//
//   - conn: the connection's config, its secrets resolved, with each connection field's default
//     (or null) beneath it;
//   - input: the action's input, with the action's defaults beneath it;
//   - v: the action's vars, evaluated in order;
//   - r: the responses so far, by request name: {status, body, headers}, header names lower case;
//   - call: {idempotency_key}, the step's key (the same on every delivery of the step), or a random
//     one when the task has none: for targets that deduplicate by a client-chosen id.
//
// Requests stay on the connection's base URL and go through the guarded dialer; redirects are not
// followed. A response that is not a success, and not one the request allows, fails the action
// with an error typed by its status.

// The declarative language's types live in package contract, with the rest of the module
// contract.
type (
	DeclCheck = contract.Check
	DeclAuth  = contract.Auth
	DeclOp    = contract.Action
	DeclVar   = contract.Var
	DeclReq   = contract.Request
)

// Declarative is a connector run from a declarative module.
type Declarative struct {
	m      *Module
	client func(t clientTLS, timeout time.Duration) (*http.Client, error)
	// sleep waits before a request is tried again.
	sleep func(ctx context.Context, d time.Duration) error
	// seen is told what the runs of the actions the user added were made of, or is nil.
	seen Seen
}

// clientTLS is how a connection's TLS is set up: whether to verify the target's certificate, the
// CA to verify it with, and the client certificate and key to present (all PEM).
type clientTLS struct {
	verify        bool
	ca, cert, key string
}

// LoadDeclarative returns the declarative connectors of the modules compiled into incentru.
func LoadDeclarative() ([]Connector, error) {
	ms, err := bundled()
	if err != nil {
		return nil, err
	}
	var out []Connector
	for _, m := range ms {
		if m.TheKind() != contract.KindDeclarative {
			continue
		}
		d, err := newDeclarative(m)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.Key, err)
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Connector) int { return strings.Compare(a.Manifest().Key, b.Manifest().Key) })
	return out, nil
}

// NewDeclarative parses a declarative module's connector.json and compiles every expression in
// it.
func NewDeclarative(raw []byte) (*Declarative, error) {
	m, err := contract.Parse(raw)
	if err != nil {
		return nil, err
	}
	return newDeclarative(m)
}

func newDeclarative(m *Module) (*Declarative, error) {
	if m.BaseURL == "" || m.TheKind() != contract.KindDeclarative {
		return nil, errors.New("a declarative module needs a key and a base_url")
	}
	return compileDeclarative(m)
}

// compileDeclarative compiles the module's expressions into an engine, whatever its kind: a wasm
// module's connection-level request keys run on it too.
func compileDeclarative(m *Module) (*Declarative, error) {
	for _, expr := range expressions(m) {
		if _, err := program(expr); err != nil {
			return nil, fmt.Errorf("expression %q: %w", expr, err)
		}
	}
	return declarativeOf(m), nil
}

// declarativeOf is the engine of a module whose expressions are known to compile.
func declarativeOf(m *Module) *Declarative {
	return &Declarative{m: m, client: guardedClient, sleep: sleepCtx}
}

// Module is the module the connector runs from.
func (d *Declarative) Module() *Module { return d.m }

// InputSchema is the action's input_schema from the module.
func (d *Declarative) InputSchema(action string, _ bool) map[string]any {
	return d.m.InputSchema(action)
}

func expressions(m *Module) []string {
	var out []string
	add := func(xs ...string) {
		for _, x := range xs {
			if x != "" {
				out = append(out, x)
			}
		}
	}
	checks := func(cs []DeclCheck) {
		for _, c := range cs {
			add(c.If, c.Error)
		}
	}
	request := func(r DeclReq) {
		add(r.When, r.Path, r.JSON, r.OKIf, r.Body, r.ForEach)
		checks(r.After)
		for _, m := range []map[string]string{r.Query, r.Headers, r.Form, r.SignInWith} {
			for _, x := range m {
				add(x)
			}
		}
		for _, p := range r.Multipart {
			add(p.Value, p.Filename)
		}
		if p := r.Paginate; p != nil {
			add(p.Items, p.Next, p.Size, p.Limit, p.StopIf)
		}
	}
	add(m.BaseURL, m.TimeoutS, m.VerifyTLS, m.CACert, m.ClientCert, m.ClientKey, m.ErrorMessage)
	if m.Retry != nil {
		add(m.Retry.WaitS)
	}
	checks(m.Checks)
	for _, h := range m.Headers {
		add(h)
	}
	for _, a := range m.Auth {
		add(a.When, a.Value, a.Username, a.Password, a.TokenURL, a.ClientID, a.ClientSecret, a.Scope,
			a.ServiceAccount, a.Subject, a.Error, a.RefreshToken, a.Key, a.Message, a.AccessKeyID,
			a.SecretAccessKey, a.SessionToken, a.Region, a.Service, a.Token, a.ExpiresS)
		for _, h := range a.Headers {
			add(h)
		}
		if a.Login != nil {
			request(*a.Login)
		}
	}
	ops := []*DeclOp{m.Test, m.Discover, m.Classify, m.Search}
	for _, op := range m.Actions {
		ops = append(ops, op)
	}
	for _, op := range ops {
		if op == nil {
			continue
		}
		checks(op.Checks)
		add(op.Output)
		if p := op.Preview; p != nil {
			add(p.Input, p.Target, p.Rows)
		}
		for _, s := range op.Says {
			add(s.If)
		}
		for _, v := range op.Vars {
			add(v.Expr)
		}
		for _, r := range op.Requests {
			request(r)
		}
	}
	return out
}

func (d *Declarative) Manifest() Manifest { return ManifestOf(d.m) }

// requiredCheck matches a check that is exactly !present(conn.x): x is a required field.
var requiredCheck = regexp.MustCompile(`^\s*!\s*present\(conn\.([A-Za-z_][A-Za-z0-9_]*)\)\s*$`)

// connRef matches a read of a connection field in an expression.
var connRef = regexp.MustCompile(`\bconn(?:\.([A-Za-z_][A-Za-z0-9_]*)|\["([A-Za-z0-9_]+)"\])`)

// Supports says whether the manifest has the operation: "test", "discover", "classify" or
// "search".
func (d *Declarative) Supports(op string) bool {
	switch op {
	case "test":
		return d.m.Test != nil
	case "discover":
		return d.m.Discover != nil
	case "classify":
		return d.m.Classify != nil
	case "search":
		return d.m.Search != nil
	}
	return false
}

func (d *Declarative) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	op, ok := d.m.Actions[call.Action]
	if !ok {
		return nil, invalidf("unknown action %q", call.Action)
	}
	if op.Own {
		return d.invokeOwn(ctx, op, call)
	}
	return d.run(ctx, op, call.Connection, call.Input, call.IdempotencyKey)
}

func (d *Declarative) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	return d.runTest(ctx, conn)
}

func (d *Declarative) Discover(ctx context.Context, conn map[string]any) (map[string]any, error) {
	return d.run(ctx, d.m.Discover, conn, map[string]any{}, "")
}

// FieldClasses runs the module's classify section and returns the fields it lists, by
// lower-case name. A field listed twice keeps its first entry, made stricter by the second's class.
func (d *Declarative) FieldClasses(ctx context.Context, conn map[string]any) (map[string]FieldClass, error) {
	out, err := d.run(ctx, d.m.Classify, conn, map[string]any{}, "")
	if err != nil {
		return nil, err
	}
	return fieldClassesOf(out), nil
}

// fieldClassesOf reads a classify operation's output, {"fields": [...]}: each field's class,
// kind and reason, the strictest class where a name is there twice.
func fieldClassesOf(out map[string]any) map[string]FieldClass {
	fields, _ := out["fields"].([]any)
	classes := make(map[string]FieldClass, len(fields))
	for _, f := range fields {
		m, _ := f.(map[string]any)
		name := strings.ToLower(strings.TrimSpace(str(m["name"])))
		if name == "" {
			continue
		}
		fc := FieldClass{Class: str(m["class"]), Why: str(m["why"]), Kind: str(m["kind"]),
			Type: str(m["type"]), Description: str(m["description"])}
		if fc.Class != "" && !slices.Contains(FieldClassNames, fc.Class) {
			fc.Class, fc.Why = "", ""
		}
		if fc.Kind != "" && !slices.Contains(placeholderKinds, fc.Kind) {
			fc.Kind = ""
		}
		if have, ok := classes[name]; ok {
			if fc.Class != "" && (have.Class == "" || classRank[fc.Class] < classRank[have.Class]) {
				have.Class, have.Why = fc.Class, fc.Why
			}
			if have.Kind == "" {
				have.Kind = fc.Kind
			}
			classes[name] = have
			continue
		}
		classes[name] = fc
	}
	return classes
}

// placeholderKinds are the kinds a schema may give a field's placeholder.
var placeholderKinds = []string{"email", "phone", "name", "group", "id", "value"}

// classRank orders the classes strictest first.
var classRank = map[string]int{"credential": 0, "personal": 1, "identifier": 2, "text": 3, "organisational": 4}

func (d *Declarative) Search(ctx context.Context, conn map[string]any, q Query) (map[string]any, error) {
	in := map[string]any{"query": strings.TrimSpace(q.Text), "limit": float64(q.Limit), "entity": q.Entity}
	return d.run(ctx, d.m.Search, conn, in, "")
}

// --- running an operation -----------------------------------------------------------------------

type declRun struct {
	d      *Declarative
	conn   map[string]any
	input  map[string]any
	vars   map[string]any
	resps  map[string]any
	call   map[string]any
	client *http.Client
	base   *url.URL
	// cert and key are the client certificate and key the connection presents, or empty.
	cert, key string
	// auth authenticates a request; reauth, when the auth rule can, signs in again and replaces
	// it. authGen counts the renewals, so that concurrent 401s sign in again once.
	authMu  sync.Mutex
	auth    signFunc
	reauth  func(context.Context) error
	authGen atomic.Int64
	// requests counts the HTTP requests the run has sent, those of its requests' own sign-ins
	// included.
	requests *atomic.Int64
	// claims are the access token's claims, read for a connection test only: the test reports what
	// the token's roles allow. Never verified and never used to decide what the connector does.
	claims map[string]any
	// test says the run is a connection test.
	test bool
	// own is set while the run is of an action the user added (see own.go).
	own *ownRun
}

func (r *declRun) activation(extra map[string]any) map[string]any {
	token := r.claims
	if token == nil {
		token = map[string]any{}
	}
	act := map[string]any{"conn": r.conn, "input": r.input, "v": r.vars, "r": r.resps, "call": r.call, "token": token}
	for k, v := range extra {
		act[k] = v
	}
	return act
}

func (r *declRun) eval(expr string, extra map[string]any) (any, error) {
	return evaluate(expr, r.activation(extra))
}

func (r *declRun) evalString(expr string) (string, error) {
	return r.evalStringIn(expr, nil)
}

// evalStringIn evaluates expr to a string with extra bound.
func (r *declRun) evalStringIn(expr string, extra map[string]any) (string, error) {
	v, err := r.eval(expr, extra)
	if err != nil {
		return "", err
	}
	if v == nil {
		return "", nil
	}
	if s, ok := v.(string); ok {
		return s, nil
	}
	return scalarText(v), nil
}

func withDefaults(defaults, values map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range defaults {
		out[k] = v
	}
	for k, v := range values {
		if v != nil {
			out[k] = v
		} else if _, ok := out[k]; !ok {
			out[k] = nil
		}
	}
	return out
}

func (d *Declarative) manifestError(err error) *Error {
	return Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the %s connector's manifest failed: %v", d.m.Key, err)
}

func (d *Declarative) run(ctx context.Context, op *DeclOp, conn, input map[string]any, key string) (map[string]any, error) {
	return d.runOp(ctx, op, conn, input, key, false)
}

// runTest runs the test operation, whose expressions may also read the access token's claims as
// token.
func (d *Declarative) runTest(ctx context.Context, conn map[string]any) (map[string]any, error) {
	return d.runOp(ctx, d.m.Test, conn, map[string]any{}, "", true)
}

func (d *Declarative) runOp(ctx context.Context, op *DeclOp, conn, input map[string]any, key string, test bool) (map[string]any, error) {
	if op == nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: "the " + d.m.Key + " connector does not support this"}
	}
	return d.newRun(conn, input, key, test).perform(ctx, op)
}

// newRun is a run of one operation on conn, with the connection's defaults filled in.
func (d *Declarative) newRun(conn, input map[string]any, key string, test bool) *declRun {
	if key == "" {
		var b [16]byte
		_, _ = rand.Read(b[:])
		key = fmt.Sprintf("%x", b)
	}
	return &declRun{d: d, input: input, conn: withDefaults(d.m.ConnectionDefaults(), conn), vars: map[string]any{},
		resps: map[string]any{}, call: map[string]any{"idempotency_key": key}, test: test,
		requests: new(atomic.Int64)}
}

// perform runs op: its checks and vars, its requests in order, and its output.
func (r *declRun) perform(ctx context.Context, op *DeclOp) (map[string]any, error) {
	d := r.d
	r.input = withDefaults(op.Defaults, r.input)
	for _, name := range op.Require {
		switch v := r.input[name].(type) {
		case float64, int, int64:
			continue
		case string:
			if s := strings.TrimSpace(v); s != "" {
				r.input[name] = s
				continue
			}
		}
		return nil, invalidf("%q is required and must be a non-empty string or a number", name)
	}
	if err := r.module().check(d.m.Checks, false); err != nil {
		return nil, err
	}
	if err := r.check(op.Checks, false); err != nil {
		return nil, err
	}
	for _, v := range op.Vars {
		val, err := r.eval(v.Expr, nil)
		if err != nil {
			return nil, d.manifestError(err)
		}
		r.vars[v.Name] = val
	}
	if len(op.Requests) > 0 {
		// When every request signs in by itself, the run needs no sign-in of its own, so a refused
		// one is known by its request.
		prepare := r.connect
		if slices.ContainsFunc(op.Requests, func(q DeclReq) bool { return q.SignInWith == nil }) {
			prepare = r.prepare
		}
		if err := prepare(ctx); err != nil {
			return nil, err
		}
	}
	for i, req := range op.Requests {
		if err := r.send(ctx, req, i); err != nil {
			return nil, err
		}
	}
	out, err := r.eval(op.Output, nil)
	if err != nil {
		return nil, d.manifestError(err)
	}
	obj, ok := out.(map[string]any)
	if !ok {
		return nil, d.manifestError(errors.New("the output is not an object"))
	}
	return obj, nil
}

func (r *declRun) check(checks []DeclCheck, after bool) error {
	for _, c := range checks {
		hit, err := r.eval(c.If, nil)
		if err != nil {
			return r.d.manifestError(err)
		}
		if hit != true {
			continue
		}
		msg, err := r.evalString(c.Error)
		if err != nil {
			return r.d.manifestError(err)
		}
		e := invalidf("%s", msg)
		if code, ok := moduleCodes[c.Code]; ok {
			e.Code = code
		}
		if after {
			// A check after the request can quote the answer, so its text is the target's.
			e.Message, e.Detail = r.d.m.Name+" answered with an error", KeepDetail(msg)
		}
		return e
	}
	return nil
}

// prepare connects the run and signs it in.
func (r *declRun) prepare(ctx context.Context) error {
	if r.own != nil {
		return r.prepareOwn(ctx)
	}
	if err := r.connect(ctx); err != nil {
		return err
	}
	return r.authenticate(ctx)
}

// connect works out the base URL and makes the HTTP client.
func (r *declRun) connect(context.Context) error {
	m := r.d.m
	base, err := r.evalString(m.BaseURL)
	if err != nil {
		return r.d.manifestError(err)
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return invalidf("the connection does not give a usable %s address", m.Name)
	}
	r.base = u
	timeout := 30.0
	if m.TimeoutS != "" {
		if v, err := r.eval(m.TimeoutS, nil); err == nil {
			if f, ok := toFloat(v); ok && f > 0 {
				timeout = min(f, 300)
			}
		}
	}
	verify := true
	if m.VerifyTLS != "" {
		if v, err := r.eval(m.VerifyTLS, nil); err == nil && v == false {
			verify = false
		}
	}
	t := clientTLS{verify: verify}
	if m.CACert != "" {
		t.ca, _ = r.evalString(m.CACert)
	}
	if m.ClientCert != "" || m.ClientKey != "" {
		cert, err1 := r.evalString(m.ClientCert)
		key, err2 := r.evalString(m.ClientKey)
		if err := errors.Join(err1, err2); err != nil {
			return r.d.manifestError(err)
		}
		t.cert, t.key = cert, key
		r.cert, r.key = cert, key
	}
	r.client, err = r.d.client(t, time.Duration(timeout*float64(time.Second)))
	return err
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

// scalarText is a value as a query parameter or header: whole numbers without a decimal point.
func scalarText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return fmt.Sprint(v)
}

// scoped joins a path onto the base URL and refuses one that would leave it.
func (r *declRun) scoped(path string) (*url.URL, error) {
	p, err := url.Parse(path)
	if err != nil || p.Scheme != "" || p.Host != "" || strings.HasPrefix(path, "//") {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "the request path %q is not relative", path)
	}
	root := *r.base
	if p.Path != "" { // an empty path is the base itself
		// Joined escaped, so that an encoded slash in the base or the path stays one.
		root.Path = strings.TrimSuffix(root.Path, "/") + "/" + strings.TrimPrefix(p.Path, "/")
		root.RawPath = strings.TrimSuffix(r.base.EscapedPath(), "/") + "/" + strings.TrimPrefix(p.EscapedPath(), "/")
	}
	root.RawQuery = p.RawQuery
	// A dot segment, even percent-encoded, would climb out; an encoded slash keeps a value one segment.
	dots := slices.ContainsFunc(strings.Split(p.EscapedPath(), "/"), func(s string) bool {
		u, err := url.PathUnescape(s)
		return err != nil || u == "." || u == ".."
	})
	if dots || root.Host != r.base.Host || root.Scheme != r.base.Scheme ||
		!strings.HasPrefix(root.Path, strings.TrimSuffix(r.base.Path, "/")) {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "the request would leave the %s API", r.d.m.Name)
	}
	return &root, nil
}

// encodeQuery is url.Values.Encode, but keeps the `$` of OData's parameter names ($top, $filter).
func encodeQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		name := strings.ReplaceAll(url.QueryEscape(k), "%24", "$")
		for _, v := range q[k] {
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(name + "=" + url.QueryEscape(v))
		}
	}
	return b.String()
}

// readResponse reads a response's status, headers and body. format says how to read the body:
// "json" (or empty) parses JSON and keeps any other body as a string, "xml" parses XML (see
// xmlValue) and "text" keeps the body as a string.
func readResponse(resp *http.Response, format string) (map[string]any, error) {
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_TRANSIENT, Message: "reading the response failed: " + err.Error()}
	}
	if len(raw) > MaxResponseBytes {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "the response is larger than %d bytes", MaxResponseBytes)
	}
	headers := map[string]any{}
	for k, v := range resp.Header {
		headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	var body any
	// Some APIs (Microsoft Graph's $count) start a plain-text body with a UTF-8 byte order mark.
	if trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))); len(trimmed) > 0 {
		switch format {
		case "text":
			body = string(raw)
		case "xml":
			if v, err := xmlValue(trimmed); err == nil {
				body = v
			} else {
				body = string(raw)
			}
		default:
			if err := json.Unmarshal(trimmed, &body); err != nil {
				body = string(raw)
			}
		}
	}
	return map[string]any{"status": float64(resp.StatusCode), "body": body, "headers": headers}, nil
}

// httpError types a failed response by its status.
func httpError(status int, h http.Header, msg string) *Error {
	e := &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: msg}
	switch {
	case status == 400 || status == 422:
		e.Code = agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT
	case status == 401 || status == 403:
		e.Code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
	case status == 404:
		e.Code = agentv2.ErrorCode_ERROR_CODE_NOT_FOUND
	case status == 409:
		e.Code = agentv2.ErrorCode_ERROR_CODE_CONFLICT
	case status == 429:
		e.Code = agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED
		if d, ok := retryAfter(h); ok {
			e.RetryAfter = d
		}
	case status >= 500:
		e.Code = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
	}
	return e
}

// SignInClient is the HTTP client that signs a person in to a system of module m with a
// connection's settings: it keeps to the owner's egress locks, checks the certificate as the
// connection says and follows no redirects.
func SignInClient(m *Module, conn map[string]any, timeout time.Duration) (*http.Client, error) {
	r := &declRun{d: &Declarative{m: m}, conn: conn}
	t := clientTLS{verify: true}
	if m.VerifyTLS != "" {
		if v, err := r.eval(m.VerifyTLS, nil); err == nil && v == false {
			t.verify = false
		}
	}
	if m.CACert != "" {
		t.ca, _ = r.evalString(m.CACert)
	}
	return guardedClient(t, timeout)
}

func guardedClient(t clientTLS, timeout time.Duration) (*http.Client, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !t.verify} // an operator's explicit choice
	if strings.TrimSpace(t.ca) != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(t.ca)) {
			return nil, invalidf("the connection's ca_cert holds no PEM certificate")
		}
		cfg.RootCAs = pool
	}
	if strings.TrimSpace(t.cert) != "" || strings.TrimSpace(t.key) != "" {
		pair, err := tls.X509KeyPair([]byte(t.cert), []byte(t.key))
		if err != nil {
			return nil, invalidf("the connection's client certificate and key are not a PEM certificate and its private key")
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	transport := &http.Transport{DialContext: GuardedDial, TLSClientConfig: cfg,
		ForceAttemptHTTP2: true, TLSHandshakeTimeout: 15 * time.Second}
	return &http.Client{Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

// --- authentication -----------------------------------------------------------------------------

type cachedToken struct {
	token   string
	expires time.Time
}

var tokenCache sync.Map // signInKey of the grant → cachedToken

// signInKey is the key a sign-in's result is kept under: a hash of everything the sign-in sends that
// says who signs in, the connection's client certificate included, so that a connection never gets
// what another one's credentials were given. Each part is hashed with its length, so that text moved
// from one part to the next gives another key.
func (r *declRun) signInKey(parts ...string) string {
	h := sha256.New()
	for _, p := range append(parts, r.cert, r.key) {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return string(h.Sum(nil))
}

// tokenClaims reads a JWT's payload without checking its signature; nil when the token is not a
// JWT.
func tokenClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var claims map[string]any
	if json.Unmarshal(raw, &claims) != nil {
		return nil
	}
	return claims
}

// refreshTokens maps a refresh token a target replaced, by the sha256 of its token endpoint, client
// and value, to the token that replaced it, while incentru runs. The latest token of a chain has
// no entry.
var refreshTokens sync.Map

// refreshLocks holds one lock per token endpoint and client (lockRefresh).
var refreshLocks sync.Map

// refreshKey is the key of refresh token t for endpoint, a token endpoint and client.
func refreshKey(endpoint, t string) string {
	sum := sha256.Sum256([]byte(endpoint + "\x00" + t))
	return string(sum[:])
}

// latestRefreshToken follows the replacements of t to the token a target expects now.
func latestRefreshToken(endpoint, t string) string {
	for range 64 { // longer than any chain: the entries never form a cycle
		next, ok := refreshTokens.Load(refreshKey(endpoint, t))
		if !ok {
			break
		}
		t = next.(string)
	}
	return t
}

// replaceRefreshToken records that next replaced old; next is the latest of its chain again.
func replaceRefreshToken(endpoint, old, next string) {
	refreshTokens.Store(refreshKey(endpoint, old), next)
	refreshTokens.Delete(refreshKey(endpoint, next))
}

// lockRefresh waits until no other run refreshes a token at endpoint, a token endpoint and
// client, and returns the way to let go. A target that rotates refresh tokens refuses a token sent
// twice, and may revoke every token issued from it.
func lockRefresh(ctx context.Context, endpoint string) (func(), error) {
	v, _ := refreshLocks.LoadOrStore(refreshKey(endpoint, ""), make(chan struct{}, 1))
	held := v.(chan struct{})
	select {
	case held <- struct{}{}:
		return func() { <-held }, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// token gets an access token for an oauth2 or jwt_bearer rule, from the cache unless fresh.
func (r *declRun) token(ctx context.Context, a DeclAuth, fresh bool) (string, error) {
	tokenURL, err := r.evalString(a.TokenURL)
	if err != nil {
		return "", r.d.manifestError(err)
	}
	form := url.Values{}
	var basicID, basicSecret string
	field := func(expr string) (string, error) {
		if expr == "" {
			return "", nil
		}
		return r.evalString(expr)
	}
	scope, err := field(a.Scope)
	if err != nil {
		return "", r.d.manifestError(err)
	}
	if scope != "" {
		form.Set("scope", scope)
	}
	switch a.Type {
	case "jwt_bearer":
		key, err := field(a.ServiceAccount)
		if err != nil {
			return "", r.d.manifestError(err)
		}
		subject, err := field(a.Subject)
		if err != nil {
			return "", r.d.manifestError(err)
		}
		assertion, aud, err := serviceAccountAssertion(key, subject, scope, tokenURL)
		if err != nil {
			return "", err
		}
		tokenURL = aud
		form.Del("scope")
		form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
		form.Set("assertion", assertion)
	default:
		id, err1 := field(a.ClientID)
		secret, err2 := field(a.ClientSecret)
		if err := errors.Join(err1, err2); err != nil {
			return "", r.d.manifestError(err)
		}
		if a.Type == "oauth2_refresh_token" {
			given, err := field(a.RefreshToken)
			if err != nil {
				return "", r.d.manifestError(err)
			}
			form.Set("grant_type", "refresh_token")
			form.Set("refresh_token", given)
		} else if a.Type == "oauth2_password" {
			user, err1 := field(a.Username)
			pass, err2 := field(a.Password)
			if err := errors.Join(err1, err2); err != nil {
				return "", r.d.manifestError(err)
			}
			form.Set("grant_type", "password")
			form.Set("username", user)
			form.Set("password", pass)
		} else {
			form.Set("grant_type", "client_credentials")
		}
		if a.ClientAuth == "basic" {
			basicID, basicSecret = id, secret
		} else {
			if id != "" {
				form.Set("client_id", id)
			}
			if secret != "" {
				form.Set("client_secret", secret)
			}
		}
	}
	u, err := url.Parse(tokenURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", invalidf("the %s token endpoint is not a usable address", r.d.m.Name)
	}
	var given, endpoint string // the refresh token the connection gives; its endpoint and client
	if a.Type == "oauth2_refresh_token" {
		endpoint = tokenURL + "\x00" + form.Get("client_id") + "\x00" + basicID
		unlock, err := lockRefresh(ctx, endpoint)
		if err != nil {
			return "", &Error{Code: agentv2.ErrorCode_ERROR_CODE_TRANSIENT, NoSideEffects: true,
				Message: r.d.m.Name + " auth stopped while another sign-in was running"}
		}
		defer unlock()
		given = form.Get("refresh_token")
		form.Set("refresh_token", latestRefreshToken(endpoint, given))
	}
	// The cache key holds the refresh token sent, the latest one, so that a connection that gives an
	// earlier token shares the access token the latest one was traded for.
	key := func() string {
		return r.signInKey(tokenURL, form.Encode(), basicID, basicSecret)
	}
	cacheKey := key()
	if fresh {
		tokenCache.Delete(cacheKey)
	}
	if c, ok := tokenCache.Load(cacheKey); ok && time.Now().Before(c.(cachedToken).expires) {
		return c.(cachedToken).token, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", r.d.manifestError(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if basicID != "" {
		req.SetBasicAuth(url.QueryEscape(basicID), url.QueryEscape(basicSecret))
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: fmt.Sprintf("%s auth request failed: %v", r.d.m.Name, unwrap(err))}
	}
	parsed, err := readResponse(resp, "")
	if err != nil {
		return "", err
	}
	body, _ := parsed["body"].(map[string]any)
	if resp.StatusCode >= 300 {
		detail := ""
		if body != nil {
			for _, k := range []string{"error_description", "errorSummary", "error"} {
				if s, ok := body[k].(string); ok && s != "" {
					detail = s
					break
				}
			}
		}
		e := httpError(resp.StatusCode, resp.Header, r.d.m.Name+" auth failed: HTTP "+strconv.Itoa(resp.StatusCode))
		if detail != "" {
			e.Message, e.Detail = r.d.m.Name+" auth failed", KeepDetail(detail)
		}
		if resp.StatusCode == 400 {
			e.Code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED // a refused grant
		}
		if refusedStatus(resp.StatusCode) {
			e.refused = parsed
		}
		e.NoSideEffects = true
		return "", e
	}
	token, _ := body["access_token"].(string)
	if token == "" {
		return "", Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "%s auth returned no access_token", r.d.m.Name)
	}
	if next, _ := body["refresh_token"].(string); given != "" && next != "" && next != form.Get("refresh_token") {
		sent := form.Get("refresh_token")
		replaceRefreshToken(endpoint, sent, next)
		form.Set("refresh_token", next)
		cacheKey = key()
		if keep := rotation(ctx); keep != nil {
			replaced := []string{given}
			if sent != given {
				replaced = append(replaced, sent)
			}
			keep(replaced, next)
		}
	}
	ttl := 300.0
	if f, ok := toFloat(body["expires_in"]); ok && f > 0 {
		ttl = f
	}
	// Renewed a minute early, or a quarter of its life early for a short-lived one (Keycloak's
	// admin tokens last 60 s).
	life := time.Duration((ttl - min(60, ttl/4)) * float64(time.Second))
	tokenCache.Store(cacheKey, cachedToken{token, time.Now().Add(life)})
	return token, nil
}

// serviceAccountAssertion signs an RFC 7523 assertion with a Google-style service account key.
// It returns the assertion and the token endpoint it is for.
func serviceAccountAssertion(keyJSON, subject, scope, fallbackURL string) (string, string, error) {
	var key struct {
		ClientEmail  string `json:"client_email"`
		PrivateKey   string `json:"private_key"`
		PrivateKeyID string `json:"private_key_id"`
		TokenURI     string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(keyJSON), &key); err != nil || key.ClientEmail == "" || key.PrivateKey == "" {
		return "", "", invalidf("the service account key is not a service account JSON key")
	}
	block, _ := pem.Decode([]byte(key.PrivateKey))
	if block == nil {
		return "", "", invalidf("the service account key holds no private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		parsed, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	}
	priv, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok {
		return "", "", invalidf("the service account's private key is not an RSA key")
	}
	aud := key.TokenURI
	if aud == "" {
		aud = fallbackURL
	}
	now := time.Now().Unix()
	claims := map[string]any{"iss": key.ClientEmail, "scope": scope, "aud": aud, "iat": now, "exp": now + 3600}
	if subject != "" {
		claims["sub"] = subject
	}
	header := map[string]any{"alg": "RS256", "typ": "JWT"}
	if key.PrivateKeyID != "" {
		header["kid"] = key.PrivateKeyID
	}
	enc := func(v any) string {
		raw, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	signing := enc(header) + "." + enc(claims)
	digest := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		return "", "", Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "cannot sign the service account assertion")
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), aud, nil
}

// --- expressions --------------------------------------------------------------------------------

var (
	celEnv     *cel.Env
	celOnce    sync.Once
	celErr     error
	celProgs   sync.Map // expression → cel.Program
	linkNextRe = regexp.MustCompile(`<([^>]+)>;\s*rel="?next"?`)
)

func env() (*cel.Env, error) {
	celOnce.Do(func() {
		dyn := cel.DynType
		celEnv, celErr = cel.NewEnv(
			cel.Variable("conn", cel.MapType(cel.StringType, dyn)),
			cel.Variable("input", cel.MapType(cel.StringType, dyn)),
			cel.Variable("v", cel.MapType(cel.StringType, dyn)),
			cel.Variable("r", cel.MapType(cel.StringType, dyn)),
			cel.Variable("body", dyn),
			cel.Variable("resp", dyn),
			cel.Variable("call", cel.MapType(cel.StringType, dyn)),
			cel.Variable("token", cel.MapType(cel.StringType, dyn)),
			cel.Variable("page", cel.MapType(cel.StringType, dyn)),
			cel.Variable("item", dyn),
			cel.Variable("before", dyn),
			cel.Variable("index", cel.IntType),
			cel.Variable("req", cel.MapType(cel.StringType, dyn)),
			cel.Variable("sig", cel.MapType(cel.StringType, dyn)),
			cel.Variable("session", cel.MapType(cel.StringType, dyn)),
			// row, out and group are an index section's: a listed item, an action's output and
			// the group whose members are listed.
			cel.Variable("row", dyn),
			cel.Variable("out", dyn),
			// q is the text an index entry's find looks for.
			cel.Variable("q", cel.StringType),
			// id and value are the thing an index entry's set changes and what it sets.
			cel.Variable("id", cel.StringType),
			cel.Variable("value", cel.StringType),
			cel.Variable("group", cel.MapType(cel.StringType, dyn)),
			// steps is a task's: each earlier step's {ok, ran, out}.
			cel.Variable("steps", cel.MapType(cel.StringType, dyn)),
			cel.Lib(routineLib{}),
			cel.Lib(helperLib{}),
		)
	})
	return celEnv, celErr
}

var regexps sync.Map // pattern → *regexp.Regexp

func cachedRegexp(pattern string) (*regexp.Regexp, error) {
	if re, ok := regexps.Load(pattern); ok {
		return re.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	regexps.Store(pattern, re)
	return re, nil
}

func textOf(v ref.Val) string {
	switch x := v.(type) {
	case types.String:
		return string(x)
	case types.Null:
		return ""
	}
	return scalarText(native(v))
}

// lookup follows a dotted path through maps, giving def where anything on the way is missing.
func lookup(obj ref.Val, path string, def ref.Val) ref.Val {
	cur := obj
	for part := range strings.SplitSeq(path, ".") {
		m, ok := cur.(traits.Mapper)
		if !ok {
			return def
		}
		v, ok := m.Find(types.String(part))
		if !ok || v == nil || v == types.NullValue {
			return def
		}
		cur = v
	}
	return types.DefaultTypeAdapter.NativeToValue(native(cur))
}

// listSortCost is the cost of sort() and sortBy(): about n log n comparisons of two items each, and
// building the result. cel-go's own count is for comparing every pair, which its sort does not do.
// Computing the keys of sortBy() is counted apart from this.
func listSortCost(args []ref.Val, _ ref.Val) *uint64 {
	n := cost.ActualSize(args[0])
	total := cost.SafeAdd(cost.CallCost, cost.ListCreateBaseCost, cost.SafeMultiply(n, 2*uint64(bits.Len64(n))))
	return &total
}

// sortCosts gives listSortCost to the sorts of every type that can be sorted.
var sortCosts = func() cel.ProgramOption {
	var trackers []cost.TrackerOption
	for _, t := range []*cel.Type{
		cel.IntType, cel.UintType, cel.DoubleType, cel.BoolType,
		cel.DurationType, cel.TimestampType, cel.StringType, cel.BytesType,
	} {
		prefix := "list_" + t.TypeName()
		trackers = append(trackers,
			cost.OverloadTracker(prefix+"_sort", listSortCost),
			cost.OverloadTracker(prefix+"_sortByAssociatedKeys", listSortCost),
		)
	}
	return cel.CostTrackerOptions(trackers...)
}()

func program(expr string) (cel.Program, error) {
	if p, ok := celProgs.Load(expr); ok {
		return p.(cel.Program), nil
	}
	e, err := env()
	if err != nil {
		return nil, err
	}
	ast, iss := e.Compile(expr)
	if iss.Err() != nil {
		return nil, iss.Err()
	}
	p, err := e.Program(ast, cel.CostLimit(1_000_000), sortCosts)
	if err != nil {
		return nil, err
	}
	celProgs.Store(expr, p)
	return p, nil
}

func evaluate(expr string, act map[string]any) (any, error) {
	p, err := program(expr)
	if err != nil {
		return nil, err
	}
	return evalProgram(p, act)
}

func evalProgram(p cel.Program, act map[string]any) (any, error) {
	out, _, err := p.Eval(act)
	if err != nil {
		return nil, err
	}
	return native(out), nil
}

// native turns a CEL value into plain Go values: maps, lists, strings, float64, bools and nil.
func native(v ref.Val) any {
	switch x := v.(type) {
	case nil, types.Null:
		return nil
	case types.Bool:
		return bool(x)
	case types.Int:
		return float64(x)
	case types.Uint:
		return float64(x)
	case types.Double:
		return float64(x)
	case types.String:
		return string(x)
	case types.Bytes:
		return base64.StdEncoding.EncodeToString(x)
	case traits.Mapper:
		out := map[string]any{}
		it := x.Iterator()
		for it.HasNext() == types.True {
			k := it.Next()
			out[textOf(k)] = native(x.Get(k))
		}
		return out
	case traits.Lister:
		out := []any{}
		it := x.Iterator()
		for it.HasNext() == types.True {
			out = append(out, native(it.Next()))
		}
		return out
	}
	if n, ok := v.Value().(string); ok {
		return n
	}
	return v.Value()
}

// RequiredInput names the inputs action of c needs: a declarative action's Require, or an added
// one's. It is nil for a built-in connector's own actions.
func RequiredInput(c Connector, action string) []string {
	m := ModuleOf(c)
	if m == nil {
		return nil
	}
	_, written := c.(*Declarative)
	if op := m.Actions[action]; op != nil && (written || op.Own) {
		return op.Require
	}
	return nil
}

// helperLib holds the functions every expression of a module can call. They work on their
// arguments alone.
type helperLib struct{}

func (helperLib) ProgramOptions() []cel.ProgramOption { return nil }

func (helperLib) CompileOptions() []cel.EnvOption {
	dyn := cel.DynType
	return []cel.EnvOption{
		cel.Function("asList", cel.Overload("aslist_dyn", []*cel.Type{dyn}, cel.ListType(dyn),
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				switch x := native(v).(type) {
				case nil:
					return types.DefaultTypeAdapter.NativeToValue([]any{})
				case []any:
					return v
				default:
					return types.DefaultTypeAdapter.NativeToValue([]any{x})
				}
			}))),
		cel.OptionalTypes(),
		ext.Strings(), ext.Lists(), ext.Bindings(), ext.Encoders(), ext.Math(),
		cel.Function("seg", cel.Overload("seg_dyn", []*cel.Type{dyn}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				return types.String(strings.ReplaceAll(url.PathEscape(textOf(v)), "%40", "@"))
			}))),
		cel.Function("get", cel.Overload("get_dyn_string", []*cel.Type{dyn, cel.StringType}, dyn,
			cel.BinaryBinding(func(obj, path ref.Val) ref.Val { return lookup(obj, string(path.(types.String)), types.NullValue) })),
			cel.Overload("get_dyn_string_dyn", []*cel.Type{dyn, cel.StringType, dyn}, dyn,
				cel.FunctionBinding(func(args ...ref.Val) ref.Val {
					return lookup(args[0], string(args[1].(types.String)), args[2])
				}))),
		cel.Function("text", cel.Overload("text_dyn", []*cel.Type{dyn}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val { return types.String(textOf(v)) }))),
		cel.Function("present", cel.Overload("present_dyn", []*cel.Type{dyn}, cel.BoolType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				switch x := v.(type) {
				case types.Null:
					return types.False
				case types.String:
					return types.Bool(strings.TrimSpace(string(x)) != "")
				case traits.Sizer:
					return types.Bool(x.Size().(types.Int) > 0)
				}
				return types.True
			}))),
		cel.Function("first", cel.Overload("first_list", []*cel.Type{cel.ListType(dyn)}, dyn,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				// The first value that is present: not null, not an empty string.
				it := v.(traits.Lister).Iterator()
				for it.HasNext() == types.True {
					x := it.Next()
					if s, ok := x.(types.String); ok && strings.TrimSpace(string(s)) == "" {
						continue
					}
					if _, null := x.(types.Null); !null {
						return x
					}
				}
				return types.NullValue
			}))),
		cel.Function("linkNext", cel.Overload("linknext_dyn_string", []*cel.Type{dyn, cel.StringType}, dyn,
			cel.BinaryBinding(func(resp, param ref.Val) ref.Val {
				link := textOf(lookup(resp, "headers.link", types.String("")))
				m := linkNextRe.FindStringSubmatch(link)
				if m == nil {
					return types.NullValue
				}
				u, err := url.Parse(m[1])
				if err != nil || u.Query().Get(string(param.(types.String))) == "" {
					return types.NullValue
				}
				return types.String(u.Query().Get(string(param.(types.String))))
			}))),
		cel.Function("merge", cel.Overload("merge_map_map", []*cel.Type{dyn, dyn}, dyn,
			cel.BinaryBinding(func(a, b ref.Val) ref.Val {
				out := map[string]any{}
				for _, m := range []ref.Val{a, b} {
					if n, ok := native(m).(map[string]any); ok {
						for k, v := range n {
							out[k] = v
						}
					}
				}
				return types.DefaultTypeAdapter.NativeToValue(out)
			}))),
		cel.Function("compact", cel.Overload("compact_dyn", []*cel.Type{dyn}, dyn,
			cel.UnaryBinding(func(a ref.Val) ref.Val {
				// The object without its null members.
				out := map[string]any{}
				if n, ok := native(a).(map[string]any); ok {
					for k, v := range n {
						if v != nil {
							out[k] = v
						}
					}
				}
				return types.DefaultTypeAdapter.NativeToValue(out)
			}))),
		cel.Function("walk", cel.Overload("walk_dyn_string", []*cel.Type{dyn, cel.StringType}, dyn,
			cel.BinaryBinding(func(list, key ref.Val) ref.Val {
				// Every object in a tree, depth first, its children under key.
				var out []any
				var visit func(any, int)
				visit = func(v any, depth int) {
					items, _ := v.([]any)
					for _, it := range items {
						m, ok := it.(map[string]any)
						if !ok || depth > 32 {
							continue
						}
						out = append(out, m)
						visit(m[string(key.(types.String))], depth+1)
					}
				}
				visit(native(list), 0)
				if out == nil {
					out = []any{}
				}
				return types.DefaultTypeAdapter.NativeToValue(out)
			}))),
		cel.Function("objects", cel.Overload("objects_dyn", []*cel.Type{dyn}, cel.ListType(dyn),
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				// The objects in a list; anything else gives an empty list.
				out := []any{}
				list, _ := native(v).([]any)
				for _, x := range list {
					if m, ok := x.(map[string]any); ok {
						out = append(out, m)
					}
				}
				return types.DefaultTypeAdapter.NativeToValue(out)
			}))),
		cel.Function("obj", cel.Overload("obj_dyn", []*cel.Type{dyn}, dyn,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				// The value if it is an object, else an empty object.
				if m, ok := native(v).(map[string]any); ok {
					return types.DefaultTypeAdapter.NativeToValue(m)
				}
				return types.DefaultTypeAdapter.NativeToValue(map[string]any{})
			}))),
		cel.Function("joinPresent", cel.Overload("joinpresent_list_string", []*cel.Type{cel.ListType(dyn), cel.StringType}, cel.StringType,
			cel.BinaryBinding(func(list, sep ref.Val) ref.Val {
				// The present values, as text, joined.
				var parts []string
				items, _ := native(list).([]any)
				for _, x := range items {
					if t := strings.TrimSpace(scalarText(x)); x != nil && t != "" {
						parts = append(parts, scalarText(x))
					}
				}
				return types.String(strings.Join(parts, string(sep.(types.String))))
			}))),
		cel.Function("trimRight", cel.Overload("trimright_string_string", []*cel.Type{cel.StringType, cel.StringType}, cel.StringType,
			cel.BinaryBinding(func(s, cut ref.Val) ref.Val {
				return types.String(strings.TrimRight(string(s.(types.String)), string(cut.(types.String))))
			}))),
		cel.Function("odataQuote", cel.Overload("odataquote_string", []*cel.Type{cel.StringType}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				return types.String(strings.ReplaceAll(string(v.(types.String)), "'", "''"))
			}))),
		cel.Function("toJSON", cel.Overload("tojson_dyn", []*cel.Type{dyn}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				raw, err := json.Marshal(native(v))
				if err != nil {
					return types.NewErr("toJSON: %v", err)
				}
				return types.String(raw)
			}))),
		cel.Function("uniqueBy", cel.Overload("uniqueby_list_string", []*cel.Type{cel.ListType(dyn), cel.StringType}, cel.ListType(dyn),
			cel.BinaryBinding(func(list, key ref.Val) ref.Val {
				// The objects with a present key, the first of each value kept.
				seen := map[string]bool{}
				out := []any{}
				items, _ := native(list).([]any)
				for _, x := range items {
					m, ok := x.(map[string]any)
					if !ok {
						continue
					}
					k, ok := m[string(key.(types.String))]
					if !ok || k == nil || k == "" || seen[scalarText(k)] {
						continue
					}
					seen[scalarText(k)] = true
					out = append(out, m)
				}
				return types.DefaultTypeAdapter.NativeToValue(out)
			}))),
		cel.Function("regexReplace", cel.Overload("regexreplace_string_string_string", []*cel.Type{cel.StringType, cel.StringType, cel.StringType}, cel.StringType,
			cel.FunctionBinding(func(args ...ref.Val) ref.Val {
				re, err := cachedRegexp(string(args[1].(types.String)))
				if err != nil {
					return types.NewErr("regexReplace: %v", err)
				}
				return types.String(re.ReplaceAllLiteralString(string(args[0].(types.String)), string(args[2].(types.String))))
			}))),
		cel.Function("htmlText", cel.Overload("htmltext_string", []*cel.Type{cel.StringType}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				return types.String(htmlText(string(v.(types.String))))
			}))),
		// textPart(text, part, size) is {'text', 'part', 'more'}: part number part of text
		// cut into parts of at most size characters.
		cel.Function("textPart", cel.Overload("textpart_string_int_int", []*cel.Type{cel.StringType, cel.IntType, cel.IntType}, dyn,
			cel.FunctionBinding(func(args ...ref.Val) ref.Val {
				part := int(args[1].(types.Int))
				text, more, err := textPart(string(args[0].(types.String)), part, int(args[2].(types.Int)))
				if err != nil {
					return types.NewErr("%v", err)
				}
				return types.DefaultTypeAdapter.NativeToValue(map[string]any{"text": text, "part": int64(part), "more": more})
			}))),
		cel.Function("truthy", cel.Overload("truthy_dyn", []*cel.Type{dyn}, cel.BoolType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				// Python's bool(): null, false, zero and empty values are false.
				switch x := native(v).(type) {
				case nil:
					return types.False
				case bool:
					return types.Bool(x)
				case float64:
					return types.Bool(x != 0)
				case string:
					return types.Bool(x != "")
				case []any:
					return types.Bool(len(x) > 0)
				case map[string]any:
					return types.Bool(len(x) > 0)
				}
				return types.True
			}))),
		cel.Function("origin", cel.Overload("origin_string", []*cel.Type{cel.StringType}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				u, err := url.Parse(string(v.(types.String)))
				if err != nil || u.Host == "" {
					return v
				}
				return types.String(u.Scheme + "://" + u.Host)
			}))),
		cel.Function("host", cel.Overload("host_string", []*cel.Type{cel.StringType}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				u, err := url.Parse(string(v.(types.String)))
				if err != nil || u.Host == "" {
					return v
				}
				return types.String(u.Host)
			}))),
		// probe(key, ok, yes, no, fix, actions) is a connection-test permission check: the
		// title is yes or no by ok, fix is kept only when ok is false.
		cel.Function("probe", cel.Overload("probe_check",
			[]*cel.Type{cel.StringType, cel.BoolType, cel.StringType, cel.StringType, cel.StringType, cel.ListType(cel.StringType)}, dyn,
			cel.FunctionBinding(func(args ...ref.Val) ref.Val {
				var actions []string
				for _, a := range native(args[5]).([]any) {
					actions = append(actions, a.(string))
				}
				return types.DefaultTypeAdapter.NativeToValue(probe(textOf(args[0]), boolp(bool(args[1].(types.Bool))),
					textOf(args[2]), textOf(args[3]), "", textOf(args[4]), actions...))
			}))),
	}
}
