// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"maps"
	"slices"
	"strings"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"

	"github.com/InCentru/incentru/contract"
)

// Plain is what an added action does, worked out from its declaration rather than from what it says
// about itself, for the person who decides whether to keep it.
type Plain struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// Changes says the action changes something in the system.
	Changes bool `json:"changes"`
	// Calls are the requests it sends, as "POST /tickets/{ticket}/reopen".
	Calls []string `json:"calls"`
	// Asks and Gives are the names of its inputs and of the fields it returns.
	Asks  []string `json:"asks,omitempty"`
	Gives []string `json:"gives,omitempty"`
	// Undo is the title of the action that takes the change back; UndoNever says nothing does.
	Undo      string `json:"undo,omitempty"`
	UndoNever bool   `json:"undo_never,omitempty"`
}

// Describe says what a, an action beside module m, does. others are the other added actions, by
// the key they go by.
func Describe(m *Module, a *contract.Action, others map[string]*contract.Action) Plain {
	m = m.Official()
	props, _ := a.InputSchema["properties"].(map[string]any)
	p := Plain{Title: a.Title, Description: a.Description, Changes: !a.ReadOnly, Calls: calls(a),
		Asks: slices.Sorted(maps.Keys(props)), Gives: outputFields(a.OutputSchema), UndoNever: a.Undo.Never}
	if len(a.InputOrder) == len(p.Asks) {
		p.Asks = a.InputOrder
	}
	if u := a.Undo.Action; u != "" {
		p.Undo = u
		for _, from := range []map[string]*contract.Action{m.Actions, others} {
			if t := from[u]; t != nil && t.Title != "" {
				p.Undo = t.Title
			}
		}
	}
	return p
}

// Same is the key of module m's own action that does what the added action key (without
// contract.OwnPrefix) does: one with that key, or one that sends the same requests. It is empty
// when there is none.
func Same(m *Module, key string, a *contract.Action) string {
	m = m.Official()
	if m.Actions[key] != nil {
		return key
	}
	mine := shape(a)
	if len(mine) == 0 {
		return ""
	}
	for _, k := range m.ActionKeys() {
		if m.Actions[k].ReadOnly == a.ReadOnly && slices.Equal(shape(m.Actions[k]), mine) {
			return k
		}
	}
	return ""
}

// calls are the requests a sends, with the values of the call as {name}.
func calls(a *contract.Action) []string {
	out := []string{}
	for _, r := range a.Requests {
		out = append(out, requestLine(r, func(hole string) string { return "{" + hole + "}" }))
	}
	return out
}

// shape is calls without the names of the values.
func shape(a *contract.Action) []string {
	var out []string
	for _, r := range a.Requests {
		out = append(out, requestLine(r, func(string) string { return "{}" }))
	}
	return out
}

func requestLine(r contract.Request, hole func(string) string) string {
	method := strings.ToUpper(r.Method)
	if method == "" {
		method = "GET"
	}
	x, err := parsed(r.Path)
	if err != nil {
		return method + " " + r.Path
	}
	var b strings.Builder
	for _, p := range pathParts(x) {
		switch {
		case p.or:
			b.WriteString(" or ")
		case p.hole != "":
			b.WriteString(hole(p.hole))
		default:
			b.WriteString(p.text)
		}
	}
	path := b.String()
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return method + " " + path
}

// pathPart is a piece of a request's path: fixed text, or a value of the call (hole).
type pathPart struct {
	text, hole string
	// odd says the value is not written as one segment, so it could hold more of the path.
	odd bool
	// or stands between the two paths of a condition.
	or bool
}

func pathParts(x ast.Expr) []pathPart {
	var out []pathPart
	for _, p := range pieces(x) {
		if n := len(out); n > 0 && p.text != "" && out[n-1].text != "" {
			out[n-1].text += p.text
			continue
		}
		out = append(out, p)
	}
	return out
}

func pieces(x ast.Expr) []pathPart {
	if s, ok := fixedText(x); ok {
		return []pathPart{{text: s}}
	}
	if x.Kind() == ast.CallKind {
		call := x.AsCall()
		args := call.Args()
		switch call.FunctionName() {
		case operators.Add:
			return append(pieces(args[0]), pieces(args[1])...)
		case operators.Conditional:
			return append(append(pieces(args[1]), pathPart{or: true}), pieces(args[2])...)
		case "seg":
			return []pathPart{{hole: valueName(x)}}
		}
	}
	return []pathPart{{hole: valueName(x), odd: true}}
}

// valueName is the one input x reads, or "…" when it reads none or several.
func valueName(x ast.Expr) string {
	names := map[string]bool{}
	ast.PreOrderVisit(x, ast.NewExprVisitor(func(x ast.Expr) {
		if x.Kind() == ast.SelectKind {
			if s := x.AsSelect(); s.Operand().Kind() == ast.IdentKind && s.Operand().AsIdent() == "input" {
				names[s.FieldName()] = true
			}
		}
	}))
	if len(names) == 1 {
		for n := range names {
			return n
		}
	}
	return "…"
}
