// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"cel.dev/cel-go/common/ast"

	"github.com/InCentru/incentru/contract"
)

// Sketch is a test of an action without what belongs to a connection: a fixture whose paths start
// at the connection's address, and whose values are all invented.
type Sketch struct {
	Input     map[string]any `json:"input"`
	Responses []SketchAnswer `json:"responses"`
	Expect    SketchExpect   `json:"expect"`
}

// SketchAnswer is what the system answers to a request.
type SketchAnswer struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Query  map[string]string `json:"query,omitempty"`
	Status int               `json:"status,omitempty"`
	Body   any               `json:"body,omitempty"`
}

// SketchExpect is what the action must return.
type SketchExpect struct {
	Output map[string]any `json:"output"`
}

// ErrNoSketch is why no test can be made of an action's runs: its test has to be written by hand.
var ErrNoSketch = errors.New("no test can be made from the action's runs")

const (
	sketchBase = "https://sketch.invalid"
	// maxSketchRequests is the most requests a test answers.
	maxSketchRequests = 20
	sketchTimeout     = 20 * time.Second
)

// NewSketch makes a test of the action a of module m from what a run of it was made of. Every
// value in it is invented, except those the action itself has. known says a text names somebody
// or something here, so another one is taken. The test is run before it is given: an action whose
// test does not hold gives ErrNoSketch.
func NewSketch(m *Module, a *contract.Action, run RunForm, known func(string) bool) (*Sketch, error) {
	no := func(err error) error { return fmt.Errorf("%w: %w", ErrNoSketch, err) }
	for _, expr := range expressions(&Module{Actions: map[string]*contract.Action{"a": a}}) {
		x, err := parsed(expr)
		if err != nil {
			return nil, no(err)
		}
		if readsConnection(x) {
			return nil, no(errors.New("it reads the connection"))
		}
	}
	for _, r := range a.Requests {
		if r.Response != "" && r.Response != "json" {
			return nil, no(errors.New("it reads an answer that is not JSON"))
		}
	}
	inv := &inventor{known: known, n: map[string]int{}}
	input := map[string]any{}
	props, _ := a.InputSchema["properties"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(run.Input)) {
		p, _ := props[name].(map[string]any)
		v := inv.input(run.Input[name], p)
		if v == nil {
			continue
		}
		input[name] = v
	}
	inv.given = input
	first := &sketchServer{answers: map[string][]SketchAnswer{}, listed: map[string]bool{}}
	for i, r := range a.Requests {
		name := r.Name
		if name == "" {
			name = fmt.Sprintf("r%d", i)
		}
		for _, f := range run.Answers[name] {
			first.answers[name] = append(first.answers[name], SketchAnswer{Status: f.Status, Body: inv.value("", f.Body)})
		}
		first.listed[name] = r.Paginate != nil
	}
	out, err := runSketch(m, a, input, first)
	if err != nil {
		return nil, no(err)
	}
	for k := range out {
		if strings.HasPrefix(k, "/") {
			return nil, no(errors.New("a field of its output starts with /"))
		}
	}
	// The first answer that fits is the one given, so those that ask for more come first.
	slices.SortStableFunc(first.sent, func(x, y SketchAnswer) int { return len(y.Query) - len(x.Query) })
	s := &Sketch{Input: input, Responses: first.sent, Expect: SketchExpect{Output: normalObject(out)}}
	if err := s.Holds(m, a); err != nil {
		return nil, no(err)
	}
	return s, nil
}

// Holds runs the test s of the action a of module m without a connection: nil when a sends only
// requests s answers, and returns what s expects.
func (s *Sketch) Holds(m *Module, a *contract.Action) error {
	out, err := runSketch(m, a, s.Input, &sketchServer{fixed: s.Responses})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(normal(out), normal(s.Expect.Output)) {
		return errors.New("the action does not return the same each time")
	}
	return nil
}

func normalObject(v map[string]any) map[string]any {
	out, _ := normal(v).(map[string]any)
	return out
}

// runSketch runs a with input against srv, as an added action of m without its sign-in, its
// address and its headers.
func runSketch(m *Module, a *contract.Action, input map[string]any, srv *sketchServer) (map[string]any, error) {
	bare := *m.Official()
	bare.BaseURL, bare.TimeoutS, bare.VerifyTLS, bare.CACert, bare.ClientCert, bare.ClientKey = "'"+sketchBase+"'", "", "", "", "", ""
	bare.Auth, bare.Headers, bare.Checks, bare.Retry = nil, nil, nil, nil
	one := *a
	one.Requests = slices.Clone(a.Requests)
	for i := range one.Requests {
		one.Requests[i].Concurrency = 1 // the same order each time
	}
	d := &Declarative{m: (&bare).WithActions(map[string]*contract.Action{"own_a": &one}),
		client: func(clientTLS, time.Duration) (*http.Client, error) {
			return &http.Client{Transport: srv, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
		},
		sleep: func(context.Context, time.Duration) error { return nil }}
	ctx, cancel := context.WithTimeout(context.Background(), sketchTimeout)
	defer cancel()
	given, _ := normal(input).(map[string]any)
	return d.invokeOwn(ctx, d.m.Actions["own_a"], Call{Action: "own_a", Input: given, Connection: map[string]any{}, IdempotencyKey: "sketch"})
}

func readsConnection(x ast.Expr) bool {
	reads := false
	ast.PreOrderVisit(x, ast.NewExprVisitor(func(x ast.Expr) {
		reads = reads || x.Kind() == ast.IdentKind && x.AsIdent() == "conn"
	}))
	return reads
}

// sketchServer answers the requests of an action. With fixed it answers as a fixture does, by the
// method, the path and the query. Otherwise it gives each request the next of its answers by its
// name, and notes what was sent.
type sketchServer struct {
	fixed   []SketchAnswer
	answers map[string][]SketchAnswer
	listed  map[string]bool // requests with pages: only the first page has items

	mu    sync.Mutex
	count map[string]int
	sent  []SketchAnswer
}

func (s *sketchServer) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.count == nil {
		s.count = map[string]int{}
	}
	if s.count[""]++; s.count[""] > maxSketchRequests {
		return nil, errors.New("too many requests")
	}
	if s.answers == nil {
		for _, a := range s.fixed {
			if a.Method == r.Method && a.Path == r.URL.Path && queryHas(r, a.Query) {
				return a.response(r)
			}
		}
		return nil, errors.New("the test has no answer for a request")
	}
	name, _ := r.Context().Value(requestName{}).(string)
	list := s.answers[name]
	if len(list) == 0 {
		return nil, errors.New("a request was not sent when the action ran")
	}
	n := s.count["/"+name]
	s.count["/"+name]++
	a := list[min(n, len(list)-1)]
	if s.listed[name] && n > 0 {
		a.Body = withoutItems(a.Body)
	}
	a.Method, a.Path = r.Method, r.URL.Path
	for k, v := range r.URL.Query() {
		if a.Query == nil {
			a.Query = map[string]string{}
		}
		a.Query[k] = v[0]
	}
	s.sent = append(s.sent, a)
	return a.response(r)
}

func (a SketchAnswer) response(r *http.Request) (*http.Response, error) {
	body, err := json.Marshal(a.Body)
	if err != nil {
		return nil, err
	}
	if a.Body == nil {
		body = nil
	}
	status := a.Status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
}

// withoutItems is v with its lists empty.
func withoutItems(v any) any {
	switch x := v.(type) {
	case []any:
		return []any{}
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = withoutItems(e)
		}
		return out
	}
	return v
}

// --- invented values ----------------------------------------------------------------------------

// The invented people. Their addresses are at example.org, which belongs to nobody.
var (
	inventedNames = []string{"Ada Example", "Ben Example", "Cleo Example", "Dan Example", "Eve Example", "Finn Example"}
	inventedMails = []string{"ada@example.org", "ben@example.org", "cleo@example.org", "dan@example.org", "eve@example.org", "finn@example.org"}
)

// inventor makes up values, a new one each time while its lists last.
type inventor struct {
	known func(string) bool
	given map[string]any
	n     map[string]int
}

// next is the next text of kind that make gives and that names nobody here.
func (i *inventor) next(kind string, make func(n int) string) string {
	for range 50 {
		n := i.n[kind]
		i.n[kind]++
		if s := make(n); i.known == nil || !i.known(s) {
			return s
		}
	}
	return "example"
}

func (i *inventor) number() int { i.n["number"]++; return 100 + i.n["number"] }

func from(list []string) func(int) string { return func(n int) string { return list[n%len(list)] } }

func (i *inventor) text(field, how string) string {
	field = plainName(field)
	switch how {
	case WrittenDate:
		return i.next(how, func(n int) string { return fmt.Sprintf("2026-01-%02d", 15+n%10) })
	case WrittenTime:
		return i.next(how, func(n int) string { return fmt.Sprintf("2026-01-%02dT09:00:00Z", 15+n%10) })
	case WrittenURL:
		return i.next(how, func(n int) string { return fmt.Sprintf("https://example.org/%d", n+1) })
	case WrittenEmail:
		return i.next(how, from(inventedMails))
	case WrittenUUID:
		return i.next(how, func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n+1) })
	case WrittenDigits:
		return fmt.Sprint(i.number())
	}
	if strings.Contains(field, "name") || strings.Contains(field, "author") || strings.Contains(field, "user") {
		return i.next("name", from(inventedNames))
	}
	return i.next("text", func(n int) string { return fmt.Sprintf("Example %d", n+1) })
}

// value is an invented value of form f, for the field called field.
func (i *inventor) value(field string, f Form) any {
	if v, ok := i.given[f.Input]; ok && f.Input != "" {
		switch f.Kind {
		case FormText:
			return scalarText(v)
		case FormInt, FormNumber:
			if n, ok := toFloat(v); ok {
				return n
			}
			if n, ok := numberOf(v); ok {
				return n
			}
		}
	}
	switch f.Kind {
	case FormBool:
		return f.True
	case FormInt:
		return float64(i.number())
	case FormNumber:
		return float64(i.number()) + 0.5
	case FormText:
		if f.Fixed != "" {
			return f.Fixed
		}
		return i.text(field, f.Written)
	case FormList:
		out := []any{}
		for _, e := range f.Items {
			out = append(out, i.value(field, e))
		}
		return out
	case FormObject:
		out := map[string]any{}
		for _, k := range slices.Sorted(maps.Keys(f.Fields)) {
			out[k] = i.value(k, f.Fields[k])
		}
		return out
	}
	return nil
}

func numberOf(v any) (float64, bool) {
	s, ok := v.(string)
	if !ok || !digitsRE.MatchString(s) || len(s) > 15 {
		return 0, false
	}
	var n float64
	_, err := fmt.Sscan(s, &n)
	return n, err == nil
}

// input is an invented value for the input p describes, of which a run was given one of form f.
func (i *inventor) input(f Form, p map[string]any) any {
	if f.Kind == FormText && f.Fixed == "" {
		if enum := contract.PropertyEnum(p); len(enum) > 0 {
			return enum[0]
		}
		if how, _ := p["format"].(string); f.Written == "" && slices.Contains([]string{WrittenDate, WrittenTime, WrittenURL, WrittenEmail, WrittenUUID}, how) {
			f.Written = how
		}
	}
	v := i.value("", f)
	if n, ok := v.(float64); ok {
		if most, ok := toFloat(p["maximum"]); ok && n > most {
			return most
		}
		if least, ok := toFloat(p["minimum"]); ok && n < least {
			return least
		}
	}
	return v
}
