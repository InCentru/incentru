// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
)

// fixture is one test of a module, in tests/<name>.json: a call, the responses the API gives,
// and what the call must answer. In connection, {{target}} stands for the address of the local
// server that gives the responses. A response with a query answers only requests whose query
// has those values, and one with sign_in only a sign-in that sends those values (signInHas). In
// expect.output, a key that starts with / is a JSON pointer (RFC 6901) into
// the output, and any other key names a top-level key of the output.
//
// A fixture with index lists the index entry with that label, every page of it, and
// expect.rows are the rows it must give, in order: each names only the standard fields, facts
// and links it checks, with null for one the row must not have. With a query too, the entry's find
// looks for that instead.
type fixture struct {
	Op         string            `json:"op"`
	Action     string            `json:"action"`
	Index      string            `json:"index"`
	Input      map[string]any    `json:"input"`
	Connection map[string]any    `json:"connection"`
	Secrets    map[string]string `json:"secrets"`
	Query      string            `json:"query"`
	Responses  []struct {
		Method  string            `json:"method"`
		Path    string            `json:"path"`
		Query   map[string]string `json:"query"`
		SignIn  map[string]string `json:"sign_in"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    any               `json:"body"`
	} `json:"responses"`
	Expect struct {
		Output    map[string]any   `json:"output"`
		Rows      []map[string]any `json:"rows"`
		ErrorCode string           `json:"error_code"`
	} `json:"expect"`
}

// FixtureResult is the result of one fixture.
type FixtureResult struct {
	File  string `json:"file"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// fixtures runs the module's tests/*.json against a local server that gives each fixture's
// responses.
func (c *checker) fixtures(ctx context.Context, fsys fs.FS, conn Connector, m *Module) {
	names, _ := fs.Glob(fsys, "tests/*.json")
	for _, name := range names {
		msg := ""
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			msg = err.Error()
		} else {
			var f fixture
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&f); err != nil {
				msg = "the fixture does not decode: " + err.Error()
			} else {
				msg = runFixture(ctx, conn, m, f)
			}
		}
		c.ran = append(c.ran, FixtureResult{File: name, OK: msg == "", Error: msg})
		if msg != "" {
			c.errorf(name, "%s", msg)
		}
	}
}

func runFixture(ctx context.Context, conn Connector, m *Module, f fixture) string {
	var mu sync.Mutex
	var unmatched []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		for _, resp := range f.Responses {
			method := resp.Method
			if method == "" {
				method = http.MethodGet
			}
			if !strings.EqualFold(method, r.Method) || resp.Path != r.URL.Path || !queryHas(r, resp.Query) || !signInHas(sent, resp.SignIn) {
				continue
			}
			for k, v := range resp.Headers {
				w.Header().Set(k, v)
			}
			status := resp.Status
			if status == 0 {
				status = http.StatusOK
			}
			body, ok := resp.Body.(string)
			if !ok && resp.Body != nil {
				b, _ := json.Marshal(resp.Body)
				body = string(b)
				if w.Header().Get("Content-Type") == "" {
					w.Header().Set("Content-Type", "application/json")
				}
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}
		mu.Lock()
		unmatched = append(unmatched, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		http.Error(w, "no response in the fixture", http.StatusNotImplemented)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "the fixture server does not start: " + err.Error()
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	target := "http://" + ln.Addr().String()

	connection := map[string]any{}
	for k, v := range f.Connection {
		if s, ok := v.(string); ok {
			v = strings.ReplaceAll(s, "{{target}}", target)
		}
		connection[k] = v
	}
	for k, v := range f.Secrets {
		connection[k] = v
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var out map[string]any
	var rows []IndexRow
	op := cmp.Or(f.Op, "invoke")
	if f.Index != "" {
		op = cmp.Or(f.Op, "index")
	}
	switch op {
	case "invoke":
		out, err = conn.Invoke(ctx, Call{Action: f.Action, Input: f.Input, Connection: connection})
	case "test", "discover", "classify", "search", "poll":
		out, err = runOp(ctx, conn, op, connection, f.Query)
	case "index":
		k := indexEntry(m, f.Index)
		if k == nil {
			return fmt.Sprintf("the module lists no index entry labelled %q", f.Index)
		}
		read := func(ctx context.Context, action string, input map[string]any) (map[string]any, error) {
			return conn.Invoke(ctx, Call{Action: action, Input: input, Connection: connection})
		}
		if f.Query != "" {
			if k.Find == nil {
				return fmt.Sprintf("the index entry %q has no find", f.Index)
			}
			rows, err = FindIndex(ctx, k, indexSettings(m, connection, f.Secrets), f.Query, read)
			break
		}
		_, err = ListIndex(ctx, k, indexSettings(m, connection, f.Secrets), time.Time{}, read, func(page []IndexRow) bool {
			rows = append(rows, page...)
			return true
		})
	default:
		return fmt.Sprintf("unknown op %q: invoke, index, test, discover, classify, search or poll", f.Op)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(unmatched) > 0 {
		return "the module sent requests the fixture has no response for: " + strings.Join(unmatched, ", ")
	}
	if f.Expect.ErrorCode != "" {
		var e *Error
		if !errors.As(err, &e) {
			return fmt.Sprintf("expected the error %s, and the call answered %v", f.Expect.ErrorCode, out)
		}
		if want := moduleCodes[f.Expect.ErrorCode]; e.Code != want {
			return fmt.Sprintf("expected the error %s, and got %s (%s)", f.Expect.ErrorCode, e.Code, e.Text())
		}
		return ""
	}
	if err != nil {
		return "the call failed: " + err.Error()
	}
	if op == "index" {
		return expectRows(indexEntry(m, f.Index), rows, f.Expect.Rows)
	}
	return expectOutput(out, f.Expect.Output)
}

// queryHas says whether the request's query has each of the values want names.
func queryHas(r *http.Request, want map[string]string) bool {
	q := r.URL.Query()
	for k, v := range want {
		if !q.Has(k) || q.Get(k) != v {
			return false
		}
	}
	return true
}

// signInHas says whether body, a sign-in's, has each of the values want names: a field of its form
// or of its JSON object, or a claim of the signed assertion (RFC 7523) its form carries.
func signInHas(body []byte, want map[string]string) bool {
	if len(want) == 0 {
		return true
	}
	has := map[string]any{}
	if json.Unmarshal(body, &has) != nil {
		form, _ := url.ParseQuery(string(body))
		has = tokenClaims(form.Get("assertion"))
		if has == nil {
			has = map[string]any{}
		}
		for k := range form {
			has[k] = form.Get(k)
		}
	}
	for k, v := range want {
		if got, ok := has[k]; !ok || scalarText(got) != v {
			return false
		}
	}
	return true
}

// indexEntry is the module's index entry labelled label, or nil.
func indexEntry(m *Module, label string) *contract.IndexKind {
	if m == nil || m.Index == nil || label == "" {
		return nil
	}
	for i := range m.Index.Kinds {
		if m.Index.Kinds[i].Label == label {
			return &m.Index.Kinds[i]
		}
	}
	return nil
}

// indexSettings are the settings an index expression sees as conn: the connection without its
// secrets, with each setting that is not set as its default, or null.
func indexSettings(m *Module, connection map[string]any, secrets map[string]string) map[string]any {
	out := map[string]any{}
	if m != nil {
		for _, f := range m.Connection.Fields {
			if !f.Secret {
				out[f.Key] = f.Default
			}
		}
	}
	for k, v := range connection {
		if _, secret := secrets[k]; !secret {
			out[k] = v
		}
	}
	return out
}

// expectRows compares the listed rows with the expected ones, and describes the first
// difference. An expected row names standard fields, and "facts" and "links" by label.
// One expected as null must not be in the row; its name must be one that a row of kind can have,
// so that a misspelled name does not pass.
func expectRows(kind *contract.IndexKind, rows []IndexRow, want []map[string]any) string {
	if len(rows) != len(want) {
		return fmt.Sprintf("the index listed %d rows, expected %d", len(rows), len(want))
	}
	facts, links := map[string]bool{}, map[string]bool{}
	for _, f := range kind.Facts {
		facts[f.Label] = true
	}
	for _, l := range kind.Links {
		links[l.Label] = true
	}
	for i, w := range want {
		gotFacts, gotLinks := map[string]any{}, map[string]any{}
		for _, f := range rows[i].Facts {
			gotFacts[f.Label] = f.Text
		}
		for _, l := range rows[i].Links {
			gotLinks[l.Label] = l.Values
		}
		for _, k := range slices.Sorted(maps.Keys(w)) {
			var msg string
			switch k {
			case "facts":
				msg = expectLabelled(i, "fact", gotFacts, w[k], facts)
			case "links":
				msg = expectLabelled(i, "link", gotLinks, w[k], links)
			default:
				got, ok := rows[i].Fields[k]
				msg = expectValue(i, "field "+k, got, ok, w[k], slices.Contains(kind.KnownFields(), k))
			}
			if msg != "" {
				return msg
			}
		}
	}
	return ""
}

// expectLabelled compares a row's facts or links with the expected ones, by label. A want of
// null says the row must have none.
func expectLabelled(row int, what string, got map[string]any, want any, known map[string]bool) string {
	if want == nil && len(got) > 0 {
		return fmt.Sprintf("row %d has the %s %q, expected none", row, what, slices.Sorted(maps.Keys(got))[0])
	}
	m, _ := want.(map[string]any)
	for _, label := range slices.Sorted(maps.Keys(m)) {
		v, ok := got[label]
		if msg := expectValue(row, fmt.Sprintf("%s %q", what, label), v, ok, m[label], known[label]); msg != "" {
			return msg
		}
	}
	return ""
}

// expectValue compares one value of a row with the expected one. ok says the row has it, known
// that a row of this index entry can.
func expectValue(row int, name string, got any, ok bool, want any, known bool) string {
	switch {
	case want == nil && !known:
		return fmt.Sprintf("row %d: this index entry cannot have the %s", row, name)
	case want == nil && ok:
		g, _ := json.Marshal(got)
		return fmt.Sprintf("row %d %s is %.300s, expected none", row, name, g)
	case want == nil:
		return ""
	case !ok:
		return fmt.Sprintf("row %d has no %s", row, name)
	}
	return differs(fmt.Sprintf("row %d %s", row, name), got, want)
}

func differs(what string, got, want any) string {
	if reflect.DeepEqual(normal(got), normal(want)) {
		return ""
	}
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	return fmt.Sprintf("%s is %.300s, expected %.300s", what, g, w)
}

// expectOutput compares out with the expected values, and describes the first difference.
func expectOutput(out map[string]any, expect map[string]any) string {
	for _, k := range slices.Sorted(maps.Keys(expect)) {
		want := expect[k]
		got, ok := outputAt(out, k)
		if !ok {
			return fmt.Sprintf("the output has no %s", where(k))
		}
		if !reflect.DeepEqual(normal(got), normal(want)) {
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			return fmt.Sprintf("%s is %.300s, expected %.300s", where(k), g, w)
		}
	}
	return ""
}

func where(k string) string {
	if strings.HasPrefix(k, "/") {
		return "output" + k
	}
	return "output." + k
}

// outputAt finds k in out: a JSON pointer when it starts with /, otherwise a top-level key.
func outputAt(out map[string]any, k string) (any, bool) {
	if !strings.HasPrefix(k, "/") {
		v, ok := out[k]
		return v, ok
	}
	var node any = normal(out)
	for _, t := range pointerTokens(k) {
		switch n := node.(type) {
		case map[string]any:
			v, ok := n[t]
			if !ok {
				return nil, false
			}
			node = v
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(n) {
				return nil, false
			}
			node = n[i]
		default:
			return nil, false
		}
	}
	return node, true
}

// runOp runs an operation that takes the connection.
func runOp(ctx context.Context, c Connector, op string, conn map[string]any, query string) (map[string]any, error) {
	switch op {
	case "test":
		if t, ok := c.(Tester); ok {
			return t.Test(ctx, conn)
		}
	case "discover":
		if d, ok := c.(Discoverer); ok {
			return d.Discover(ctx, conn)
		}
	case "classify":
		if cl, ok := c.(Classifier); ok {
			classes, err := cl.FieldClasses(ctx, conn)
			if err != nil {
				return nil, err
			}
			out := map[string]any{}
			for k, v := range classes {
				out[k] = map[string]any{"class": v.Class, "kind": v.Kind}
			}
			return out, nil
		}
	case "search":
		if s, ok := c.(Searcher); ok {
			return s.Search(ctx, conn, Query{Text: query, Limit: 10})
		}
	case "poll":
		if p, ok := c.(Poller); ok {
			return p.Poll(ctx, conn, PollQuery{MaxEvents: 10})
		}
	}
	return nil, invalidf("the connector has no %s", op)
}

// normal is v as encoding/json reads it, so that numbers compare equal.
func normal(v any) any {
	raw, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}
