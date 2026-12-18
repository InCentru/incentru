// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
)

// LiveGlob is where a module keeps its live scenarios: tests against a real system, which
// create and delete objects there.
const LiveGlob = "tests/live/*.json"

// stepTimeout is how long one step of a live scenario may take.
const stepTimeout = time.Minute

// Scenario is a live test of a module, in tests/live/<name>.json. Its steps run in order against
// the system the connection names, and stop at the first failure; its cleanup steps always run.
//
// Every string may hold ${NAME}, filled from the environment file, then the process environment,
// then ${run} (six random hex characters, new on every run), then the values earlier steps saved.
// A string that is exactly ${NAME} takes the saved value as it is, number or object included.
type Scenario struct {
	Description string         `json:"description"`
	Connection  map[string]any `json:"connection"`
	// Secrets join the connection. No step's output may hold any of them.
	Secrets map[string]string `json:"secrets"`
	Steps   []Step            `json:"steps"`
	Cleanup []Step            `json:"cleanup"`
}

// Step is one call of a scenario: an action (op "invoke", the default) or one of the operations
// test, discover, classify, search and poll.
type Step struct {
	Op     string         `json:"op,omitempty"`
	Action string         `json:"action,omitempty"`
	Input  map[string]any `json:"input,omitempty"`
	Query  string         `json:"query,omitempty"`
	// Save names values of the output, by JSON pointer, for later steps.
	Save   map[string]string `json:"save,omitempty"`
	Expect struct {
		Output    map[string]any `json:"output,omitempty"`
		ErrorCode string         `json:"error_code,omitempty"`
	} `json:"expect"`
}

// StepResult is what one step did. A step for an action that changes the system runs twice: as
// a dry run first, which sends nothing, and then for real.
type StepResult struct {
	N      int    `json:"n"`
	Op     string `json:"op"`
	Action string `json:"action,omitempty"`
	DryRun bool   `json:"dry_run,omitempty"`
	OK     bool   `json:"ok"`
	MS     int64  `json:"ms"`
	Error  string `json:"error,omitempty"`
}

// LiveResult is the result of one scenario file.
type LiveResult struct {
	File    string       `json:"file"`
	OK      bool         `json:"ok"`
	Error   string       `json:"error,omitempty"`
	Steps   []StepResult `json:"steps"`
	Cleanup []StepResult `json:"cleanup,omitempty"`
}

// ParseEnv reads an environment file: NAME=value lines; blank lines and lines starting with #
// are skipped.
func ParseEnv(b []byte) (map[string]string, error) {
	env := map[string]string{}
	s := bufio.NewScanner(bytes.NewReader(b))
	for n := 1; s.Scan(); n++ {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !envName.MatchString(k) {
			return nil, fmt.Errorf("line %d is not NAME=value", n)
		}
		env[k] = v
	}
	return env, s.Err()
}

var (
	envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	varRef  = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
)

// RunLive runs every live scenario of the module whose directory is fsys. env holds the
// environment file's values and getenv reads the process environment; either may be nil.
func RunLive(ctx context.Context, fsys fs.FS, env map[string]string, getenv func(string) string) ([]LiveResult, error) {
	m, err := contract.Load(fsys, ".")
	if err != nil {
		return nil, err
	}
	conn, err := FromModule(m)
	if err != nil {
		return nil, err
	}
	names, _ := fs.Glob(fsys, LiveGlob)
	var out []LiveResult
	for _, name := range names {
		r := LiveResult{File: name}
		raw, err := fs.ReadFile(fsys, name)
		if err == nil {
			var sc Scenario
			if sc, err = decodeScenario(raw); err == nil {
				r = runScenario(ctx, conn, sc, &vars{env: env, getenv: getenv, run: runID(), saved: map[string]any{}})
				r.File = name
			}
		}
		if err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return out, nil
}

func decodeScenario(raw []byte) (Scenario, error) {
	var sc Scenario
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return sc, fmt.Errorf("the scenario does not decode: %w", err)
	}
	if len(sc.Steps) == 0 {
		return sc, errors.New("the scenario has no steps")
	}
	return sc, nil
}

func runID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// vars fills ${NAME} in a scenario.
type vars struct {
	env    map[string]string
	getenv func(string) string
	run    string
	saved  map[string]any
}

func (v *vars) value(name string) (any, bool) {
	if s, ok := v.env[name]; ok {
		return s, true
	}
	if v.getenv != nil {
		if s := v.getenv(name); s != "" {
			return s, true
		}
	}
	if name == "run" {
		return v.run, true
	}
	s, ok := v.saved[name]
	return s, ok
}

// fill returns x with every ${NAME} filled in.
func (v *vars) fill(x any) (any, error) {
	switch t := x.(type) {
	case string:
		if m := varRef.FindStringSubmatch(t); m != nil && m[0] == t {
			val, ok := v.value(m[1])
			if !ok {
				return nil, fmt.Errorf("${%s} has no value", m[1])
			}
			return val, nil
		}
		var missing string
		out := varRef.ReplaceAllStringFunc(t, func(ref string) string {
			name := ref[2 : len(ref)-1]
			val, ok := v.value(name)
			if !ok {
				missing = name
				return ref
			}
			if s, ok := val.(string); ok {
				return s
			}
			b, _ := json.Marshal(val)
			return string(b)
		})
		if missing != "" {
			return nil, fmt.Errorf("${%s} has no value", missing)
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			f, err := v.fill(e)
			if err != nil {
				return nil, err
			}
			out[k] = f
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			f, err := v.fill(e)
			if err != nil {
				return nil, err
			}
			out[i] = f
		}
		return out, nil
	}
	return x, nil
}

func (v *vars) fillMap(m map[string]any) (map[string]any, error) {
	if m == nil {
		return nil, nil
	}
	f, err := v.fill(m)
	if err != nil {
		return nil, err
	}
	return f.(map[string]any), nil
}

func runScenario(ctx context.Context, conn Connector, sc Scenario, v *vars) LiveResult {
	var r LiveResult
	connection, err := v.fillMap(sc.Connection)
	if connection == nil {
		connection = map[string]any{}
	}
	var secrets []string
	for _, k := range slices.Sorted(maps.Keys(sc.Secrets)) {
		if err != nil {
			break
		}
		var s any
		if s, err = v.fill(sc.Secrets[k]); err == nil {
			text := fmt.Sprint(s)
			connection[k] = text
			if text != "" {
				secrets = append(secrets, text)
			}
		}
	}
	if err != nil {
		r.Error = "connection: " + err.Error()
		return r
	}
	r.OK = true
	for i, st := range sc.Steps {
		results := runStep(ctx, conn, connection, secrets, st, i+1, v)
		r.Steps = append(r.Steps, results...)
		if !results[len(results)-1].OK {
			r.OK = false
			break
		}
	}
	for i, st := range sc.Cleanup {
		r.Cleanup = append(r.Cleanup, runStep(ctx, conn, connection, secrets, st, i+1, v)...)
	}
	return r
}

// runStep runs one step: a step for an action that changes the system runs as a dry run first,
// and only when that finds no problem, for real.
func runStep(ctx context.Context, conn Connector, connection map[string]any, secrets []string, st Step, n int, v *vars) []StepResult {
	op := cmp.Or(st.Op, "invoke")
	res := StepResult{N: n, Op: op, Action: st.Action}
	fail := func(format string, args ...any) []StepResult {
		res.Error = fmt.Sprintf(format, args...)
		return []StepResult{res}
	}
	input, err := v.fillMap(st.Input)
	if err != nil {
		return fail("input: %v", err)
	}
	if input == nil {
		input = map[string]any{}
	}
	expect, err := v.fillMap(st.Expect.Output)
	if err != nil {
		return fail("expect: %v", err)
	}
	query, err := v.fill(st.Query)
	if err != nil {
		return fail("query: %v", err)
	}
	var out []StepResult
	if op == "invoke" {
		action, ok := findAction(conn, st.Action)
		if !ok {
			return fail("the module has no action %q", st.Action)
		}
		if !IsReadOnly(conn, action, input) {
			dry := StepResult{N: n, Op: op, Action: st.Action, DryRun: true, OK: true}
			if p, ok := conn.(Prechecker); ok {
				if problems := p.Precheck(Call{Action: st.Action, Input: input, Connection: connection}); len(problems) > 0 {
					dry.OK = false
					dry.Error = "the dry run found problems: " + strings.Join(problems, "; ")
					return []StepResult{dry}
				}
			}
			out = append(out, dry)
		}
	}
	start := time.Now()
	sctx, cancel := context.WithTimeout(ctx, stepTimeout)
	var got map[string]any
	if op == "invoke" {
		got, err = conn.Invoke(sctx, Call{Action: st.Action, Input: input, Connection: connection, IdempotencyKey: v.run + fmt.Sprint(n)})
	} else {
		got, err = runOp(sctx, conn, op, connection, fmt.Sprint(query))
	}
	cancel()
	res.MS = time.Since(start).Milliseconds()
	res.Error = checkStep(got, err, st.Expect.ErrorCode, expect, secrets)
	if res.Error == "" {
		for _, name := range slices.Sorted(maps.Keys(st.Save)) {
			val, ok := outputAt(got, st.Save[name])
			if !ok {
				res.Error = fmt.Sprintf("save %s: the output has no %s", name, st.Save[name])
				break
			}
			v.saved[name] = val
		}
	}
	res.OK = res.Error == ""
	return append(out, res)
}

// checkStep compares what a call answered with what the step expects.
func checkStep(out map[string]any, err error, errorCode string, expect map[string]any, secrets []string) string {
	shown, _ := json.Marshal(out)
	if err != nil {
		shown = append(shown, err.Error()...)
	}
	for _, s := range secrets {
		// The output is JSON, where a secret holding characters such as & or " appears escaped.
		quoted, _ := json.Marshal(s)
		if bytes.Contains(shown, []byte(s)) || bytes.Contains(shown, quoted[1:len(quoted)-1]) {
			return "the answer holds a secret of the connection"
		}
	}
	if errorCode != "" {
		var e *Error
		if !errors.As(err, &e) {
			return fmt.Sprintf("expected the error %s, and the call answered %.300s", errorCode, shown)
		}
		if want, ok := moduleCodes[errorCode]; !ok || e.Code != want {
			return fmt.Sprintf("expected the error %s, and got %s (%s)", errorCode, e.Code, e.Text())
		}
		return ""
	}
	if err != nil {
		return "the call failed: " + err.Error()
	}
	return expectOutput(out, expect)
}

func findAction(c Connector, key string) (Action, bool) {
	for _, a := range c.Manifest().Actions {
		if a.Key == key {
			return a, true
		}
	}
	return Action{}, false
}

// Coverage lists which of the module's actions and operations the fixtures and live scenarios
// call; an index fixture calls its entry's action. The operations test and discover count when
// the module has them.
func Coverage(fsys fs.FS, m *Module) (covered, missing []string) {
	called := map[string]bool{}
	fixtures, _ := fs.Glob(fsys, "tests/*.json")
	for _, name := range fixtures {
		var f fixture
		if raw, err := fs.ReadFile(fsys, name); err == nil && json.Unmarshal(raw, &f) == nil {
			if k := indexEntry(m, f.Index); k != nil {
				called[k.Action] = true
			} else {
				called[callName(f.Op, f.Action)] = true
			}
		}
	}
	live, _ := fs.Glob(fsys, LiveGlob)
	for _, name := range live {
		var sc Scenario
		if raw, err := fs.ReadFile(fsys, name); err == nil && json.Unmarshal(raw, &sc) == nil {
			for _, st := range append(slices.Clone(sc.Steps), sc.Cleanup...) {
				called[callName(st.Op, st.Action)] = true
			}
		}
	}
	var want []string
	for _, op := range []string{"test", "discover"} {
		if slices.Contains(m.Capabilities, op) {
			want = append(want, op)
		}
	}
	want = append(want, m.ActionKeys()...)
	for _, k := range want {
		if called[k] {
			covered = append(covered, k)
		} else {
			missing = append(missing, k)
		}
	}
	return covered, missing
}

func callName(op, action string) string {
	if op == "" || op == "invoke" {
		return action
	}
	return op
}
