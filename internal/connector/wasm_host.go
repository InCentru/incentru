// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/proto/agentv2"
)

// Limits of the host API on one request.
const (
	// maxWasmBody is the largest request body a module may send.
	maxWasmBody = 16 << 20
)

// secretRef matches a secret placeholder: {{secret.<field>@<tag>}} or {{secret.input.<name>@<tag>}},
// either with |base64 before the @. The tag is the call's secret_tag: a placeholder with another
// tag, or none, is text like any other. Text a model writes into the input, or an API returns, can
// therefore never make the host fill in a secret: only the module, which got the tag from the
// host, can name one.
var secretRef = regexp.MustCompile(`\{\{secret\.([A-Za-z0-9_.~-]+?)(\|base64)?@([0-9a-f]{32})\}\}`)

// refusedHeaders are headers a module may not set: the host sets them, or they would change how
// the request travels.
var refusedHeaders = []string{"host", "content-length", "transfer-encoding", "connection", "upgrade", "te", "trailer"}

// methodRE is an HTTP method a module may send.
var methodRE = regexp.MustCompile(`^[A-Z]{3,10}$`)

// wasmHost is the host side of one call: it sends the module's requests, fills in its secrets and
// scrubs them from everything the module sees and says.
type wasmHost struct {
	w        *Wasm
	run      *declRun
	readOnly bool
	prepared bool
	// scrubber holds the call's secrets, and the secret_tag a placeholder must carry to be filled in.
	scrubber
	// fatal is a failure of the host's own that ends the call whatever the module answers, such as
	// a failed sign-in.
	fatal error
}

func newWasmHost(w *Wasm, conn map[string]any, c wasmCall) *wasmHost {
	var tag [16]byte
	_, _ = rand.Read(tag[:])
	h := &wasmHost{w: w, readOnly: c.readOnly, scrubber: scrubber{secrets: secretFields(w.m.Official(), conn),
		tag: hex.EncodeToString(tag[:]), signIn: map[string]bool{}}}
	h.run = &declRun{d: w.engine, conn: conn, input: c.input, vars: map[string]any{}, resps: map[string]any{},
		call: map[string]any{"idempotency_key": c.key}, test: c.op == "test", requests: new(atomic.Int64)}
	h.buildScrubber()
	return h
}

func pointerTokens(p string) []string {
	if !strings.HasPrefix(p, "/") {
		return nil
	}
	parts := strings.Split(p[1:], "/")
	for i, s := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return parts
}

// atPointer replaces the value at tokens in root with set and returns the value it held.
func atPointer(root any, tokens []string, set any) (any, bool) {
	for i, t := range tokens {
		last := i == len(tokens)-1
		switch node := root.(type) {
		case map[string]any:
			v, ok := node[t]
			if !ok {
				return nil, false
			}
			if last {
				node[t] = set
				return v, true
			}
			root = v
		case []any:
			n, err := strconv.Atoi(t)
			if err != nil || n < 0 || n >= len(node) {
				return nil, false
			}
			if last {
				v := node[n]
				node[n] = set
				return v, true
			}
			root = node[n]
		default:
			return nil, false
		}
	}
	return nil, false
}

// wasmRequest is a request a module hands the host.
type wasmRequest struct {
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Query       map[string]any    `json:"query"`
	Headers     map[string]string `json:"headers"`
	Body        *string           `json:"body"`
	BodyBase64  string            `json:"body_base64"`
	JSON        any               `json:"json"`
	Form        map[string]string `json:"form"`
	ContentType string            `json:"content_type"`
	Auth        *bool             `json:"auth"`
}

func hostError(code, format string, args ...any) []byte {
	out, _ := json.Marshal(map[string]any{"error": map[string]any{"code": code, "message": fmt.Sprintf(format, args...)}})
	return out
}

// Request sends one request of the module's and answers with the response, scrubbed.
func (h *wasmHost) Request(ctx context.Context, raw []byte) []byte {
	var req wasmRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return hostError("invalid", "the request does not decode: %v", err)
	}
	b, sign, refusal := h.build(req)
	if refusal != nil {
		return refusal
	}
	if !h.prepared {
		if h.w.m.BaseURL == "" {
			return hostError("refused", "the module declares no base_url, so it sends no requests")
		}
		if err := h.run.prepare(ctx); err != nil {
			h.fatal = err
			return hostError("refused", "the connection does not work: %s", h.scrubText(err.Error()))
		}
		h.prepared = true
	}
	u, err := h.run.scoped(req.Path)
	if err != nil {
		return hostError("refused", "%s", err.Error())
	}
	if len(req.Query) > 0 {
		q := u.Query()
		for k, v := range req.Query {
			switch x := v.(type) {
			case []any:
				for _, item := range x {
					s, err := h.fill(scalarText(item))
					if err != nil {
						return hostError("invalid", "query %q: %v", k, err)
					}
					q.Add(k, s)
				}
			default:
				s, err := h.fill(scalarText(x))
				if err != nil {
					return hostError("invalid", "query %q: %v", k, err)
				}
				q.Add(k, s)
			}
		}
		u.RawQuery = encodeQuery(q)
	}
	b.url = u
	if h.run.requests.Load() >= maxRunRequests {
		return hostError("limit", "the call would send more than %d requests", maxRunRequests)
	}
	var by *declRun
	if sign {
		by = h.run
	}
	parsed, _, err := h.run.do(ctx, b, "text", by)
	if sign {
		h.learnSignIn(h.run)
	}
	if err != nil {
		code := "unreachable"
		var e *Error
		if errors.As(err, &e) {
			switch e.Code {
			case agentv2.ErrorCode_ERROR_CODE_TIMEOUT:
				code = "timeout"
			case agentv2.ErrorCode_ERROR_CODE_PERMANENT, agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED:
				code = "limit"
			}
		}
		return hostError(code, "%s", h.scrubText(err.Error()))
	}
	headers := map[string]string{}
	if hs, ok := parsed["headers"].(map[string]any); ok {
		for k, v := range hs {
			headers[k] = h.scrubText(scalarText(v))
		}
	}
	out := map[string]any{"status": parsed["status"], "headers": headers}
	if body, ok := parsed["body"].(string); ok {
		body = h.scrubText(body)
		if utf8.ValidString(body) {
			out["body"] = body
		} else {
			out["body_base64"] = base64.StdEncoding.EncodeToString([]byte(body))
		}
	}
	answer, _ := json.Marshal(out)
	return answer
}

// build checks a request and makes it ready to send, all but its URL. A refusal is the answer to
// give the module.
func (h *wasmHost) build(req wasmRequest) (*built, bool, []byte) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !methodRE.MatchString(method) {
		return nil, false, hostError("invalid", "%q is not an HTTP method", req.Method)
	}
	if h.readOnly && method != http.MethodGet && method != http.MethodHead {
		return nil, false, hostError("refused", "a %s request changes data, and this call only reads: declare the action a change (read_only false) to send it", method)
	}
	if strings.Contains(req.Path, "{{") {
		return nil, false, hostError("invalid", "a secret is not allowed in the path")
	}
	bodies := 0
	for _, set := range []bool{req.Body != nil, req.BodyBase64 != "", req.JSON != nil, req.Form != nil} {
		if set {
			bodies++
		}
	}
	if bodies > 1 {
		return nil, false, hostError("invalid", "give one of body, body_base64, json and form")
	}
	b := &built{method: method, path: req.Path, headers: http.Header{}, contentType: req.ContentType}
	for k, v := range req.Headers {
		lower := strings.ToLower(k)
		if slices.Contains(refusedHeaders, lower) || strings.HasPrefix(lower, "proxy-") {
			return nil, false, hostError("refused", "the header %s is the host's to set", k)
		}
		filled, err := h.fill(v)
		if err != nil {
			return nil, false, hostError("invalid", "header %s: %v", k, err)
		}
		b.headers[http.CanonicalHeaderKey(k)] = []string{filled}
	}
	var err error
	switch {
	case req.Body != nil:
		var s string
		if s, err = h.fill(*req.Body); err == nil {
			b.body = []byte(s)
		}
	case req.BodyBase64 != "":
		b.body, err = base64.StdEncoding.DecodeString(req.BodyBase64)
	case req.JSON != nil:
		var v any
		if v, err = h.fillValueIn(req.JSON); err == nil {
			b.body, err = json.Marshal(v)
		}
		if b.contentType == "" {
			b.contentType = "application/json"
		}
	case req.Form != nil:
		form := url.Values{}
		for k, v := range req.Form {
			var s string
			if s, err = h.fill(v); err != nil {
				break
			}
			form.Set(k, s)
		}
		b.body = []byte(form.Encode())
		if b.contentType == "" {
			b.contentType = "application/x-www-form-urlencoded"
		}
	}
	if err != nil {
		return nil, false, hostError("invalid", "the body: %v", err)
	}
	if len(b.body) > maxWasmBody {
		return nil, false, hostError("limit", "the body is larger than %d bytes", maxWasmBody)
	}
	return b, req.Auth == nil || *req.Auth, nil
}

// Log writes a module's log line to the local log, scrubbed. It never reaches a model or the cloud.
func (h *wasmHost) Log(level int, msg string, count int64) {
	lv := []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}[min(max(level, 0), 3)]
	slog.Default().Log(context.Background(), lv, "connector log", "connector", h.w.m.Key,
		"message", h.scrubText(msg), "count", count)
}
