// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"regexp"
	"sort"
	"strings"
	"sync"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// Expressions and templates are CEL: no loops, no side effects, no access to the host. The
// environment is CEL's standard library only, as on the control plane, and every name in the
// namespace is dynamically typed.
//
// The bounds are checked before compiling: comprehension macros amplify (N nested macros over K
// items yield K^N), so the source length, the macro count and the nesting depth are capped, and
// so is the size of the result. A cost limit guards evaluation as well.

const (
	maxExprLen     = 2048
	maxMacros      = 2
	maxNest        = 32
	maxResultItems = 10000
	maxCost        = 10_000_000
)

var (
	macroRe    = regexp.MustCompile(`\.\s*(?:map|filter|all|exists|exists_one)\s*\(`)
	templateRe = regexp.MustCompile(`(?s)\{\{(.*?)\}\}`)
	programs   sync.Map // expr + "\x00" + names → cel.Program
)

func checkComplexity(expr string) error {
	if n := len([]rune(expr)); n > maxExprLen {
		return errorf("expression too long (%d > %d chars)", n, maxExprLen)
	}
	if n := len(macroRe.FindAllStringIndex(expr, -1)); n > maxMacros {
		return errorf("expression uses too many comprehension macros (%d > %d)", n, maxMacros)
	}
	depth, peak := 0, 0
	for _, r := range expr {
		switch r {
		case '(', '[', '{':
			depth++
			peak = max(peak, depth)
		case ')', ']', '}':
			depth = max(0, depth-1)
		}
	}
	if peak > maxNest {
		return errorf("expression nests too deeply (%d > %d)", peak, maxNest)
	}
	return nil
}

func program(expr string, names []string) (cel.Program, error) {
	key := expr + "\x00" + strings.Join(names, "\x00")
	if p, ok := programs.Load(key); ok {
		return p.(cel.Program), nil
	}
	if err := checkComplexity(expr); err != nil {
		return nil, err
	}
	opts := make([]cel.EnvOption, 0, len(names))
	for _, n := range names {
		opts = append(opts, cel.Variable(n, cel.DynType))
	}
	env, err := cel.NewEnv(opts...)
	if err != nil {
		return nil, errorf("invalid expression %s: %s", pyRepr(expr), err)
	}
	ast, iss := env.Compile(expr)
	if iss != nil && iss.Err() != nil {
		return nil, errorf("invalid expression %s: %s", pyRepr(expr), iss.Err())
	}
	prg, err := env.Program(ast, cel.CostLimit(maxCost))
	if err != nil {
		return nil, errorf("invalid expression %s: %s", pyRepr(expr), err)
	}
	programs.Store(key, prg)
	return prg, nil
}

// EvaluateExpr evaluates a CEL expression against a namespace (`input`, `steps`, `vars`, and
// `item`/`index` in a loop). An evaluation error names the expression and a fixed reason, never
// a value: CEL's own messages can quote the data they failed on.
func EvaluateExpr(expr string, ns map[string]any) (any, error) {
	names := make([]string, 0, len(ns))
	for k := range ns {
		names = append(names, k)
	}
	sort.Strings(names)
	prg, err := program(expr, names)
	if err != nil {
		return nil, err
	}
	out, _, err := prg.Eval(ns)
	if err != nil {
		return nil, errorf("expression %s failed to evaluate: %s", pyRepr(expr), evalReason(err))
	}
	switch v := out.(type) {
	case traits.Lister:
		if n, ok := v.Size().(types.Int); ok && n > maxResultItems {
			return nil, errorf("expression result too large (%d > %d items)", n, maxResultItems)
		}
	case traits.Mapper:
		if n, ok := v.Size().(types.Int); ok && n > maxResultItems {
			return nil, errorf("expression result too large (%d > %d items)", n, maxResultItems)
		}
	}
	return native(out)
}

func evalReason(err error) string {
	msg := err.Error()
	for _, r := range []string{"no such key", "no such attribute", "no matching overload",
		"division by zero", "modulus by zero", "operation cancelled: actual cost limit exceeded",
		"return error overflow", "index out of range"} {
		if strings.Contains(msg, r) {
			return r
		}
	}
	return "error"
}

// native converts a CEL value to a JSON-shaped Go value. Timestamps, durations and anything else
// become their string form.
func native(v ref.Val) (any, error) {
	switch t := v.(type) {
	case types.Null:
		return nil, nil
	case types.Bool:
		return bool(t), nil
	case types.Int:
		return int64(t), nil
	case types.Uint:
		return int64(t), nil
	case types.Double:
		return float64(t), nil
	case types.String:
		return string(t), nil
	case types.Bytes:
		return string(t), nil
	case traits.Mapper:
		out := map[string]any{}
		it := t.Iterator()
		for it.HasNext() == types.True {
			k := it.Next()
			key, err := native(k)
			if err != nil {
				return nil, err
			}
			val, err := native(t.Get(k))
			if err != nil {
				return nil, err
			}
			out[pyStr(key)] = val
		}
		return out, nil
	case traits.Lister:
		var out []any
		it := t.Iterator()
		for it.HasNext() == types.True {
			x, err := native(it.Next())
			if err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		if out == nil {
			out = []any{}
		}
		return out, nil
	case *types.Err:
		return nil, errorf("expression failed to evaluate: error")
	}
	if s, ok := v.ConvertToType(types.StringType).(types.String); ok {
		return string(s), nil
	}
	return pyStr(v.Value()), nil
}

// RenderTemplate renders each `{{ <cel-expr> }}` segment against the namespace; text outside the
// segments passes through. A null renders as nothing, anything else as Python's str().
func RenderTemplate(tmpl string, ns map[string]any) (string, error) {
	var firstErr error
	out := templateRe.ReplaceAllStringFunc(tmpl, func(seg string) string {
		if firstErr != nil {
			return ""
		}
		expr := pyStrip(templateRe.FindStringSubmatch(seg)[1])
		v, err := EvaluateExpr(expr, ns)
		if err != nil {
			firstErr = err
			return ""
		}
		if v == nil {
			return ""
		}
		return pyStr(v)
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}
