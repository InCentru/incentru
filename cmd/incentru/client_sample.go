// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const (
	// sampleFew is how many records the privacy preview asks a system for.
	sampleFew = 5
	// samplePages is how many pages of a list it reads while they hold nothing.
	samplePages = 5
	// sampleTime is how long the system has to answer.
	sampleTime = 10 * time.Second
	// person is the kind of an index's entry that lists people.
	person = "person"
)

var (
	// sampleLimits are the inputs by which an action is told how many to give.
	sampleLimits = []string{"max", "limit", "max_results", "max_items", "max_rows", "max_events", "per_page", "page_size", "top", "count", "size_limit"}
	// sampleFields are the inputs that name the fields to give, or facts to work out beside them:
	// without them a record is whole and as the system has it.
	sampleFields = []string{"attributes", "fields", "select", "properties", "columns", "facts"}
)

// sampleKind is the entry of c's index the preview reads through: the one that lists people, else the
// first. It is nil when c has no index.
func sampleKind(c local.Connection, mod *connector.Module) *contract.IndexKind {
	var spec *contract.Index
	if mod != nil {
		spec = mod.Index
	}
	if spec == nil && c.Index != nil {
		spec = c.Index.Spec
	}
	if spec == nil || len(spec.Kinds) == 0 {
		return nil
	}
	if i := slices.IndexFunc(spec.Kinds, func(k contract.IndexKind) bool { return k.Kind == person }); i >= 0 {
		return &spec.Kinds[i]
	}
	return &spec.Kinds[0]
}

// listsPeople says that the entry of an index lists people.
func listsPeople(k *contract.IndexKind) bool { return k != nil && k.Kind == person }

// sampleAction is the module's read-only action whose required inputs all have a default in the
// input schema, one that lists or searches before any other, or "".
func sampleAction(mod *connector.Module) string {
	if mod == nil {
		return ""
	}
	found := ""
	for _, key := range mod.ActionKeys() {
		a := mod.Actions[key]
		if a == nil || !a.ReadOnly || len(a.Require) > 0 || len(sampleInput(a.InputSchema)) < len(required(a.InputSchema)) {
			continue
		}
		if strings.HasPrefix(key, "list") || strings.HasPrefix(key, "search") {
			return key
		}
		found = cmp.Or(found, key)
	}
	return found
}

// required lists the required inputs of an input schema.
func required(schema map[string]any) []string {
	var out []string
	list, _ := schema["required"].([]any)
	for _, r := range list {
		if s, ok := r.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// sampleInput is the input that reads records: each required input set to its default.
func sampleInput(schema map[string]any) map[string]any {
	in := map[string]any{}
	props, _ := schema["properties"].(map[string]any)
	for _, r := range required(schema) {
		if p, ok := props[r].(map[string]any); ok {
			if d, ok := p["default"]; ok {
				in[r] = d
			}
		}
	}
	return in
}

// limits are the inputs of schema that ask for few records, each set to n or to the nearest number
// the action allows.
func limits(schema map[string]any, n int) map[string]int {
	out := map[string]int{}
	props, _ := schema["properties"].(map[string]any)
	set := func(key string) {
		p, _ := props[key].(map[string]any)
		if p["type"] != "integer" {
			return
		}
		at := n
		if least, ok := p["minimum"].(float64); ok {
			at = max(at, int(math.Ceil(least)))
		}
		if most, ok := p["maximum"].(float64); ok {
			at = min(at, int(most))
		}
		out[key] = at
	}
	for _, key := range sampleLimits {
		set(key)
	}
	if len(out) == 0 {
		set("first") // beside another limit it is where a list starts
	}
	return out
}

// sampleList is kind changed to give the first n things, each of them whole.
func sampleList(kind *contract.IndexKind, schema map[string]any, n int) *contract.IndexKind {
	k := *kind
	k.Input = maps.Clone(kind.Input)
	drop := sampleFields
	if k.Next != nil {
		drop = append(slices.Clone(drop), k.Next.Input) // only a search of all of them needs its pages
	}
	must := required(schema)
	for _, key := range drop {
		if !slices.Contains(must, key) {
			delete(k.Input, key)
		}
	}
	for key, at := range limits(schema, n) {
		if k.Next != nil && key == k.Next.Input {
			continue
		}
		if k.Input == nil {
			k.Input = map[string]string{}
		}
		k.Input[key] = strconv.Itoa(at)
	}
	return &k
}

// sampleRecords finds the records in an action's output: the output itself when it is a list,
// else the flattest list of records an object holds, else the object itself.
func sampleRecords(out any) []map[string]any {
	switch v := out.(type) {
	case []any:
		return firstRecords(v)
	case map[string]any:
		if best := flattest(v, nil); best != nil {
			return firstRecords(best)
		}
		if !slices.ContainsFunc(slices.Collect(maps.Values(v)), func(x any) bool { l, ok := x.([]any); return ok && len(l) == 0 }) {
			return []map[string]any{v}
		}
	}
	return nil
}

func firstRecords(list []any) []map[string]any {
	var out []map[string]any
	for _, item := range list {
		if m, ok := item.(map[string]any); ok && len(out) < sampleFew {
			out = append(out, m)
		}
	}
	return out
}

// flattest is the list of records in out whose first record has the most plain values: a list of
// rows rather than of nested entries. ok, when not nil, says which lists count.
func flattest(out map[string]any, ok func([]any) bool) []any {
	var best []any
	most := -1
	for _, k := range slices.Sorted(maps.Keys(out)) {
		l, _ := out[k].([]any)
		if len(l) == 0 || ok != nil && !ok(l) {
			continue
		}
		first, isRecord := l[0].(map[string]any)
		if !isRecord {
			continue
		}
		plain := 0
		for _, x := range first {
			switch x.(type) {
			case string, float64, bool:
				plain++
			}
		}
		if plain > most {
			best, most = l, plain
		}
	}
	return best
}

// asRows gives the listed things as the flattest list of the output has them, when one holds the
// same things in the same order, and as they were listed otherwise.
func asRows(out map[string]any, listed []connector.IndexRow) []any {
	same := func(l []any) bool {
		if len(l) != len(listed) {
			return false
		}
		for i, p := range listed {
			row, _ := l[i].(map[string]any)
			id := p.Fields["id"]
			if id == nil || !slices.ContainsFunc(slices.Collect(maps.Values(row)), func(v any) bool { return fmt.Sprint(v) == fmt.Sprint(id) }) {
				return false
			}
		}
		return true
	}
	if rows := flattest(out, same); rows != nil {
		return rows
	}
	rows := make([]any, len(listed))
	for i, p := range listed {
		rows[i] = p.Raw
	}
	return rows
}

// readFew reads the first few things of kind. People whose account is on come first, and then those
// with the most fields.
func readFew(ctx context.Context, kind *contract.IndexKind, conf map[string]any, read connector.IndexRead) ([]map[string]any, error) {
	type thing struct {
		record map[string]any
		off    bool
	}
	var found []thing
	var last map[string]any
	pages := 0
	_, err := connector.ListIndex(ctx, kind, conf, time.Time{}, func(ctx context.Context, action string, in map[string]any) (map[string]any, error) {
		out, err := read(ctx, action, in)
		last = out
		return out, err
	}, func(listed []connector.IndexRow) bool {
		pages++
		for i, row := range asRows(last, listed) {
			if m, ok := row.(map[string]any); ok && len(found) < sampleFew {
				found = append(found, thing{m, listed[i].Fields["off"] == true})
			}
		}
		return len(found) == 0 && pages < samplePages
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(found, func(a, b thing) int {
		if a.off != b.off {
			if a.off {
				return 1
			}
			return -1
		}
		return len(b.record) - len(a.record)
	})
	out := make([]map[string]any, len(found))
	for i, p := range found {
		out[i] = p.record
	}
	return out, nil
}

// sampleWait is how long a system has to give a record.
func (o *nodeOps) sampleWait() time.Duration { return cmp.Or(o.sampleTime, sampleTime) }

// errTooLarge is a read whose answer was too large to take, which largeAnswer tells from its words:
// those of the run and those of a connector.
var (
	errTooLarge = errors.New("the answer is too large")
	largeAnswer = regexp.MustCompile(`is larger than \d+ bytes`)
)

// sampleRead reads from c as an index does: with actions that change nothing. An answer that is
// too large is errTooLarge.
func (o *nodeOps) sampleRead(store *local.Store, data local.Data, c local.Connection, registry *connector.Registry) func(context.Context, string, map[string]any) (any, error) {
	return func(ctx context.Context, action string, input map[string]any) (any, error) {
		if impl, act, ok := registry.Action(c.Connector, action); !ok || !connector.IsReadOnly(impl, act, input) {
			return nil, fmt.Errorf("%s %s changes things, and this only reads", c.Connector, action)
		}
		raw, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		r, err := runOnConnection(ctx, o.directory, o.locksFile, o.getenv, store, data, c, quietLog(), "local-sample-",
			func(conn *agentv2.Connection) *agentv2.Task {
				return &agentv2.Task{TimeoutMs: uint64(o.sampleWait().Milliseconds()), Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
					Connector: c.Connector, Action: action, InputJson: raw, Connection: conn}}}
			})
		if err != nil {
			return nil, err
		}
		if r.GetSucceeded() == nil {
			e := r.GetFailed().GetError()
			if largeAnswer.MatchString(e.GetMessage()) {
				return nil, errTooLarge
			}
			return nil, &connector.Error{Code: e.GetCode(), Message: e.GetMessage()}
		}
		var out any
		err = json.Unmarshal(r.GetSucceeded().GetOutputJson(), &out)
		return out, err
	}
}

func (o *nodeOps) Sample(ctx context.Context, name string) (client.SampleView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.SampleView{}, err
	}
	i := data.Find(name)
	if i < 0 || !o.manages(ctx) && !o.sees(ctx, data.Connections[i].ID) {
		return client.SampleView{}, noSystem(name)
	}
	c := data.Connections[i]
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.SampleView{}, err
	}
	mod := registry.Module(c.Connector)
	kind, action := sampleKind(c, mod), sampleAction(mod)
	v := client.SampleView{Records: []map[string]any{}, People: listsPeople(kind)}
	if kind == nil && action == "" {
		v.Problem = i18n.Tc(ctx, "%s only answers when it is told what to look for", c.Name)
		v.Advice = i18n.Tc(ctx, "Nothing is wrong with your settings.")
		return v, nil
	}

	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Sample, System: c.Name})
	defer job.End()
	started := time.Now()
	reading, cancel := context.WithTimeout(ctx, o.sampleWait())
	defer cancel()
	read := o.sampleRead(store, data, c, registry)
	// fewer asks for a few records, and for one when the answer is too large.
	fewer := func(ask func(n int) ([]map[string]any, error)) ([]map[string]any, error) {
		got, err := ask(sampleFew)
		if errors.Is(err, errTooLarge) {
			got, err = ask(1)
		}
		return got, err
	}
	var got []map[string]any
	listed := kind != nil
	if listed {
		got, err = fewer(func(n int) ([]map[string]any, error) {
			return readFew(reading, sampleList(kind, mod.InputSchema(kind.Action), n), indexConfig(c, mod),
				func(ctx context.Context, action string, in map[string]any) (map[string]any, error) {
					out, err := read(ctx, action, in)
					m, _ := out.(map[string]any)
					return m, err
				})
		})
		// A system may be set up without what its integration can list.
		var failed *connector.Error
		if action != "" && errors.As(err, &failed) && failed.Code == agentv2.ErrorCode_ERROR_CODE_NOT_FOUND {
			listed, v.People = false, false
		}
	}
	if !listed {
		got, err = fewer(func(n int) ([]map[string]any, error) {
			schema := mod.InputSchema(action)
			in := sampleInput(schema)
			for key, at := range limits(schema, n) {
				in[key] = at
			}
			out, err := read(reading, action, in)
			return sampleRecords(out), err
		})
	}
	took := time.Since(started)
	v.TookMS = took.Milliseconds()
	switch {
	case err != nil:
		if doing.Stopped(ctx) {
			return client.SampleView{}, stoppedProblem(ctx)
		}
		if ctx.Err() != nil {
			return client.SampleView{}, ctx.Err()
		}
		v.Problem, v.Advice = o.sampleProblem(ctx, c, err, took, reading.Err() != nil)
		v.Details = err.Error()
	case len(got) == 0 && v.People:
		v.Problem = i18n.Tc(ctx, "%s has no people yet", c.Name)
		v.Advice = i18n.Tc(ctx, "Ask again once somebody is in it.")
	case len(got) == 0:
		v.Problem = i18n.Tc(ctx, "%s has nothing to show yet", c.Name)
		v.Advice = i18n.Tc(ctx, "Ask again once something is in it.")
	}
	for _, r := range got {
		v.Records = append(v.Records, withoutData(ctx, r).(map[string]any))
	}
	return v, nil
}

// sampleProblem says in plain words why c gave no records, and the one thing to do about it. late
// says that the time to answer was over.
func (o *nodeOps) sampleProblem(ctx context.Context, c local.Connection, err error, took time.Duration, late bool) (problem, advice string) {
	if errors.Is(err, errTooLarge) {
		return i18n.Tc(ctx, "%s gave more than fits here", c.Name), i18n.Tc(ctx, "Nothing is wrong with your settings.")
	}
	var failed testConnectionFailed
	var e *connector.Error
	if errors.As(err, &e) {
		failed = testConnectionFailed{e.Message, e.Code}
	}
	kind, title, fix := describeFailure(i18n.From(ctx), o.directory, o.locksFile, o.getenv, c.Connector, failed)
	if late {
		kind = "timeout"
	}
	switch kind {
	case "timeout":
		n := max(1, int(took.Round(time.Second)/time.Second))
		return i18n.Nc(ctx, n, "%[2]s did not answer in %[1]d second", "%[2]s did not answer in %[1]d seconds", n, c.Name),
			i18n.Tc(ctx, "Nothing is wrong with your settings.")
	case "denied":
		return i18n.Tc(ctx, "%s did not accept the sign-in", c.Name), fix
	case "failed", "invalid", "not_found":
		return i18n.Tc(ctx, "%s did not give a record", c.Name), i18n.Tc(ctx, "Its own check can say why.")
	}
	return strings.TrimSuffix(title, "."), fix
}

// withoutData is v with what each value is, and its size, in place of every value that is not text.
func withoutData(ctx context.Context, v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = withoutData(ctx, item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = withoutData(ctx, item)
		}
		return out
	case string:
		kind, size := masking.NotText(x)
		if kind == "" {
			return x
		}
		much := fmt.Sprintf("%d KB", max(1, (size+512)>>10))
		if size >= 1<<20 {
			much = fmt.Sprintf("%d MB", (size+1<<19)>>20)
		}
		what := ""
		switch kind {
		case masking.Photo:
			what = i18n.Tc(ctx, "a photo, %s", much)
		case masking.Certificate:
			what = i18n.Tc(ctx, "a certificate, %s", much)
		default:
			what = i18n.Tc(ctx, "a file, %s", much)
		}
		return map[string]any{client.NotTextKey: what}
	}
	return v
}

// sendable is v without what withoutData put in it, and whether anything is left of it.
func sendable(v any) (any, bool) {
	switch x := v.(type) {
	case map[string]any:
		if x[client.NotTextKey] != nil && len(x) == 1 {
			return nil, false
		}
		out := make(map[string]any, len(x))
		for k, item := range x {
			if left, ok := sendable(item); ok {
				out[k] = left
			}
		}
		return out, len(out) > 0 || len(x) == 0
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			if left, ok := sendable(item); ok {
				out = append(out, left)
			}
		}
		return out, len(out) > 0 || len(x) == 0
	}
	return v, true
}
