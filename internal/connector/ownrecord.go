// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/types"

	"github.com/InCentru/incentru/contract"
)

// A test of an added action needs answers that look like the system's. So a run of one notes what
// the answers were made of, and never what they held: the names of the fields the action itself
// names, and for each value its type, how it is written, and whether it is the same as an input or
// as a fixed value of the action. Everything else is dropped before anything leaves the run.

// Kinds of a Form.
const (
	FormObject = "object"
	FormList   = "list"
	FormText   = "text"
	FormInt    = "int"
	FormNumber = "number"
	FormBool   = "bool"
	FormNull   = "null"
)

// How a text can be written.
const (
	WrittenDate   = "date"
	WrittenTime   = "date-time"
	WrittenURL    = "uri"
	WrittenEmail  = "email"
	WrittenUUID   = "uuid"
	WrittenDigits = "digits"
)

// Form is what a value was made of, without the value.
type Form struct {
	Kind string `json:"kind"`
	// Fields are an object's, only those the action names.
	Fields map[string]Form `json:"fields,omitempty"`
	// Items are a list's first, at most maxFormItems.
	Items []Form `json:"items,omitempty"`
	// Written is how a text is written, or empty for any other text.
	Written string `json:"written,omitempty"`
	// True is a bool's value.
	True bool `json:"true,omitempty"`
	// Input is the input the value was the same as, and Fixed the text of the action it was the
	// same as.
	Input string `json:"input,omitempty"`
	Fixed string `json:"fixed,omitempty"`
}

// AnswerForm is what one answer was made of.
type AnswerForm struct {
	Status int  `json:"status"`
	Body   Form `json:"body"`
}

// RunForm is what one run of an added action got and was given.
type RunForm struct {
	Input map[string]Form `json:"input"`
	// Answers are by the name of the request: one, or the first two of a for_each. Those of a
	// request with pages are of its first page.
	Answers map[string][]AnswerForm `json:"answers"`
}

// Seen is told of each run of an added action that worked, by the action's key with
// contract.OwnPrefix.
type Seen func(action string, run RunForm)

const (
	maxFormItems  = 2
	maxFormDepth  = 10
	maxFormFields = 200
)

// ownForms notes the answers of one run.
type ownForms struct {
	names map[string]bool // the fields the action names
	fixed map[string]bool // its fixed texts
	input map[string]any

	mu      sync.Mutex
	answers map[string][]AnswerForm
}

// newOwnForms reads what a names. input is what the run was given.
func newOwnForms(a *contract.Action, input map[string]any) *ownForms {
	f := &ownForms{names: map[string]bool{}, fixed: map[string]bool{}, input: map[string]any{}, answers: map[string][]AnswerForm{}}
	for _, expr := range expressions(&Module{Actions: map[string]*contract.Action{"a": a}}) {
		x, err := parsed(expr)
		if err != nil {
			continue
		}
		ast.PreOrderVisit(x, ast.NewExprVisitor(func(x ast.Expr) {
			switch x.Kind() {
			case ast.SelectKind:
				f.names[x.AsSelect().FieldName()] = true
			case ast.LiteralKind:
				if s, ok := x.AsLiteral().(types.String); ok && s != "" {
					f.fixed[string(s)] = true
					for _, part := range strings.Split(string(s), ".") { // get(x, 'a.b', …)
						f.names[part] = true
					}
				}
			}
		}))
	}
	schemaNames(a.OutputSchema, f.names, 0)
	props, _ := a.InputSchema["properties"].(map[string]any)
	for name, p := range props {
		if v, ok := input[name]; ok && v != nil { // a name the action does not have says something of the caller
			f.input[name] = v
		}
		p, _ := p.(map[string]any)
		for _, v := range contract.PropertyEnum(p) {
			if s, ok := v.(string); ok && s != "" {
				f.fixed[s] = true
			}
		}
	}
	return f
}

// schemaNames adds the names of the fields schema describes.
func schemaNames(schema map[string]any, names map[string]bool, depth int) {
	if depth > maxFormDepth {
		return
	}
	props, _ := schema["properties"].(map[string]any)
	for name, p := range props {
		names[name] = true
		p, _ := p.(map[string]any)
		schemaNames(p, names, depth+1)
	}
	if items, ok := schema["items"].(map[string]any); ok {
		schemaNames(items, names, depth+1)
	}
}

// saw notes an answer to the request name, the first one or, with several, the first two. It never
// fails a run, whatever the answer is.
func (f *ownForms) saw(name string, several bool, parsed map[string]any) {
	if f == nil || parsed == nil {
		return
	}
	defer func() { _ = recover() }()
	f.mu.Lock()
	defer f.mu.Unlock()
	most := 1
	if several {
		most = maxFormItems
	}
	if len(f.answers[name]) >= most {
		return
	}
	status, _ := toFloat(parsed["status"])
	f.answers[name] = append(f.answers[name], AnswerForm{Status: int(status), Body: f.form(parsed["body"], 0, true)})
}

// done is what the run was made of.
func (f *ownForms) done() (out RunForm, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	f.mu.Lock()
	defer f.mu.Unlock()
	out = RunForm{Input: map[string]Form{}, Answers: f.answers}
	for name, v := range f.input {
		out.Input[name] = f.form(v, 0, false)
	}
	return out, true
}

var (
	uuidRE   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	digitsRE = regexp.MustCompile(`^[0-9]+$`)
)

// form is what v is made of. answer says v is of an answer, whose values can be an input's.
func (f *ownForms) form(v any, depth int, answer bool) Form {
	if depth > maxFormDepth {
		return Form{Kind: FormNull}
	}
	switch x := v.(type) {
	case nil:
		return Form{Kind: FormNull}
	case bool:
		return Form{Kind: FormBool, True: x}
	case map[string]any:
		out := Form{Kind: FormObject, Fields: map[string]Form{}}
		for k, e := range x {
			if f.names[k] && len(out.Fields) < maxFormFields {
				out.Fields[k] = f.form(e, depth+1, answer)
			}
		}
		return out
	case []any:
		out := Form{Kind: FormList}
		for _, e := range x[:min(len(x), maxFormItems)] {
			out.Items = append(out.Items, f.form(e, depth+1, answer))
		}
		return out
	case string:
		out := Form{Kind: FormText, Written: written(x)}
		if answer {
			out.Input = f.sameInput(x)
		}
		if out.Input == "" && f.fixed[x] {
			out.Fixed = x
		}
		return out
	}
	n, ok := toFloat(v)
	if !ok {
		return Form{Kind: FormNull}
	}
	out := Form{Kind: FormNumber}
	if n == math.Trunc(n) {
		out.Kind = FormInt
	}
	if answer {
		out.Input = f.sameInput(scalarText(v))
	}
	return out
}

// sameInput is the input whose value is written as s.
func (f *ownForms) sameInput(s string) string {
	if s == "" {
		return ""
	}
	var names []string
	for name, v := range f.input {
		switch v.(type) {
		case string, float64, int, int64:
			if scalarText(v) == s {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return ""
	}
	return slices.Min(names)
}

// written is how s is written, or "" for any text.
func written(s string) string {
	if _, err := time.Parse(time.DateOnly, s); err == nil {
		return WrittenDate
	}
	if _, err := time.Parse(time.RFC3339, s); err == nil {
		return WrittenTime
	}
	switch {
	case uuidRE.MatchString(s):
		return WrittenUUID
	case digitsRE.MatchString(s):
		return WrittenDigits
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			return WrittenURL
		}
	case strings.Contains(s, "@") && !strings.ContainsAny(s, " <"):
		if _, err := mail.ParseAddress(s); err == nil {
			return WrittenEmail
		}
	}
	return ""
}
