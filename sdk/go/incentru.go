// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package incentru writes incentru connectors in Go, compiled to WebAssembly.
//
// A connector is a main package that registers its handlers in init and has an empty main:
//
//	func init() {
//		incentru.Action("list_tickets", listTickets)
//		incentru.Test(test)
//	}
//
//	func main() {}
//
// Build it as a WebAssembly library:
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -trimpath -ldflags=-s -o connector.wasm .
//
// incentru runs the module in a sandbox. Its only way out is the host: Send makes an HTTP request
// to the connection's API, which the host checks, signs and sends, and Secret names a secret the
// host fills in, so the module never sees one.
package incentru

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// HostVersion is the host API version this package is built for. Name it in connector.json as
// "host".
const HostVersion = 1

// Error codes a handler may answer with. incentru maps them to its own error codes.
const (
	CodeInvalidInput     = "invalid_input"
	CodeNotFound         = "not_found"
	CodePermissionDenied = "permission_denied"
	CodeConflict         = "conflict"
	CodeRateLimited      = "rate_limited"
	CodeUnreachable      = "unreachable"
	CodeTimeout          = "timeout"
	CodeTransient        = "transient"
	CodePermanent        = "permanent"
)

// Error is a failure a handler answers with.
type Error struct {
	Code    string
	Message string
	// RetryAfter is how long to wait before trying again, for CodeRateLimited.
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Errorf makes an *Error with code and a formatted message.
func Errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Call is one call of a handler.
type Call struct {
	// Action is the action's key, for an action.
	Action string
	// Input is the action's input.
	Input map[string]any
	// Connection holds the connection's fields that are not secret.
	Connection map[string]any
	// IdempotencyKey is the same for every try of the same action.
	IdempotencyKey string
	// Now is when incentru made the call.
	Now time.Time

	rawInput json.RawMessage
}

// String is the input value key as a string, trimmed, or "" when it is not a string.
func (c *Call) String(key string) string {
	s, _ := c.Input[key].(string)
	return strings.TrimSpace(s)
}

// Config is the connection field key as a string, or "" when it is not a string.
func (c *Call) Config(key string) string {
	s, _ := c.Connection[key].(string)
	return s
}

// Decode decodes the input into v, as encoding/json would.
func (c *Call) Decode(v any) error {
	if len(c.rawInput) == 0 {
		return json.Unmarshal([]byte("{}"), v)
	}
	if err := json.Unmarshal(c.rawInput, v); err != nil {
		return Errorf(CodeInvalidInput, "the input does not fit: %v", err)
	}
	return nil
}

// Query is a search.
type Query struct {
	Entity string
	Text   string
	Limit  int
}

// PollQuery asks for the events after Cursor.
type PollQuery struct {
	Trigger   string
	Config    map[string]any
	Cursor    string
	MaxEvents int
}

type (
	// Handler handles an action or an operation and returns its output, which must encode as a
	// JSON object.
	Handler       func(*Call) (any, error)
	SearchHandler func(*Call, Query) (any, error)
	PollHandler   func(*Call, PollQuery) (any, error)
)

var (
	actions                      = map[string]Handler{}
	testFn, discoverFn, classify Handler
	searchFn                     SearchHandler
	pollFn                       PollHandler
)

// Action registers the handler of action key.
func Action(key string, h Handler) { actions[key] = h }

// Test registers the connection test: a cheap read that shows the connection works.
func Test(h Handler) { testFn = h }

// Discover registers discovery: what the system holds, as {"entities": [...]}.
func Discover(h Handler) { discoverFn = h }

// Classify registers field classification: {"fields": [{"name", "class", "kind", "why", ...}]}.
func Classify(h Handler) { classify = h }

// Search registers search: {"items": [...], "has_more": bool}.
func Search(h SearchHandler) { searchFn = h }

// Poll registers polling for events: {"events": [...], "cursor": "..."}.
func Poll(h PollHandler) { pollFn = h }

// secretTag is the current call's secret_tag. A placeholder must carry it to be filled in, so
// placeholder text in the input or in a response is never taken for one.
var secretTag string

// Secret is a placeholder the host replaces with the connection's secret field when it sends a
// request. Use it in a header value, a query value or the body; the module never sees the value.
// Call it while handling a call: a placeholder holds that call's tag and works only in it.
func Secret(field string) string { return "{{secret." + field + "@" + secretTag + "}}" }

// Base64 marks a placeholder from Secret to be filled in base64-encoded.
func Base64(placeholder string) string {
	if i := strings.LastIndex(placeholder, "@"); i >= 0 {
		return placeholder[:i] + "|base64" + placeholder[i:]
	}
	return strings.TrimSuffix(placeholder, "}}") + "|base64}}"
}

// Log records a short line in the local log: at most 200 printable bytes, with no values in it.
// Count is a number to go with it, such as how many records a page held.
func Log(msg string, count int64) { logLine(1, msg, count) }

// Request is an HTTP request to the connection's API.
type Request struct {
	Method string
	// Path is relative to the connection's base URL, and may carry a query.
	Path   string
	Query  url.Values
	Header map[string]string
	// Body, JSON or Form is the body: raw bytes, a value to encode as JSON, or form fields.
	Body        []byte
	JSON        any
	Form        map[string]string
	ContentType string
	// NoAuth sends the request without the connection's sign-in.
	NoAuth bool
}

// Response is the API's answer. A status that is not 2xx is an answer too, not an error.
type Response struct {
	Status int
	// Header has lower-case names, with repeated values joined by ", ".
	Header map[string]string
	Body   []byte
}

// JSON decodes the body into v.
func (r *Response) JSON(v any) error {
	if err := json.Unmarshal(r.Body, v); err != nil {
		return Errorf(CodePermanent, "the answer is not the JSON expected: %v", err)
	}
	return nil
}

// OK reports whether the status is 2xx.
func (r *Response) OK() bool { return r.Status >= 200 && r.Status < 300 }

// Get sends a GET request.
func Get(path string, query url.Values) (*Response, error) {
	return Send(Request{Method: "GET", Path: path, Query: query})
}

type wireRequest struct {
	Method      string              `json:"method"`
	Path        string              `json:"path"`
	Query       map[string][]string `json:"query,omitempty"`
	Headers     map[string]string   `json:"headers,omitempty"`
	Body        *string             `json:"body,omitempty"`
	BodyBase64  string              `json:"body_base64,omitempty"`
	JSON        any                 `json:"json,omitempty"`
	Form        map[string]string   `json:"form,omitempty"`
	ContentType string              `json:"content_type,omitempty"`
	Auth        *bool               `json:"auth,omitempty"`
}

type wireError struct {
	Code        string  `json:"code"`
	Message     string  `json:"message"`
	RetryAfterS float64 `json:"retry_after_s,omitempty"`
}

type wireResponse struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	Body       *string           `json:"body"`
	BodyBase64 string            `json:"body_base64"`
	Error      *wireError        `json:"error"`
}

// hostCodes maps the host's request errors to handler codes.
var hostCodes = map[string]string{"unreachable": CodeUnreachable, "timeout": CodeTimeout}

// Send sends a request through the host and waits for the answer.
func Send(req Request) (*Response, error) {
	w := wireRequest{Method: req.Method, Path: req.Path, Query: req.Query, Headers: req.Header,
		JSON: req.JSON, Form: req.Form, ContentType: req.ContentType}
	if w.Method == "" {
		w.Method = "GET"
	}
	if req.Body != nil {
		if utf8.Valid(req.Body) {
			s := string(req.Body)
			w.Body = &s
		} else {
			w.BodyBase64 = base64.StdEncoding.EncodeToString(req.Body)
		}
	}
	if req.NoAuth {
		f := false
		w.Auth = &f
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return nil, Errorf(CodePermanent, "the request does not encode: %v", err)
	}
	var resp wireResponse
	if err := json.Unmarshal(roundTrip(raw), &resp); err != nil {
		return nil, Errorf(CodePermanent, "the host's answer does not decode: %v", err)
	}
	if resp.Error != nil {
		code := hostCodes[resp.Error.Code]
		if code == "" {
			code = CodePermanent
		}
		return nil, &Error{Code: code, Message: resp.Error.Message}
	}
	out := &Response{Status: resp.Status, Header: resp.Headers}
	switch {
	case resp.Body != nil:
		out.Body = []byte(*resp.Body)
	case resp.BodyBase64 != "":
		out.Body, err = base64.StdEncoding.DecodeString(resp.BodyBase64)
		if err != nil {
			return nil, Errorf(CodePermanent, "the host's answer does not decode: %v", err)
		}
	}
	return out, nil
}

// --- the call -----------------------------------------------------------------------------------

type envelope struct {
	Host   int             `json:"host"`
	Op     string          `json:"op"`
	Action string          `json:"action"`
	Input  json.RawMessage `json:"input"`
	Conn   map[string]any  `json:"connection"`
	Query  struct {
		Entity string `json:"entity"`
		Text   string `json:"text"`
		Limit  int    `json:"limit"`
	} `json:"query"`
	Poll struct {
		Trigger   string         `json:"trigger"`
		Config    map[string]any `json:"config"`
		Cursor    string         `json:"cursor"`
		MaxEvents int            `json:"max_events"`
	} `json:"poll"`
	IdempotencyKey string    `json:"idempotency_key"`
	Now            time.Time `json:"now"`
	SecretTag      string    `json:"secret_tag"`
}

// capabilities are the optional operations registered, in the contract's order.
func capabilities() []string {
	var out []string
	for _, c := range []struct {
		name string
		has  bool
	}{{"test", testFn != nil}, {"discover", discoverFn != nil}, {"classify", classify != nil},
		{"search", searchFn != nil}, {"poll", pollFn != nil}} {
		if c.has {
			out = append(out, c.name)
		}
	}
	return out
}

// handle answers one envelope.
func handle(raw []byte) (answer []byte) {
	defer func() {
		if r := recover(); r != nil {
			answer = failed(Errorf(CodePermanent, "the connector panicked: %v", r))
		}
	}()
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return failed(Errorf(CodePermanent, "the call does not decode: %v", err))
	}
	if env.Host != 0 && env.Host != HostVersion {
		return failed(Errorf(CodePermanent, "the call is for host API %d, and the module is built for %d", env.Host, HostVersion))
	}
	secretTag = env.SecretTag
	call := &Call{Action: env.Action, Connection: env.Conn, IdempotencyKey: env.IdempotencyKey, Now: env.Now, rawInput: env.Input}
	if len(env.Input) > 0 {
		if err := json.Unmarshal(env.Input, &call.Input); err != nil {
			return failed(Errorf(CodeInvalidInput, "the input is not an object"))
		}
	}
	if call.Input == nil {
		call.Input = map[string]any{}
	}
	if call.Connection == nil {
		call.Connection = map[string]any{}
	}
	var out any
	var err error
	missing := Errorf(CodePermanent, "the connector does not support %s", env.Op)
	switch env.Op {
	case "describe":
		keys := make([]string, 0, len(actions))
		for k := range actions {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		out = map[string]any{"actions": keys, "capabilities": capabilities()}
	case "invoke":
		h := actions[env.Action]
		if h == nil {
			return failed(Errorf(CodeInvalidInput, "unknown action %q", env.Action))
		}
		out, err = h(call)
	case "test", "discover", "classify":
		h := map[string]Handler{"test": testFn, "discover": discoverFn, "classify": classify}[env.Op]
		if h == nil {
			return failed(missing)
		}
		out, err = h(call)
	case "search":
		if searchFn == nil {
			return failed(missing)
		}
		out, err = searchFn(call, Query{Entity: env.Query.Entity, Text: env.Query.Text, Limit: env.Query.Limit})
	case "poll":
		if pollFn == nil {
			return failed(missing)
		}
		out, err = pollFn(call, PollQuery{Trigger: env.Poll.Trigger, Config: env.Poll.Config,
			Cursor: env.Poll.Cursor, MaxEvents: env.Poll.MaxEvents})
	default:
		return failed(Errorf(CodePermanent, "unknown operation %q", env.Op))
	}
	if err != nil {
		return failed(err)
	}
	body, merr := json.Marshal(out)
	if merr != nil {
		return failed(Errorf(CodePermanent, "the output does not encode: %v", merr))
	}
	if len(body) == 0 || body[0] != '{' {
		return failed(Errorf(CodePermanent, "the output is not a JSON object"))
	}
	answer, _ = json.Marshal(map[string]json.RawMessage{"output": body})
	return answer
}

func failed(err error) []byte {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: CodePermanent, Message: err.Error()}
	}
	w := wireError{Code: e.Code, Message: e.Message}
	if e.RetryAfter > 0 {
		w.RetryAfterS = e.RetryAfter.Seconds()
	}
	out, _ := json.Marshal(map[string]any{"error": w})
	return out
}
