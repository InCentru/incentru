// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"sync"

	"cel.dev/cel-go/cel"

	"github.com/InCentru/incentru/contract"
)

// SitePage is one page of a site, as a module's recognise reads it.
type SitePage struct {
	Status int
	// Headers are the answer's headers, names in lower case.
	Headers map[string]string
	Text    string
	// Body is the page as JSON, or nil when it is not JSON.
	Body any
	// Host is the site's host, without a port, and Address what it answers at, without a slash
	// at the end.
	Host    string
	Address string
}

func (p SitePage) vars() map[string]any {
	headers := make(map[string]any, len(p.Headers))
	for k, v := range p.Headers {
		headers[k] = v
	}
	return map[string]any{"status": p.Status, "headers": headers, "text": p.Text, "body": p.Body, "host": p.Host, "address": p.Address}
}

// recogniseEnv is what a recognise rule can read: one page and the helper functions. It has no
// conn and nothing else of a connection.
var recogniseEnv = sync.OnceValues(func() (*cel.Env, error) {
	return cel.NewEnv(
		cel.Variable("status", cel.IntType),
		cel.Variable("headers", cel.MapType(cel.StringType, cel.StringType)),
		cel.Variable("text", cel.StringType),
		cel.Variable("body", cel.DynType),
		cel.Variable("host", cel.StringType),
		cel.Variable("address", cel.StringType),
		cel.Lib(helperLib{}),
	)
})

// recogniseCost bounds one expression. Looking for a few words in a page of a megabyte costs
// about a third of a million each.
const recogniseCost = 10_000_000

// maxSetting is the longest text a recognise rule can put in a field.
const maxSetting = 2048

// Recogniser is a module's recognise rule, ready to run.
type Recogniser struct {
	contract.Recognise
	home, page cel.Program
	set        map[string]cel.Program
}

// NewRecogniser compiles r.
func NewRecogniser(r contract.Recognise) (*Recogniser, error) {
	if err := r.Check(); err != nil {
		return nil, err
	}
	env, err := recogniseEnv()
	if err != nil {
		return nil, err
	}
	compile := func(what, expr string) (cel.Program, error) {
		if expr == "" {
			return nil, nil
		}
		ast, iss := env.Compile(expr)
		if iss.Err() != nil {
			return nil, fmt.Errorf("%s: %q does not compile: %w", what, expr, iss.Err())
		}
		return env.Program(ast, cel.CostLimit(recogniseCost))
	}
	out := &Recogniser{Recognise: r, set: map[string]cel.Program{}}
	if out.home, err = compile("home", r.Home); err != nil {
		return nil, err
	}
	if out.page, err = compile("if", r.If); err != nil {
		return nil, err
	}
	for field, expr := range r.Settings() {
		if out.set[field], err = compile("set."+field, expr); err != nil {
			return nil, err
		}
		if out.set[field] == nil {
			return nil, fmt.Errorf("set.%s: say what fills it", field)
		}
	}
	return out, nil
}

// holds says whether p is true of page. A rule that fails says nothing.
func holds(p cel.Program, page SitePage) bool {
	if p == nil {
		return false
	}
	v, _, err := p.Eval(page.vars())
	return err == nil && native(v) == true
}

// AtHome says whether the page at the address shows the system.
func (r *Recogniser) AtHome(page SitePage) bool { return holds(r.home, page) }

// AtPath says whether the page at Path shows the system.
func (r *Recogniser) AtPath(page SitePage) bool { return holds(r.page, page) }

// Settings are the fields the rule fills in from page. One it cannot work out is left out.
func (r *Recogniser) Settings(page SitePage) map[string]any {
	out := map[string]any{}
	for field, p := range r.set {
		v, _, err := p.Eval(page.vars())
		if err != nil {
			continue
		}
		switch x := native(v).(type) {
		case string:
			if x != "" && len(x) <= maxSetting {
				out[field] = x
			}
		case bool, float64:
			out[field] = x
		}
	}
	return out
}
