// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// MaxResponseBytes is the largest response body the HTTP connector reads.
const MaxResponseBytes = 4 << 20

// HTTP makes one request against the API a connection names. Requests stay on the connection's
// base_url, never follow redirects, and verify TLS unless the connection turns that off.
type HTTP struct {
	// Dial opens connections; NewHTTP gives GuardedDial, which refuses link-local and metadata
	// addresses and keeps to the owner's egress allowlist.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// NewHTTP returns the HTTP connector with the guarded dialer.
func NewHTTP() HTTP {
	return HTTP{Dial: GuardedDial}
}

// ReadsOnly says a request with GET or HEAD (or no method, which means GET) only reads, unless
// it carries a header that asks the server to treat it as another method.
func (HTTP) ReadsOnly(action string, input map[string]any) bool {
	if action != "request" {
		return false
	}
	if hs, ok := input["headers"].(map[string]any); ok {
		for k := range hs {
			if methodOverride[strings.ToLower(strings.TrimSpace(k))] {
				return false
			}
		}
	}
	m := strings.ToUpper(strings.TrimSpace(str(input["method"])))
	return m == "" || m == "GET" || m == "HEAD"
}

// methodOverride are the headers some servers read as the request's real method.
var methodOverride = map[string]bool{
	"x-http-method-override": true, "x-http-method": true, "x-method-override": true,
}

// InputSchema describes the input of request. The reads half takes GET and HEAD, the other half
// the methods that change the target.
func (HTTP) InputSchema(action string, reads bool) map[string]any {
	if action != "request" {
		return nil
	}
	text := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	props := map[string]any{
		"path": text("the path, relative to the connection's base URL, such as /tickets"),
		"query": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"},
			"description": "query parameters, by name"},
		"headers": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"},
			"description": "extra request headers, by name"},
		"fail_on_error": map[string]any{"type": "boolean",
			"description": "fail the call when the target answers 4xx or 5xx (default: return the answer)"},
	}
	required := []string{"path"}
	if reads {
		props["method"] = map[string]any{"type": "string", "enum": []string{"GET", "HEAD"}, "default": "GET",
			"description": "the request method"}
	} else {
		props["method"] = map[string]any{"type": "string", "enum": []string{"POST", "PUT", "PATCH", "DELETE"},
			"description": "the request method"}
		props["json"] = map[string]any{"type": []string{"object", "array"}, "description": "the request body, sent as JSON"}
		props["body"] = text("a raw request body, sent when json is not given")
		required = []string{"method", "path"}
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}

// publicOnly is set once at start-up, before any action runs (SetPublicEgressOnly).
var publicOnly atomic.Bool

// SetPublicEgressOnly makes every guarded dialer also refuse private, loopback and shared
// (carrier-grade NAT) addresses. It is for an agent that runs next to a control plane serving
// several organisations: its actions must not reach that deployment's own network.
func SetPublicEgressOnly(on bool) { publicOnly.Store(on) }

var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// PublicAddr tells whether ip is an address the public-egress-only lock lets an action reach:
// not private, loopback or shared (carrier-grade NAT).
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return !ip.IsPrivate() && !ip.IsLoopback() && !sharedRange.Contains(ip)
}

// GuardedDialer returns a dialer that refuses addresses an action must never reach: link-local
// ranges, which hold cloud metadata services, and unspecified addresses. With
// SetPublicEgressOnly it refuses private, loopback and shared addresses as well. It vets the
// address actually connected to, after DNS.
func GuardedDialer() *net.Dialer {
	return &net.Dialer{
		Timeout: 15 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil {
				return err
			}
			ip = ip.Unmap()
			if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() ||
				ip == netip.MustParseAddr("fd00:ec2::254") {
				return fmt.Errorf("the address %s is not one an action may reach", ip)
			}
			if publicOnly.Load() && !PublicAddr(ip) {
				return fmt.Errorf("the address %s is private, and this agent reaches public addresses only", ip)
			}
			return nil
		},
	}
}

// httpFields are the connection fields the HTTP connector reads; base_url is required.
var httpFields = []string{"base_url", "api_key", "api_key_header", "auth_type", "password", "token", "username", "verify_tls"}

func (HTTP) Manifest() Manifest {
	return Manifest{Key: "http", Version: "1.0.0", Actions: []Action{{Key: "request"}}, Fields: httpFields, Required: httpFields[:1], Text: GenericText}
}

var methods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true,
	"DELETE": true, "HEAD": true}

func (h HTTP) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	if call.Action != "request" {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "unknown action %q", call.Action)
	}
	conn := call.Connection
	target, err := scopedURL(str(conn["base_url"]), str(call.Input["path"]))
	if err != nil {
		return nil, err
	}
	if q, ok := call.Input["query"].(map[string]any); ok && len(q) > 0 {
		values := target.Query()
		for k, v := range q {
			values.Set(k, fmt.Sprint(v))
		}
		target.RawQuery = values.Encode()
	}
	method := strings.ToUpper(str(call.Input["method"]))
	if method == "" {
		method = "GET"
	}
	if !methods[method] {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "method %q is not allowed", method)
	}

	var body io.Reader
	contentType := ""
	if j, ok := call.Input["json"]; ok && j != nil {
		raw, err := json.Marshal(j)
		if err != nil {
			return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "json body: %v", err)
		}
		body, contentType = bytes.NewReader(raw), "application/json"
	} else if b, ok := call.Input["body"].(string); ok {
		body = strings.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if hs, ok := call.Input["headers"].(map[string]any); ok {
		for k, v := range hs {
			req.Header.Set(k, fmt.Sprint(v))
		}
	}
	if call.IdempotencyKey != "" && method != "GET" && method != "HEAD" {
		req.Header.Set("Idempotency-Key", call.IdempotencyKey)
	}
	if err := authorize(req, conn); err != nil {
		return nil, err
	}

	verify := true
	if v, ok := conn["verify_tls"].(bool); ok {
		verify = v
	}
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         h.Dial,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !verify}, //nolint:gosec // the connection's explicit choice
			TLSHandshakeTimeout: 15 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "%s %s: %v", method, target.Redacted(), unwrap(err))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_TRANSIENT, "reading the response: %v", err)
	}
	if len(raw) > MaxResponseBytes {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "the response is larger than %d bytes", MaxResponseBytes)
	}

	headers := map[string]any{}
	for k := range resp.Header {
		headers[strings.ToLower(k)] = resp.Header.Get(k)
	}
	out := map[string]any{
		"status":  resp.StatusCode,
		"ok":      resp.StatusCode >= 200 && resp.StatusCode < 300,
		"headers": headers,
	}
	var parsed any
	if len(raw) > 0 && json.Unmarshal(raw, &parsed) == nil {
		out["json"] = parsed
	} else if len(raw) > 0 {
		out["text"] = string(raw)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		e := Errorf(agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED, "HTTP 429 from %s", target.Host)
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			e.RetryAfter = time.Duration(s) * time.Second
		}
		return nil, e
	}
	if failOnError(call.Input) && !out["ok"].(bool) {
		return nil, statusError(method, target, resp.StatusCode, raw)
	}
	return out, nil
}

// failOnError reports whether the step asked for an error answer (4xx/5xx) to fail it. Absent
// means no: steps written before the input existed keep reading `ok` and `status` themselves.
func failOnError(input map[string]any) bool {
	v, _ := input["fail_on_error"].(bool)
	return v
}

// statusErrorBody is how much of an error answer's body the failure quotes.
const statusErrorBody = 300

// statusError is the failure for an error answer: the status and the start of the body, which is
// where an API says why. A 5xx is the server's trouble and may pass, so it is transient; another
// 4xx (429 is handled before) will answer the same next time, so it is permanent, with refused
// credentials as a permission error. A 3xx is not followed, so it is permanent too.
func statusError(method string, target *url.URL, status int, raw []byte) *Error {
	code := agentv2.ErrorCode_ERROR_CODE_PERMANENT
	switch {
	case status >= 500:
		code = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
	case status == http.StatusUnauthorized || status == http.StatusForbidden ||
		status == http.StatusProxyAuthRequired:
		code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
	}
	msg := fmt.Sprintf("%s %s answered HTTP %d", method, target.Redacted(), status)
	if text := strings.Join(strings.Fields(string(raw)), " "); text != "" {
		if r := []rune(text); len(r) > statusErrorBody {
			text = string(r[:statusErrorBody]) + "…"
		}
		msg += ": " + text
	}
	return Errorf(code, "%s", msg)
}

// Test sends a GET to the connection's base_url, signed as every request is. Any answer shows the
// server is reachable, except a refusal of the credentials (401, 403, 407) and a server error
// (5xx). Another 4xx passes: many APIs answer 404 at their base.
func (h HTTP) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	out, err := h.Invoke(ctx, Call{Action: "request", Connection: conn, Input: map[string]any{"method": "GET"}})
	if err != nil {
		return nil, err
	}
	status, _ := out["status"].(int)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden ||
		status == http.StatusProxyAuthRequired:
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED,
			"the server refused the credentials (HTTP %d)", status)
	case status >= 500:
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "the server answered HTTP %d", status)
	}
	base, _ := url.Parse(str(conn["base_url"]))
	out = map[string]any{"ok": true, "status": status, "url": base.Redacted()}
	return withChecks(out, httpChecks(base, conn), nil), nil
}

// httpChecks reports what the test reached and, when the connection signs requests, how.
func httpChecks(base *url.URL, conn map[string]any) []any {
	secure := "without encryption"
	if base.Scheme == "https" {
		secure = "over an encrypted connection"
	}
	checks := []any{check("reach", "Reached "+base.Hostname(), secure)}
	how := ""
	switch str(conn["auth_type"]) {
	case "bearer":
		how = "with a bearer token"
	case "basic":
		how = "with a user name and password"
		if user := str(conn["username"]); user != "" {
			how += " as " + user
		}
	case "api_key":
		how = "with an API key"
	}
	if how != "" {
		checks = append(checks, check("sign_in", "Signed in", how))
	}
	return checks
}

func scopedURL(base, path string) (*url.URL, error) {
	b, err := url.Parse(base)
	if err != nil || (b.Scheme != "http" && b.Scheme != "https") || b.Host == "" {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT,
			"the connection's base_url must be an absolute http(s) URL")
	}
	p, err := url.Parse(path)
	if err != nil || p.Scheme != "" || p.Host != "" || strings.HasPrefix(path, "//") {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT,
			"path %q must be relative to the connection's base_url", path)
	}
	root := *b
	if !strings.HasSuffix(root.Path, "/") {
		root.Path += "/"
	}
	t := root.ResolveReference(&url.URL{Path: strings.TrimPrefix(p.Path, "/"), RawQuery: p.RawQuery})
	if t.Scheme != b.Scheme || t.Host != b.Host {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT,
			"the request would leave the connection's base_url")
	}
	return t, nil
}

func authorize(req *http.Request, conn map[string]any) error {
	switch str(conn["auth_type"]) {
	case "", "none":
	case "bearer":
		req.Header.Set("Authorization", "Bearer "+str(conn["token"]))
	case "basic":
		creds := str(conn["username"]) + ":" + str(conn["password"])
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(creds)))
	case "api_key":
		header := str(conn["api_key_header"])
		if header == "" {
			header = "X-API-Key"
		}
		req.Header.Set(header, str(conn["api_key"]))
	default:
		return Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "unknown auth_type %q", conn["auth_type"])
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// unwrap drops the URL that *url.Error repeats, keeping the cause.
func unwrap(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// Poll is the generic REST poll: GET the config's `url` on the connection, take the list at
// `list_path` (dotted; the whole body if empty) and report the items whose `cursor_field` (default
// `id`) sorts after the cursor as text, oldest first. That suits increasing ids and ISO 8601 times.
func (h HTTP) Poll(ctx context.Context, conn map[string]any, q PollQuery) (map[string]any, error) {
	if q.Trigger != "poll" {
		return nil, invalidf("unknown trigger %q", q.Trigger)
	}
	field := str(q.Config["cursor_field"])
	if field == "" {
		field = "id"
	}
	out, err := h.Invoke(ctx, Call{Action: "request", Connection: conn,
		Input: map[string]any{"method": "GET", "path": str(q.Config["url"]), "query": q.Config["query"]}})
	if err != nil {
		return nil, err
	}
	if out["ok"] != true {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_TRANSIENT, "the poll's GET answered HTTP %v", out["status"])
	}
	list := out["json"]
	if path := str(q.Config["list_path"]); path != "" {
		for _, part := range strings.Split(path, ".") {
			m, _ := list.(map[string]any)
			list = m[part]
		}
	}
	items, listFound := list.([]any)
	type event struct {
		key  string
		item any
	}
	var newer []event
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok || m[field] == nil {
			continue
		}
		if key := scalarText(m[field]); key > q.Cursor {
			newer = append(newer, event{key, it})
		}
	}
	slices.SortStableFunc(newer, func(a, b event) int { return strings.Compare(a.key, b.key) })
	events, cursor, more := []any{}, q.Cursor, false
	if q.Cursor == "" {
		if len(newer) > 0 {
			cursor = newer[len(newer)-1].key
		}
		// What someone setting the trigger up needs to see that it is right: whether list_path
		// led to a list, how many items it holds, how many carry the cursor field, and the first
		// item's field names. Names and counts only, never values.
		fields := []string{}
		if len(items) > 0 {
			if first, ok := items[0].(map[string]any); ok {
				for k := range first {
					fields = append(fields, k)
				}
				slices.Sort(fields)
			}
		}
		return map[string]any{"events": events, "cursor": cursor, "has_more": false,
			"list_found": listFound, "found": len(items), "matched": len(newer), "fields": fields}, nil
	}
	limit := q.MaxEvents
	if limit <= 0 {
		limit = 100
	}
	if len(newer) > limit {
		newer, more = newer[:limit], true
	}
	for _, e := range newer {
		events = append(events, e.item)
		cursor = e.key
	}
	return map[string]any{"events": events, "cursor": cursor, "has_more": more}, nil
}
