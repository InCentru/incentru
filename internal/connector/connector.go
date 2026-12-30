// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package connector defines what a connector is to the agent and holds the built-in ones.
package connector

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/contract"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Call is one action to run.
type Call struct {
	Action string
	// Input is the action's input, final: secrets are already in place.
	Input map[string]any
	// Connection is the connection's config, or nil.
	Connection map[string]any
	// IdempotencyKey is passed to the target wherever it can deduplicate requests.
	IdempotencyKey string
	// Seal encrypts a value the action produced under the org key and returns its reference, or
	// is nil when the agent holds no org key. The value itself must never be returned.
	Seal func(name, value string) (string, error)
	// Opened are the JSON pointers of the input values that are opened secrets. A connector that
	// runs code it does not trust (a wasm module) hides them from that code.
	Opened []string
}

// Error is a failure with a typed code. Message is the text incentru writes (the step, the status,
// field names, values from the call's own input) and is safe to show to an operator; it never holds
// text the target wrote. That goes in Detail.
type Error struct {
	Code    agentv2.ErrorCode
	Message string
	// Detail is text the target wrote, such as an error body or a server's diagnostic. It may hold
	// any value the target holds, so it is kept apart from Message.
	Detail     string
	RetryAfter time.Duration
	// NoSideEffects says nothing reached the target, so the control plane may retry freely.
	NoSideEffects bool

	// refused is the target's answer, {status, headers, body}, when it refused a sign-in.
	refused map[string]any
}

func (e *Error) Error() string { return e.Text() }

// maxDetail is how much of a target's text an Error keeps in Detail.
const maxDetail = 4 << 10

// textDetail is how much of Detail the combined text quotes.
const textDetail = 300

// Text is Message followed by the start of Detail, with its whitespace collapsed.
func (e *Error) Text() string {
	if d := ShortDetail(e.Detail); d != "" {
		return e.Message + ": " + d
	}
	return e.Message
}

// ShortDetail is detail with its whitespace collapsed, cut to the length an error quotes.
func ShortDetail(detail string) string {
	text := strings.Join(strings.Fields(detail), " ")
	if r := []rune(text); len(r) > textDetail {
		text = string(r[:textDetail]) + "…"
	}
	return text
}

// KeepDetail trims text to what an Error keeps as its Detail.
func KeepDetail(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > maxDetail {
		text = strings.ToValidUTF8(text[:maxDetail], "")
	}
	return text
}

// Errorf returns an *Error with code.
func Errorf(code agentv2.ErrorCode, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Action describes one action of a connector.
type Action struct {
	Key string `json:"key"`
	// ReadOnly actions run during a dry run; others are skipped.
	ReadOnly bool `json:"read_only"`
	// AlwaysApprove says an AI tool's call of the action waits for a person's approval before it
	// runs, whatever the owner's locks say.
	AlwaysApprove bool `json:"always_approve,omitempty"`
	// Own says the user added the action: nobody checked it, and every place that shows it says so.
	Own bool `json:"own,omitempty"`
}

// Manifest is what a connector declares about itself.
type Manifest struct {
	Key     string   `json:"key"`
	Version string   `json:"version"`
	Actions []Action `json:"actions"`
	// Fields are the connection fields the connector reads, for forms; secret-shaped ones are typed as secrets.
	Fields []string `json:"fields,omitempty"`
	// Required are the fields a connection cannot work without, for forms and prompts.
	Required []string `json:"required,omitempty"`
	// Text are the lower-case names of output fields that hold free text a person wrote (a
	// description, a note, a comment), which can name anybody.
	Text []string `json:"text,omitempty"`
	// Classes say what output fields hold, by lower-case name: "credential", "personal",
	// "identifier", "organisational" or "text".
	Classes map[string]string `json:"classes,omitempty"`
	// OutsideContent says the target holds text that people outside an AI session can write
	// (tickets, issues, comments, articles, messages). A connection may say otherwise.
	OutsideContent bool `json:"outside_content,omitempty"`
	// Kinds name the placeholder a hidden field's value gets, by lower-case name, where the
	// connector knows better than the field's name.
	Kinds map[string]string `json:"kinds,omitempty"`
	// Structure are the lower-case names of output fields that say what kind of thing an entry is,
	// such as a directory entry's object classes. They are part of the target's layout, like the
	// fields' names, and are shown wherever those are.
	Structure []string `json:"structure,omitempty"`
}

// FieldClassNames are the classes a manifest or a schema may give a field.
var FieldClassNames = []string{"credential", "personal", "identifier", "organisational", "text"}

// FieldClass is a field a target's schema describes: what the schema says it holds, and why, in
// words for the owner. Class "" lists the field with no class.
type FieldClass struct {
	Class string `json:"class,omitempty"`
	Why   string `json:"why,omitempty"`
	// Kind, when set, is the kind of placeholder the field's value gets, such as "email".
	Kind string `json:"kind,omitempty"`
	// Type and Description are what the schema says of the field, as written there.
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
}

// Classifier is a connector that lists, from its target's schema, every field the target
// describes and what the schema says each holds: the fields it marks confidential, stores as
// passwords or secret data, or formats as an email address. Keys are lower-case field names. It
// never reads records.
type Classifier interface {
	FieldClasses(ctx context.Context, connection map[string]any) (map[string]FieldClass, error)
}

// Connector runs actions against one kind of target.
type Connector interface {
	Manifest() Manifest
	// Invoke runs call. A returned error that is not an *Error is reported as ERROR_CODE_PERMANENT.
	Invoke(ctx context.Context, call Call) (map[string]any, error)
}

// Tester is a connector that can check that a connection works. The output is an optional object
// of details, which may carry "checks" and "counts" as described for TestConnection in
// agent.proto; a connection that cannot be reached or signed in to is an error.
type Tester interface {
	Test(ctx context.Context, connection map[string]any) (map[string]any, error)
}

// Discoverer is a connector that can describe its target's structure: entity kinds, attributes,
// containers. The document holds structure and metadata, never records.
type Discoverer interface {
	Discover(ctx context.Context, connection map[string]any) (map[string]any, error)
}

// Query is a search for entities, typed by a person.
type Query struct {
	// Entity is the kind of entity, from the connector's manifest; empty means its default.
	Entity string
	// Text is data: the connector escapes it for the target.
	Text string
	// Limit is at least 1.
	Limit int
}

// Searcher is a connector that can look up entities. The output is
// `{"items": [...], "has_more": bool}`.
type Searcher interface {
	Search(ctx context.Context, connection map[string]any, q Query) (map[string]any, error)
}

// PollQuery asks for the changes since Cursor.
type PollQuery struct {
	// Trigger is the poll trigger's key, from the connector's manifest.
	Trigger string
	Config  map[string]any
	// Cursor is empty on the first poll: the connector then reports no events, only the cursor to
	// start from.
	Cursor    string
	MaxEvents int
}

// Poller is a connector with poll triggers. The output is
// `{"events": [...], "cursor": string, "has_more": bool}`.
type Poller interface {
	Poll(ctx context.Context, connection map[string]any, q PollQuery) (map[string]any, error)
}

// Partial is a connector that implements Tester, Discoverer or Searcher for some targets only:
// Supports says whether it has "test", "discover" or "search".
type Partial interface {
	Supports(op string) bool
}

// Registry holds the connectors an agent can run, by key. Replace swaps its content while others
// use it.
type Registry struct {
	set atomic.Pointer[connectorSet]
}

// connectorSet is what a registry holds at one time. It does not change once a registry has it.
type connectorSet struct {
	byKey map[string]Connector
	// source says where each connector installed on this machine came from; a key it does not
	// hold ships with incentru.
	source map[string]string
}

// Where a connector comes from.
const (
	// SourceBundled is a connector that ships with incentru.
	SourceBundled = "bundled"
	// SourceMarketplace is an integration installed from a signed marketplace release, which
	// incentru verifies when it installs it and every time it loads it.
	SourceMarketplace = "marketplace"
	// SourceDev is an integration installed from a folder (integrations install --dev), which
	// incentru has not verified.
	SourceDev = "dev"
)

// NewRegistry returns a registry of connectors.
func NewRegistry(connectors ...Connector) *Registry {
	set := &connectorSet{byKey: map[string]Connector{}, source: map[string]string{}}
	for _, c := range connectors {
		set.byKey[c.Manifest().Key] = c
	}
	return newRegistry(set)
}

func newRegistry(set *connectorSet) *Registry {
	r := &Registry{}
	r.set.Store(set)
	return r
}

// Replace makes r hold what from holds. A call that already has a connector of r finishes with it.
func (r *Registry) Replace(from *Registry) { r.set.Store(from.set.Load()) }

// Builtin returns the connectors of the modules bundled with incentru. An expression of theirs is
// compiled when it is first used: a process uses few of them, and compiling all of them would take
// most of the time incentru needs to start.
func Builtin() *Registry {
	ms, err := bundled()
	if err != nil {
		panic(err) // the modules are compiled in, and a test loads every one
	}
	keys := make([]string, 0, len(ms))
	for k := range ms {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	cs := make([]Connector, 0, len(keys))
	for _, k := range keys {
		if ms[k].TheKind() == contract.KindDeclarative {
			cs = append(cs, declarativeOf(ms[k])) // a test compiles every expression
			continue
		}
		c, err := FromModule(ms[k])
		if err != nil {
			panic(err)
		}
		cs = append(cs, c)
	}
	return NewRegistry(cs...)
}

// With returns a registry with r's connectors and cs, connectors installed on this machine from a
// folder, which are not verified. It refuses one whose key r already has.
func (r *Registry) With(cs ...Connector) (*Registry, []error) {
	out := r.clone()
	var errs []error
	for _, c := range cs {
		key := c.Manifest().Key
		if _, ok := out.byKey[key]; ok {
			errs = append(errs, fmt.Errorf("the installed connector %q has the key of a connector incentru already has", key))
			continue
		}
		out.byKey[key] = c
		out.source[key] = SourceDev
	}
	return newRegistry(out), errs
}

// WithVerified returns a registry with r's connectors and cs, integrations installed from signed
// marketplace releases that the caller has verified. One with the key of a connector r has
// replaces it, so the caller leaves out the ones whose copy in r is to be used.
func (r *Registry) WithVerified(cs ...Connector) *Registry {
	out := r.clone()
	for _, c := range cs {
		key := c.Manifest().Key
		out.byKey[key] = c
		out.source[key] = SourceMarketplace
	}
	return newRegistry(out)
}

// clone is a copy of what r holds, to change and give to newRegistry.
func (r *Registry) clone() *connectorSet {
	set := r.set.Load()
	return &connectorSet{byKey: maps.Clone(set.byKey), source: maps.Clone(set.source)}
}

// Verified reports whether the connector with key ships with incentru or was installed from a
// signed marketplace release, rather than from a folder incentru has not verified.
func (r *Registry) Verified(key string) bool {
	set := r.set.Load()
	_, ok := set.byKey[key]
	return ok && set.source[key] != SourceDev
}

// Source says where the connector with key comes from: SourceBundled, SourceMarketplace or
// SourceDev, or "" when the registry has no such connector.
func (r *Registry) Source(key string) string {
	set := r.set.Load()
	if _, ok := set.byKey[key]; !ok {
		return ""
	}
	if s := set.source[key]; s != "" {
		return s
	}
	return SourceBundled
}

// Module returns the module of connector key, or nil when it has none.
func (r *Registry) Module(key string) *Module {
	if c, ok := r.set.Load().byKey[key]; ok {
		return ModuleOf(c)
	}
	return nil
}

// Keys are the registry's connector keys, sorted.
func (r *Registry) Keys() []string {
	byKey := r.set.Load().byKey
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Get returns the connector for key.
func (r *Registry) Get(key string) (Connector, bool) {
	c, ok := r.set.Load().byKey[key]
	return c, ok
}

// Action returns the action of connector key named action.
func (r *Registry) Action(key, action string) (Connector, Action, bool) {
	c, ok := r.set.Load().byKey[key]
	if !ok {
		return nil, Action{}, false
	}
	for _, a := range c.Manifest().Actions {
		if a.Key == action {
			return c, a, true
		}
	}
	return nil, Action{}, false
}

// Only returns a copy holding just the connectors keys names, for the owner's connectors lock.
func (r *Registry) Only(keys []string) *Registry {
	out := r.clone()
	maps.DeleteFunc(out.byKey, func(k string, _ Connector) bool { return !slices.Contains(keys, k) })
	maps.DeleteFunc(out.source, func(k, _ string) bool { return !slices.Contains(keys, k) })
	return newRegistry(out)
}

// TextFields returns the names of the output fields any connector declares as free text. Each
// applies on its own connector's connections only; this list is for showing them.
func (r *Registry) TextFields() map[string]bool {
	out := map[string]bool{}
	for _, c := range r.set.Load().byKey {
		for _, f := range c.Manifest().Text {
			out[f] = true
		}
	}
	return out
}

// ReadsOnlyCall is a connector whose action reads or writes depending on its input; the HTTP
// connector's request reads with GET and HEAD.
type ReadsOnlyCall interface {
	ReadsOnly(action string, input map[string]any) bool
}

// InputSchemer is a connector that describes the input of its actions as JSON Schema, so an AI
// tool knows what to send. For a ReadsOnlyCall connector, reads picks the schema of the calls
// that only read; otherwise it picks the calls that change the target.
type InputSchemer interface {
	InputSchema(action string, reads bool) map[string]any
}

// Prechecker is a connector that can find, without contacting the target, input the target will
// refuse because of its own system limits. Each problem is a plain sentence. A dry run reports
// them; a run is refused with them before anything is sent.
type Prechecker interface {
	Precheck(call Call) []string
}

// IsReadOnly reports whether running action with input only reads.
func IsReadOnly(c Connector, action Action, input map[string]any) bool {
	if action.ReadOnly {
		return true
	}
	r, ok := c.(ReadsOnlyCall)
	return ok && r.ReadsOnly(action.Key, input)
}

// EitherWay reports whether a call of c's action may read or change depending on its input. An
// action the user added always does the same one.
func EitherWay(c Connector, action Action) bool {
	_, ok := c.(ReadsOnlyCall)
	return ok && !action.ReadOnly && !action.Own
}

// Declared returns the connectors as Hello declares them, sorted by key.
func (r *Registry) Declared() []*agentv2.Connector {
	byKey := r.set.Load().byKey
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]*agentv2.Connector, 0, len(keys))
	for _, k := range keys {
		c := byKey[k]
		m := c.Manifest()
		var raw []byte
		if mod := ModuleOf(c); mod != nil && mod.Raw() != nil {
			raw = mod.Raw() // the module's connector.json, byte for byte
		} else {
			raw, _ = json.Marshal(m)
		}
		if mod := ModuleOf(c); mod != nil && mod.Wasm() != nil {
			code := sha256.Sum256(mod.Wasm()) // a wasm module is its description and its code
			raw = append(slices.Clone(raw), code[:]...)
		}
		digest := sha256.Sum256(raw)
		out = append(out, &agentv2.Connector{Key: m.Key, Version: m.Version, Digest: digest[:]})
	}
	return out
}

// Echo returns its input's message, after the connection's optional prefix.
type Echo struct{}

func (Echo) Manifest() Manifest { return ManifestOf(builtinModule("echo")) }

// Module is the echo module.
func (Echo) Module() *Module { return builtinModule("echo") }

func (Echo) Invoke(_ context.Context, call Call) (map[string]any, error) {
	message := call.Input["message"]
	if prefix, _ := call.Connection["prefix"].(string); prefix != "" {
		message = fmt.Sprintf("%s%v", prefix, message)
	}
	return map[string]any{"message": message}, nil
}

// Test reports the connection's prefix, so that a test shows which config it ran with.
func (Echo) Test(_ context.Context, connection map[string]any) (map[string]any, error) {
	return map[string]any{"ok": true, "prefix": connection["prefix"]}, nil
}

// Discover describes one entity kind with one attribute.
func (Echo) Discover(context.Context, map[string]any) (map[string]any, error) {
	return map[string]any{"entities": []any{map[string]any{"key": "message", "attributes": []any{"text"}}}}, nil
}

// Search finds one entity: the query, after the connection's optional prefix.
func (Echo) Search(_ context.Context, connection map[string]any, q Query) (map[string]any, error) {
	prefix, _ := connection["prefix"].(string)
	return map[string]any{"items": []any{map[string]any{"text": prefix + q.Text}}, "has_more": false}, nil
}

// Noop does nothing and reports {"ok": true}.
type Noop struct{}

func (Noop) Manifest() Manifest { return ManifestOf(builtinModule("noop")) }

// Module is the noop module.
func (Noop) Module() *Module { return builtinModule("noop") }

func (Noop) Invoke(context.Context, Call) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
