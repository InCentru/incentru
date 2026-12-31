// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// The declarative language: how a declarative module authenticates, which requests each action
// makes and how its output is built from their responses. Expressions are CEL; the connector
// package documents what they can read. A module names the language version it is written in
// (Module.Language).

// Check refuses the operation when If holds: before anything is sent, or, as a request's
// After, once its response is in.
type Check struct {
	If    string `json:"if"`
	Error string `json:"error"`
	// Code is one of CheckCodes; by default, invalid input.
	Code string `json:"code"`
}

// CheckCodes are the error codes a check can give.
var CheckCodes = []string{"invalid_input", "not_found", "permission_denied", "conflict", "rate_limited",
	"unreachable", "timeout", "transient", "permanent"}

func checkCodes(checks []Check) error {
	for _, c := range checks {
		if c.Code != "" && !slices.Contains(CheckCodes, c.Code) {
			return fmt.Errorf("unknown check code %q: %s", c.Code, strings.Join(CheckCodes, ", "))
		}
	}
	return nil
}

// Auth is one way to authenticate.
type Auth struct {
	When string `json:"when"`
	// Type: header, basic, oauth2_client_credentials, oauth2_password, jwt_bearer or error; from
	// language 2 also query, oauth2_refresh_token, hmac, aws_sigv4 and session.
	Type string `json:"type"`
	// header: the header and its value. hmac: the header that carries the signature and its
	// value, over req and sig. session: the header that carries the session token and its value,
	// over token.
	Header string `json:"header"`
	Value  string `json:"value"`
	// query: the query parameter that carries the key; Value is the key.
	Param string `json:"param,omitempty"`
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
	// oauth2_refresh_token: the refresh token to trade for access tokens.
	RefreshToken string `json:"refresh_token,omitempty"`
	// hmac: the hash (sha256, the default, sha1 or sha512), the key and how it is written (raw,
	// the default, base64 or hex), the message to sign, over req, and more headers to set, over
	// req.
	Algorithm   string            `json:"algorithm,omitempty"`
	Key         string            `json:"key,omitempty"`
	KeyEncoding string            `json:"key_encoding,omitempty"`
	Message     string            `json:"message,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	// aws_sigv4: the credentials, region and service to sign requests for.
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	SessionToken    string `json:"session_token,omitempty"`
	Region          string `json:"region,omitempty"`
	Service         string `json:"service,omitempty"`
	// session: the request that signs in, the session token in its response (over resp), whether
	// to send the cookies it sets, and how many seconds the session lasts (over resp).
	Login    *Request `json:"login,omitempty"`
	Token    string   `json:"token,omitempty"`
	Cookie   bool     `json:"cookie,omitempty"`
	ExpiresS string   `json:"expires_s,omitempty"`
	// error: why the connection cannot authenticate.
	Error string `json:"error"`
}

// AuthTypes are the auth types each language version knows.
var AuthTypes = map[int][]string{
	1: {"header", "basic", "oauth2_client_credentials", "oauth2_password", "jwt_bearer", "error"},
	2: {"header", "basic", "oauth2_client_credentials", "oauth2_password", "jwt_bearer", "error",
		"query", "oauth2_refresh_token", "hmac", "aws_sigv4", "session"},
}

// AuthTypesFor are the auth types a module written in the given language version can use: those
// of the newest AuthTypes entry at or below it, so a language that adds no auth type keeps the
// ones before it. A version below the oldest entry gets the oldest entry's.
func AuthTypesFor(language int) []string {
	versions := slices.Sorted(maps.Keys(AuthTypes))
	types := AuthTypes[versions[0]]
	for _, v := range versions {
		if v <= language {
			types = AuthTypes[v]
		}
	}
	return types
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
	// Require names inputs that must be non-empty strings, which are trimmed, or numbers.
	Require  []string  `json:"require,omitempty"`
	Checks   []Check   `json:"checks,omitempty"`
	Vars     []Var     `json:"vars,omitempty"`
	Requests []Request `json:"requests,omitempty"`
	// Output is a CEL expression for the output object.
	Output string `json:"output,omitempty"`

	// Undo says which action undoes this one, or that nothing does. UndoNote is a plain sentence
	// for people on how to undo it, or why it cannot be. Preview says how to show the change to a
	// person before it runs. All three are language 3, and only for actions that change something.
	Undo     Undo     `json:"undo,omitzero"`
	UndoNote string   `json:"undo_note,omitempty"`
	Preview  *Preview `json:"preview,omitempty"`
	// Says is the change in one sentence for a person, with the names of what the inputs hold.
	// Language 20, and only for actions that change something.
	Says Says `json:"says,omitempty"`
	// AlwaysApprove says every change the action makes waits for a person's approval before it
	// runs, whatever the owner's locks say: for changes that cannot be taken back, such as a
	// payment or a refund. Any kind of module may set it; a declarative one needs language 3.
	// Only for actions that change something.
	AlwaysApprove bool `json:"always_approve,omitempty"`

	// About is what the action is about, when its inputs and the index do not already say it: a
	// kind from IndexKinds, or the label of one of the module's index lists. A person finds the
	// action under it. Expert says the action asks for something only a specialist knows, such
	// as a raw request or a query, so it is shown apart. Both are language 10.
	About  string `json:"about,omitempty"`
	Expert bool   `json:"expert,omitempty"`

	// AtOnce is how many of the action may run at the same time in a job that goes through a list,
	// 1 when it is not given. Makes says the action makes something new, where its key does not
	// say so (see MakesNew). Both are language 21, and any kind of module may have them.
	AtOnce int  `json:"at_once,omitempty"`
	Makes  bool `json:"makes,omitempty"`
	// Removes and TurnsOff say the action removes something, or turns it off, where its key does not
	// say so (see Kind). Both are language 25, and any kind of module may have them.
	Removes  bool `json:"removes,omitempty"`
	TurnsOff bool `json:"turns_off,omitempty"`
	// Parts says how a list that is longer than one answer is read on, where the names of the
	// inputs and outputs do not say it (see NextPart). Language 22, only for actions that read,
	// and any kind of module may have it.
	Parts *Parts `json:"parts,omitempty"`

	// InputOrder are the keys of the inputs in the order the module's file writes them.
	// OutputOrder are the fields of the output the same way, a nested one as "orders.id".
	InputOrder  []string `json:"-"`
	OutputOrder []string `json:"-"`

	// Own says the user added the action beside the module, which does not have it. Only
	// Module.WithActions sets it: a module's file cannot.
	Own bool `json:"-"`
}

// Undo is an action's "undo" key: the key of another action of the module that undoes it (a
// JSON string), an object {"action": key, "input": {field: CEL}} that also says how the undo's
// input is built, or false when it cannot be undone.
type Undo struct {
	// Action is the key of the action that undoes this one.
	Action string
	// Input maps each input field of the undo action to a CEL expression over the step's input,
	// its out and before. Without it the undo gets the step's own input.
	Input map[string]string
	// Never is set when the action cannot be undone.
	Never bool
}

// IsZero says the key is not there.
func (u Undo) IsZero() bool { return u.Action == "" && !u.Never }

// UnmarshalJSON reads a string, an {action, input} object or false.
func (u *Undo) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch v := v.(type) {
	case map[string]any:
		var o struct {
			Action string            `json:"action"`
			Input  map[string]string `json:"input"`
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if err := d.Decode(&o); err != nil {
			return fmt.Errorf("undo as an object is {\"action\": key, \"input\": {field: expression}}: %w", err)
		}
		if o.Action == "" {
			return errors.New("undo needs \"action\": the key of the action that undoes this one")
		}
		*u = Undo{Action: o.Action, Input: o.Input}
	case string:
		if v == "" {
			return errors.New("undo names an action: give its key, or false")
		}
		*u = Undo{Action: v}
	case bool:
		if v {
			return errors.New("undo is the key of the action that undoes this one, or false")
		}
		*u = Undo{Never: true}
	default:
		return errors.New("undo is the key of the action that undoes this one, or false")
	}
	return nil
}

// MarshalJSON writes the key the way it was read.
func (u Undo) MarshalJSON() ([]byte, error) {
	if u.Never {
		return []byte("false"), nil
	}
	if len(u.Input) > 0 {
		return json.Marshal(struct {
			Action string            `json:"action"`
			Input  map[string]string `json:"input"`
		}{u.Action, u.Input})
	}
	return json.Marshal(u.Action)
}

// Preview says how to show a change to a person before it runs: which read-only action to run
// first, and how to turn what it returns into what the person sees. The expressions are CEL.
type Preview struct {
	// Read is the key of a read-only action of the module to run first.
	Read string `json:"read,omitempty"`
	// Input is a CEL object over input and conn: the read's input. It needs Read.
	Input string `json:"input,omitempty"`
	// Target is a CEL string over input, conn and before: what the change touches, such as a
	// person's name. before is the read's output object, or null when there is no read or it
	// failed.
	Target string `json:"target,omitempty"`
	// Rows is a CEL list over input, conn and before: one {field, before, after} object for each
	// value the change sets.
	Rows string `json:"rows,omitempty"`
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
	// Form values are CEL, sent as an application/x-www-form-urlencoded body.
	Form map[string]string `json:"form,omitempty"`
	// Body is a CEL string sent as it is, with ContentType.
	Body        string `json:"body,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	// Multipart parts are sent as a multipart/form-data body.
	Multipart []Part `json:"multipart,omitempty"`
	// Response says how to read the response's body: json (the default), xml or text.
	Response string `json:"response,omitempty"`
	// Paginate fetches the following pages of the response.
	Paginate *Paginate `json:"paginate,omitempty"`
	// ForEach is a CEL list: the request is sent once for each item, with item and index bound.
	ForEach string `json:"for_each,omitempty"`
	// MaxItems is how many items ForEach goes through at most (default 100, at most 1000).
	MaxItems int `json:"max_items,omitempty"`
	// Concurrency is how many of ForEach's requests run at once (default 4, at most 16).
	Concurrency int `json:"concurrency,omitempty"`
	// OK lists statuses beyond 2xx that do not fail the action.
	OK []int `json:"ok_status"`
	// OKIf is a CEL bool over `resp`, the response: when it holds, the response does not fail the
	// action whatever its status.
	OKIf string `json:"ok_if"`
	// Optional requests never fail the action.
	Optional bool `json:"optional"`
	// SignInWith values are CEL, laid over v while the auth rules are read: the request signs in
	// by itself with them instead of using the run's sign-in, for example with another scope. Only
	// for the requests of test; language 16.
	SignInWith map[string]string `json:"sign_in_with,omitempty"`
	// After checks run once the response is in, before the next request.
	After []Check `json:"after"`
}

// Part is one part of a multipart body.
type Part struct {
	Name string `json:"name"`
	// Value is a CEL string; Filename is a CEL string that makes the part a file.
	Value       string `json:"value"`
	Filename    string `json:"filename,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	// Encoding "base64" sends the bytes Value decodes to.
	Encoding string `json:"encoding,omitempty"`
}

// Paginate is how a request goes through the pages of a list. Request expressions read page:
// {index, number, offset, cursor, size}.
type Paginate struct {
	// Type: page, offset, cursor, next_url or link.
	Type string `json:"type"`
	// Items is a CEL list over resp: the items on one page.
	Items string `json:"items"`
	// Next is a CEL value over resp: the next cursor (cursor) or the next page's URL (next_url).
	// Null or empty ends.
	Next string `json:"next,omitempty"`
	// Start is the first page's number (page, default 1) or offset (offset, default 0).
	Start *int `json:"start,omitempty"`
	// Size is a CEL int: the page size asked for. A shorter page is the last.
	Size string `json:"size,omitempty"`
	// Limit is a CEL int: the most items in all (default 1000, at most 10000).
	Limit string `json:"limit,omitempty"`
	// MaxPages is the most pages fetched (default 100, at most 1000).
	MaxPages int `json:"max_pages,omitempty"`
	// StopIf is a CEL bool over resp: when it holds, that page is the last.
	StopIf string `json:"stop_if,omitempty"`
}

// PageTypes are the kinds of pagination.
var PageTypes = []string{"page", "offset", "cursor", "next_url", "link"}

// Retry is how a module waits and tries again when the target is busy.
type Retry struct {
	// Status lists the statuses that are tried again (default 429 and 503).
	Status []int `json:"status,omitempty"`
	// MaxRetries is how many times a request is tried again (default 3, at most 5).
	MaxRetries *int `json:"max_retries,omitempty"`
	// BackoffS is the first wait in seconds (default 1), doubled each time.
	BackoffS *float64 `json:"backoff_s,omitempty"`
	// MaxWaitS is the longest wait in seconds (default 60, at most 300).
	MaxWaitS *float64 `json:"max_wait_s,omitempty"`
	// WaitS is a CEL number over resp: the seconds the target asks to wait.
	WaitS string `json:"wait_s,omitempty"`
}

// SignInWithLanguage is the declarative language version a module needs for a request's
// sign_in_with.
const SignInWithLanguage = 16

// Language limits.
const (
	MaxPagesLimit    = 1000
	MaxItemsLimit    = 10000
	MaxForEachItems  = 1000
	MaxConcurrency   = 16
	MaxRetriesLimit  = 5
	MaxRetryWaitS    = 300
	DefaultPageLimit = 1000
)

// Operations are the module's declarative operations: its actions, then test, discover,
// classify and search, each with the name it is reported by.
func (m *Module) Operations() []NamedAction {
	var out []NamedAction
	for _, k := range m.ActionKeys() {
		out = append(out, NamedAction{"action " + strconv.Quote(k), m.Actions[k]})
	}
	for _, o := range []NamedAction{{"test", m.Test}, {"discover", m.Discover}, {"classify", m.Classify}, {"search", m.Search}} {
		if o.Action != nil {
			out = append(out, o)
		}
	}
	return out
}

// NamedAction is an operation and the name errors give it.
type NamedAction struct {
	Name   string
	Action *Action
}

// LanguageNeeded is the oldest language version the module's keys are in, and the first key
// that needs it ("" when language 1 is enough).
func (m *Module) LanguageNeeded() (int, string) {
	if m.Index != nil {
		for i := range m.Index.Kinds {
			if key := m.Index.Kinds[i].same(); key != "" {
				return SameLanguage, key
			}
		}
		for _, k := range m.Index.Kinds {
			if k.Find != nil {
				return FindLanguage, "an index entry's find"
			}
		}
	}
	if k := m.wordsKey(); k != "" {
		return WordsLanguage, k
	}
	for _, t := range m.Tasks {
		for _, s := range t.Steps {
			for _, e := range s.Exprs() {
				if ReadsSigns(e) {
					return SignsLanguage, "signs in a task's step"
				}
			}
		}
	}
	for _, w := range m.Watches {
		if w.Quiet != nil {
			return QuietLanguage, "a watch's quiet"
		}
	}
	for _, op := range m.Operations() {
		switch {
		case op.Action.Removes:
			return KindsLanguage, "removes"
		case op.Action.TurnsOff:
			return KindsLanguage, "turns_off"
		}
	}
	for _, op := range m.Operations() {
		if hasWord(op.Action.OutputSchema, WordFact) {
			return FactsLanguage, WordFact
		}
	}
	if len(m.ScriptSigns) > 0 {
		return ScriptSignsLanguage, "script_signs"
	}
	for _, op := range m.Operations() {
		if op.Action.Parts != nil {
			return PartsLanguage, "parts"
		}
	}
	for _, op := range m.Operations() {
		switch {
		case op.Action.AtOnce != 0:
			return ListsLanguage, "at_once"
		case op.Action.Makes:
			return ListsLanguage, "makes"
		case hasWord(op.Action.InputSchema, WordQuery):
			return ListsLanguage, WordQuery
		}
	}
	for _, op := range m.Operations() {
		if len(op.Action.Says) > 0 {
			return SaysLanguage, "says"
		}
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Fields["within"] != "" {
				return WithinLanguage, "an index entry's within"
			}
		}
	}
	for _, op := range m.Operations() {
		if hasWord(op.Action.InputSchema, WordWithin) {
			return WithinLanguage, WordWithin
		}
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Fields["ref"] != "" {
				return RefLanguage, "an index entry's ref"
			}
		}
	}
	for _, op := range m.Operations() {
		if f := refField(op.Action.InputSchema); f != "" {
			return RefLanguage, "x-field " + f
		}
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Every != "" {
				return EveryLanguage, "an index entry's every"
			}
		}
	}
	for _, op := range m.Operations() {
		for _, r := range op.Action.Requests {
			if r.SignInWith != nil {
				return SignInWithLanguage, "sign_in_with"
			}
		}
	}
	for _, t := range m.Tasks {
		if t.Recipe == RecipeChanging {
			return ChangingLanguage, "the recipe " + RecipeChanging
		}
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Partial != "" {
				return PartialLanguage, "an index entry's partial"
			}
		}
	}
	for _, t := range m.Tasks {
		if t.Job != "" {
			return JobsLanguage, "a task's job"
		}
		for _, s := range t.Steps {
			for _, e := range s.Exprs() {
				if ReadsNow(e) {
					return JobsLanguage, "now in a task's step"
				}
			}
		}
	}
	if m.Recognise != nil {
		return ConnectLanguage, "recognise"
	}
	if s := m.Connection.SignIn; s != nil {
		switch {
		case s.TheType() != SignInOAuth:
			return ConnectLanguage, "sign_in type " + strconv.Quote(s.Type)
		case s.Note != "":
			return ConnectLanguage, "a sign_in note"
		}
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Fields["outside"] != "" {
				return AccessLanguage, "a person's outside"
			}
		}
	}
	for _, w := range m.Watches {
		if w.Topic == "left_with_access" {
			return AccessLanguage, "a watch about left_with_access"
		}
	}
	for _, t := range m.Tasks {
		if k := t.joiningKey(); k != "" {
			return JoiningLanguage, k
		}
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Kind == "group" && k.Fields["admin"] != "" {
				return JoiningLanguage, "a group's admin"
			}
		}
	}
	for _, w := range m.Watches {
		if w.Topic == "person_joining" {
			return JoiningLanguage, "a watch about person_joining"
		}
	}
	for _, op := range m.Operations() {
		switch {
		case op.Action.About != "":
			return FormsLanguage, "about"
		case op.Action.Expert:
			return FormsLanguage, "expert"
		}
	}
	for _, op := range m.Operations() {
		if len(op.Action.Undo.Input) > 0 {
			return UndoInputLanguage, "undo input"
		}
	}
	for _, t := range m.Tasks {
		if len(t.Fits) > 0 {
			return FitsLanguage, "fits"
		}
	}
	if len(m.Watches) > 0 {
		return WatchesLanguage, "watches"
	}
	for _, t := range m.Tasks {
		if t.needsTasksLanguage() {
			return TasksLanguage, "task steps"
		}
	}
	switch {
	case m.Index != nil:
		return IndexLanguage, "index"
	case len(m.Translations) > 0:
		return TranslationsLanguage, "translations"
	case m.Retry != nil:
		return 2, "retry"
	case m.ClientCert != "" || m.ClientKey != "":
		return 2, "client_cert"
	}
	for _, a := range m.Auth {
		if !slices.Contains(AuthTypes[1], a.Type) && slices.Contains(AuthTypes[2], a.Type) {
			return 2, "auth type " + strconv.Quote(a.Type)
		}
	}
	need, feature := 1, ""
	for _, op := range m.Operations() {
		for _, r := range op.Action.Requests {
			if f := requestFeature(r); f != "" && need < 2 {
				need, feature = 2, f
			}
		}
		if f := actionFeature(op.Action); f != "" {
			return 3, f
		}
		if op.Action.AlwaysApprove && m.TheKind() == KindDeclarative {
			return 3, "always_approve"
		}
	}
	return need, feature
}

func actionFeature(a *Action) string {
	switch {
	case a.Preview != nil:
		return "preview"
	case !a.Undo.IsZero():
		return "undo"
	case a.UndoNote != "":
		return "undo_note"
	}
	return ""
}

func requestFeature(r Request) string {
	switch {
	case r.Paginate != nil:
		return "paginate"
	case r.ForEach != "" || r.MaxItems != 0 || r.Concurrency != 0:
		return "for_each"
	case r.Form != nil:
		return "form"
	case r.Body != "" || r.ContentType != "":
		return "body"
	case r.Multipart != nil:
		return "multipart"
	case r.Response != "":
		return "response"
	}
	return ""
}

// checkLanguage refuses language values a module cannot have: limits over the language's
// limits, more than one body, unknown names.
func (m *Module) checkLanguage() error {
	for i, s := range m.ScriptSigns {
		if err := s.Check(); err != nil {
			return fmt.Errorf("script_signs %d: %w", i+1, err)
		}
	}
	if r := m.Retry; r != nil {
		if r.MaxRetries != nil && (*r.MaxRetries < 0 || *r.MaxRetries > MaxRetriesLimit) {
			return fmt.Errorf("retry: max_retries is %d to %d", 0, MaxRetriesLimit)
		}
		if r.MaxWaitS != nil && (*r.MaxWaitS < 0 || *r.MaxWaitS > MaxRetryWaitS) {
			return fmt.Errorf("retry: max_wait_s is 0 to %d", MaxRetryWaitS)
		}
		if r.BackoffS != nil && *r.BackoffS < 0 {
			return errors.New("retry: backoff_s cannot be negative")
		}
	}
	for i, a := range m.Auth {
		if a.Login != nil {
			if err := checkRequest(*a.Login); err != nil {
				return fmt.Errorf("auth %d: login: %w", i+1, err)
			}
			if a.Login.SignInWith != nil {
				return fmt.Errorf("auth %d: login: sign_in_with is for the requests of test", i+1)
			}
		}
	}
	if err := checkCodes(m.Checks); err != nil {
		return err
	}
	if err := m.checkPreviews(); err != nil {
		return err
	}
	for _, op := range m.Operations() {
		if err := checkCodes(op.Action.Checks); err != nil {
			return fmt.Errorf("%s: %w", op.Name, err)
		}
		for i, r := range op.Action.Requests {
			err := checkRequest(r)
			if err == nil && r.SignInWith != nil && op.Action != m.Test {
				err = errors.New("sign_in_with is for the requests of test")
			}
			if err != nil {
				name := r.Name
				if name == "" {
					name = strconv.Itoa(i + 1)
				}
				return fmt.Errorf("%s: request %s: %w", op.Name, name, err)
			}
		}
	}
	return nil
}

func checkRequest(r Request) error {
	if err := checkCodes(r.After); err != nil {
		return err
	}
	bodies := 0
	for _, set := range []bool{r.JSON != "", r.Form != nil, r.Body != "", r.Multipart != nil} {
		if set {
			bodies++
		}
	}
	if bodies > 1 {
		return errors.New("json, form, body and multipart are different bodies: give one")
	}
	if r.Body != "" && r.ContentType == "" {
		return errors.New("a body needs a content_type")
	}
	if r.SignInWith != nil && len(r.SignInWith) == 0 {
		return errors.New("sign_in_with names at least one value")
	}
	if r.Response != "" && !slices.Contains([]string{"json", "xml", "text"}, r.Response) {
		return fmt.Errorf("unknown response %q: json, xml or text", r.Response)
	}
	if r.MaxItems < 0 || r.MaxItems > MaxForEachItems {
		return fmt.Errorf("max_items is 1 to %d", MaxForEachItems)
	}
	if r.Concurrency < 0 || r.Concurrency > MaxConcurrency {
		return fmt.Errorf("concurrency is 1 to %d", MaxConcurrency)
	}
	if r.ForEach == "" && (r.MaxItems != 0 || r.Concurrency != 0) {
		return errors.New("max_items and concurrency go with for_each")
	}
	for _, p := range r.Multipart {
		if p.Name == "" {
			return errors.New("a multipart part needs a name")
		}
		if p.Encoding != "" && p.Encoding != "base64" {
			return fmt.Errorf("unknown part encoding %q: base64 or none", p.Encoding)
		}
	}
	if p := r.Paginate; p != nil {
		if !slices.Contains(PageTypes, p.Type) {
			return fmt.Errorf("unknown paginate type %q: %s", p.Type, strings.Join(PageTypes, ", "))
		}
		if p.Items == "" {
			return errors.New("paginate needs items: the list of items on a page")
		}
		if (p.Type == "cursor" || p.Type == "next_url") && p.Next == "" {
			return fmt.Errorf("paginate type %s needs next", p.Type)
		}
		if p.MaxPages < 0 || p.MaxPages > MaxPagesLimit {
			return fmt.Errorf("paginate: max_pages is 1 to %d", MaxPagesLimit)
		}
		if p.Start != nil && *p.Start < 0 {
			return errors.New("paginate: start cannot be negative")
		}
	}
	return nil
}

// checkPreviews refuses undo and preview keys that name actions the module does not have, or
// that sit on an action that only reads.
func (m *Module) checkPreviews() error {
	for _, k := range m.ActionKeys() {
		a := m.Actions[k]
		if a == nil {
			continue
		}
		if (a.Preview != nil || !a.Undo.IsZero() || a.UndoNote != "") && a.ReadOnly {
			return fmt.Errorf("action %q: preview, undo and undo_note are for actions that change something, not read_only ones", k)
		}
		switch {
		case a.AtOnce < 0 || a.AtOnce > MaxAtOnce:
			return fmt.Errorf("action %q: at_once is from 1 to %d", k, MaxAtOnce)
		case a.Makes && a.ReadOnly:
			return fmt.Errorf("action %q: makes is for actions that change something, not read_only ones", k)
		}
		if err := a.checkKinds(); err != nil {
			return fmt.Errorf("action %q: %w", k, err)
		}
		if err := a.checkParts(); err != nil {
			return fmt.Errorf("action %q: %w", k, err)
		}
		if err := checkQueryWord(a.InputSchema); err != nil {
			return fmt.Errorf("action %q: %w", k, err)
		}
		if a.AlwaysApprove && a.ReadOnly {
			return fmt.Errorf("action %q: always_approve is for actions that change something, not read_only ones", k)
		}
		if u := a.Undo.Action; u != "" {
			switch target := m.Actions[u]; {
			case u == k:
				return fmt.Errorf("action %q: undo names the action itself", k)
			case target == nil:
				return fmt.Errorf("action %q: undo names %q, which is not an action of the module", k, u)
			}
		}
		if len(a.Says) > 0 {
			if a.ReadOnly {
				return fmt.Errorf("action %q: says is for actions that change something, not read_only ones", k)
			}
			if err := a.Says.check(a); err != nil {
				return fmt.Errorf("action %q: %w", k, err)
			}
		}
		p := a.Preview
		if p == nil {
			continue
		}
		if p.Read == "" && p.Input != "" {
			return fmt.Errorf("action %q: preview input needs a read", k)
		}
		if p.Read != "" {
			switch r := m.Actions[p.Read]; {
			case r == nil:
				return fmt.Errorf("action %q: preview read names %q, which is not an action of the module", k, p.Read)
			case !r.ReadOnly:
				return fmt.Errorf("action %q: preview read names %q, which is not read_only", k, p.Read)
			}
		}
	}
	return nil
}
