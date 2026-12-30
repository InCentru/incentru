// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"sync"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"

	"github.com/InCentru/incentru/internal/masking"
)

// signsLib gives the columns of a task's table signs, the signs of a spam sign-up. No other
// expression has it: an action's output, an input or a condition reaches the AI tool, which gets
// signs only for a field the person gave hints.
type signsLib struct{}

func (signsLib) CompileOptions() []cel.EnvOption {
	return []cel.EnvOption{cel.Function("signs",
		cel.Overload("signs_string", []*cel.Type{cel.StringType}, cel.ListType(cel.StringType),
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				return types.NewStringList(types.DefaultTypeAdapter, masking.Signs(textOf(v)))
			})),
		cel.Overload("signs_string_string", []*cel.Type{cel.StringType, cel.StringType}, cel.ListType(cel.StringType),
			cel.BinaryBinding(func(login, name ref.Val) ref.Val {
				value := textOf(login)
				signs := append(masking.Signs(value), masking.DisplaySigns(value, textOf(name))...)
				return types.NewStringList(types.DefaultTypeAdapter, signs)
			})))}
}

func (signsLib) ProgramOptions() []cel.ProgramOption { return nil }

var (
	columnEnv = sync.OnceValues(func() (*cel.Env, error) {
		e, err := env()
		if err != nil {
			return nil, err
		}
		return e.Extend(cel.Lib(signsLib{}))
	})
	columnProgs sync.Map // expression → cel.Program
)

// columnProgram is program for a column of a task's table, which can call signs too.
func columnProgram(expr string) (cel.Program, error) {
	if p, ok := columnProgs.Load(expr); ok {
		return p.(cel.Program), nil
	}
	e, err := columnEnv()
	if err != nil {
		return nil, err
	}
	ast, iss := e.Compile(expr)
	if iss.Err() != nil {
		return nil, iss.Err()
	}
	p, err := e.Program(ast, cel.CostLimit(1_000_000), sortCosts)
	if err != nil {
		return nil, err
	}
	columnProgs.Store(expr, p)
	return p, nil
}

// EvalColumn is EvalTask for a column of a task's table, which can call signs too.
func EvalColumn(expr string, vars map[string]any) (any, error) {
	p, err := columnProgram(expr)
	if err != nil {
		return nil, err
	}
	return evalProgram(p, vars)
}
