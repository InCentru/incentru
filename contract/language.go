// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

// The declarative language: how a declarative module authenticates, which requests each action
// makes and how its output is built from their responses. Expressions are CEL; the connector
// package documents what they can read. A module names the language version it is written in
// (Module.Language).

// Check refuses the operation when If holds: before anything is sent, or, as a request's
// After, once its response is in.
type Check struct {
	If    string `json:"if"`
	Error string `json:"error"`
	// Code is "not_found", "permission_denied" or, by default, invalid input.
	Code string `json:"code"`
}

// Auth is one way to authenticate.
type Auth struct {
	When string `json:"when"`
	// Type: header, basic, oauth2_client_credentials, oauth2_password, jwt_bearer or error.
	Type string `json:"type"`
	// header: the header and its value.
	Header string `json:"header"`
	Value  string `json:"value"`
	// basic and oauth2_password: the account.
	Username string `json:"username"`
	Password string `json:"password"`
	// oauth2: the token endpoint and client.
	TokenURL     string `json:"token_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Scope        string `json:"scope"`
	// ClientAuth: "body" (default) puts the client's id and secret in the form, "basic" in an
	// Authorization header.
	ClientAuth string `json:"client_auth"`
	// jwt_bearer: a Google-style service account key (JSON) and the subject to act as.
	ServiceAccount string `json:"service_account"`
	Subject        string `json:"subject"`
	// error: why the connection cannot authenticate.
	Error string `json:"error"`
}

// Action is an action, or a declarative module's test, discover or search operation.
type Action struct {
	// Title and Description say what the action does, for people and AI tools.
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	ReadOnly    bool   `json:"read_only,omitempty"`
	// InputSchema and OutputSchema are JSON Schema objects describing the action's input and
	// output.
	InputSchema  map[string]any `json:"input_schema,omitempty"`
	OutputSchema map[string]any `json:"output_schema,omitempty"`
	// Classes say what the action's output fields hold, by lower-case name; see Privacy.Classes.
	Classes map[string]string `json:"classes,omitempty"`

	// The keys below are the declarative language's: how a declarative module runs the action.

	Defaults map[string]any `json:"defaults,omitempty"`
	// Require names inputs that must be non-empty strings; they are trimmed.
	Require  []string  `json:"require,omitempty"`
	Checks   []Check   `json:"checks,omitempty"`
	Vars     []Var     `json:"vars,omitempty"`
	Requests []Request `json:"requests,omitempty"`
	// Output is a CEL expression for the output object.
	Output string `json:"output,omitempty"`
}

// Var is a named CEL value.
type Var struct {
	Name string `json:"name"`
	Expr string `json:"expr"`
}

// Request is one request.
type Request struct {
	Name string `json:"name"`
	// When is a CEL bool; the request is skipped when it does not hold.
	When   string `json:"when"`
	Method string `json:"method"`
	// Path is a CEL string relative to the base URL; seg() encodes a path segment.
	Path string `json:"path"`
	// Query values are CEL; null and empty values are left out, a list repeats the parameter.
	Query   map[string]string `json:"query"`
	Headers map[string]string `json:"headers"`
	// JSON is a CEL value sent as the body.
	JSON string `json:"json"`
	// OK lists statuses beyond 2xx that do not fail the action.
	OK []int `json:"ok_status"`
	// OKIf is a CEL bool over `resp`, the response: when it holds, the response does not fail the
	// action whatever its status.
	OKIf string `json:"ok_if"`
	// Optional requests never fail the action.
	Optional bool `json:"optional"`
	// After checks run once the response is in, before the next request.
	After []Check `json:"after"`
}
