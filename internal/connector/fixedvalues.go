// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"
)

// FixedValue is a text or a number an expression has written in it.
type FixedValue struct {
	Text   string
	Number bool
	// Field says the text names a field, or several with dots between them: a key of an object, or
	// what get() and [] look up.
	Field bool
}

// FixedValues are the texts and the numbers written in expr, as the expression reads them.
func FixedValues(expr string) ([]FixedValue, error) {
	x, err := parsed(expr)
	if err != nil {
		return nil, err
	}
	fields := map[int64]bool{}
	var out []FixedValue
	ast.PreOrderVisit(x, ast.NewExprVisitor(func(x ast.Expr) {
		switch x.Kind() {
		case ast.CallKind:
			call := x.AsCall()
			if fn := call.FunctionName(); (fn == "get" || fn == operators.Index) && !call.IsMemberFunction() && len(call.Args()) >= 2 {
				fields[call.Args()[1].ID()] = true
			}
		case ast.MapKind:
			for _, e := range x.AsMap().Entries() {
				fields[e.AsMapEntry().Key().ID()] = true
			}
		case ast.LiteralKind:
			switch v := x.AsLiteral().(type) {
			case types.String:
				out = append(out, FixedValue{Text: string(v), Field: fields[x.ID()]})
			case types.Bytes:
				out = append(out, FixedValue{Text: string(v)})
			case types.Int, types.Uint, types.Double:
				out = append(out, FixedValue{Text: fmt.Sprint(v.Value()), Number: true})
			}
		}
	}))
	return out, nil
}
