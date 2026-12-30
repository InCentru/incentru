// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
)

// Limits of an added action's texts, in characters: a person reads them before saying yes.
const (
	maxOwnTitle       = 60
	maxOwnDescription = 300
)

// ownKeyRE is the name of an added action, without contract.OwnPrefix.
var ownKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,35}$`)

// OwnKey says whether key can name an added action, without contract.OwnPrefix.
func OwnKey(key string) bool {
	return ownKeyRE.MatchString(key) && !strings.HasPrefix(key, contract.OwnPrefix)
}

// headerRE is an HTTP header's name.
var headerRE = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

// CheckAction checks action a, which a user wants beside module m under key (without
// contract.OwnPrefix); others are the actions added before, by the key they go by. It holds a to
// what a module's own action must meet, and refuses one that reads the connection's secrets, sets
// a header that signs in, leaves the connection's address, changes something while it says it
// only reads, or shows AI tools a value the integration hides. The run of an added action refuses
// the same (see ownRun), except the last, which only its expressions tell.
func CheckAction(m *Module, key string, a *contract.Action, others map[string]*contract.Action) []Problem {
	c := &checker{}
	m = m.Official()
	if !OwnKey(key) {
		c.errorf("key", "%q cannot name the action: use lower-case letters, digits and _, starting with a letter, at most 36, without %s in front",
			key, contract.OwnPrefix)
		return c.out
	}
	c.ownLanguage(m, key, a, others)
	c.action("", m, a)
	c.steps("", a)
	c.ownTexts(a)
	c.ownShown(m, a)
	for _, expr := range expressions(&Module{Actions: map[string]*contract.Action{key: a}}) {
		x, err := parsed(expr)
		if err != nil {
			c.errorf("", "the expression %q does not compile: %v", expr, err)
			continue
		}
		c.ownReads(m, expr, x)
	}
	refused := signingHeaders(m)
	if m.Key == "http" {
		refused = signingHeaders(apiModule("X-Api-Key"))
	}
	for i, r := range a.Requests {
		c.ownRequest(fmt.Sprintf("requests.%d", i), a, r, refused)
	}
	if strings.TrimSpace(a.Output) == "" {
		c.errorf("output", "say what the action returns, as a CEL object: {'ok': true} when the system answers with nothing to show")
	}
	if !a.ReadOnly && a.Undo.IsZero() {
		c.errorf("undo", "say what takes the change back: {\"action\": key, \"input\": {field: expression}} with an action of this integration, or false when nothing does")
	}
	for _, f := range slices.Sorted(maps.Keys(a.Classes)) {
		if a.Classes[f] == contract.ClassOrganisational && !(shownFields{classes: m.FieldClasses()}).shown(f) {
			c.warnf("classes", "%q is hidden from AI tools like a personal value, whatever its class here says: only the integration itself or the user can say a field identifies nobody", f)
		}
	}
	return c.out
}

// ownLanguage checks what the language itself allows, and that undo and preview name actions the
// integration or the user has.
func (c *checker) ownLanguage(m *Module, key string, a *contract.Action, others map[string]*contract.Action) {
	extra := map[string]*contract.Action{}
	for k, o := range others {
		bare := *o // what another added action names is not this one's problem
		bare.Undo, bare.Preview = contract.Undo{}, nil
		extra[k] = &bare
	}
	extra[contract.OwnPrefix+key] = a
	if err := m.WithActions(extra).CheckActions(); err != nil {
		c.errorf("", "%v", err)
	}
	if p := a.Preview; p != nil && p.Read != "" {
		read := m.Actions[p.Read]
		if read == nil {
			read = extra[p.Read]
		}
		if read != nil && !read.ReadOnly {
			c.errorf("preview.read", "%q changes something: a preview only reads", p.Read)
		}
	}
}

// ownTexts checks the words a person reads before saying yes.
func (c *checker) ownTexts(a *contract.Action) {
	if n := len([]rune(a.Title)); n > maxOwnTitle {
		c.errorf("title", "the title has %d characters: at most %d", n, maxOwnTitle)
	}
	if n := len([]rune(a.Description)); n > maxOwnDescription {
		c.errorf("description", "the description has %d characters: at most %d", n, maxOwnDescription)
	}
	for where, text := range map[string]string{"title": a.Title, "description": a.Description, "undo_note": a.UndoNote} {
		if strings.ContainsFunc(text, unicode.IsControl) {
			c.errorf(where, "write it on one line, without control characters")
		}
	}
	if raw, err := json.Marshal(a); err != nil {
		c.errorf("", "%v", err)
	} else if _, n := masking.CleanText(string(raw)); n > 0 {
		c.errorf("", "the action holds %d invisible characters: write it without them", n)
	}
	props, _ := a.InputSchema["properties"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(props)) {
		p, _ := props[name].(map[string]any)
		if d, _ := p["description"].(string); strings.TrimSpace(d) == "" {
			c.errorf("input_schema.properties."+name, "say what the input is: give it a description")
		}
	}
}

// ownReads refuses an expression that could read a secret of the connection. The connection is read
// by the name of a field that holds none, as conn.field, conn["field"] or get(conn, "field", …), and
// never as a whole.
func (c *checker) ownReads(m *Module, expr string, x ast.Expr) {
	named := map[int64]bool{} // uses of conn that name a field
	field := func(on ast.Expr, name string) {
		named[on.ID()] = true
		f, ok := m.Field(name)
		switch {
		case !ok:
			c.errorf("", "the expression %q reads conn.%s, which is not a field of the connection", expr, name)
		case hidden(m, m.FieldClasses(), f) || masking.SecretShaped(name):
			c.errorf("", "the expression %q reads conn.%s, which holds a secret: the integration signs the requests in by itself", expr, name)
		}
	}
	isConn := func(x ast.Expr) bool { return x.Kind() == ast.IdentKind && x.AsIdent() == "conn" }
	ast.PreOrderVisit(x, ast.NewExprVisitor(func(x ast.Expr) {
		switch x.Kind() {
		case ast.SelectKind:
			if on := x.AsSelect().Operand(); isConn(on) {
				field(on, x.AsSelect().FieldName())
			}
		case ast.CallKind:
			call := x.AsCall()
			if fn := call.FunctionName(); (fn == operators.Index || fn == "get") && !call.IsMemberFunction() &&
				len(call.Args()) >= 2 && isConn(call.Args()[0]) {
				if name, ok := fixedText(call.Args()[1]); ok {
					field(call.Args()[0], name)
				}
			}
		case ast.IdentKind:
			switch name := x.AsIdent(); {
			case name == "conn" && !named[x.ID()]:
				c.errorf("", "the expression %q reads the connection as a whole: name the field, as in conn.base_url", expr)
			case name == "token":
				c.errorf("", "the expression %q reads the sign-in's token, which only the integration does", expr)
			}
		}
	}))
}

// fixedText is the text of a string literal.
func fixedText(x ast.Expr) (string, bool) {
	if x.Kind() != ast.LiteralKind {
		return "", false
	}
	s, ok := x.AsLiteral().(types.String)
	return string(s), ok
}

var ownMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

func (c *checker) ownRequest(where string, a *contract.Action, r contract.Request, refused map[string]bool) {
	method := strings.ToUpper(r.Method)
	switch {
	case method != "" && !slices.Contains(ownMethods, method):
		c.errorf(where+".method", "%q is not a method: one of %s", r.Method, strings.Join(ownMethods, ", "))
	case a.ReadOnly && !readMethod(method):
		c.errorf(where+".method", "the action says it only reads, and a %s request can change something: use GET, or say \"read_only\": false", method)
	}
	if r.SignInWith != nil {
		c.errorf(where+".sign_in_with", "an added action signs in as its connection does")
	}
	for _, h := range slices.Sorted(maps.Keys(r.Headers)) {
		switch {
		case !headerRE.MatchString(h):
			c.errorf(where+".headers", "%q is not a header's name", h)
		case signs(refused, h):
			c.errorf(where+".headers", "an added action cannot set the header %s: the integration signs in and sets it", h)
		}
	}
	x, err := parsed(r.Path)
	if err != nil {
		return // reported with the action's other expressions
	}
	for _, p := range pathParts(x) {
		switch {
		case p.odd:
			c.errorf(where+".path", "write each value in the path as seg(value), as in \"'/tickets/' + seg(input.ticket)\", and the rest as fixed text; values after the ? go in query")
		case p.hole != "":
		case strings.Contains(p.text, "://") || strings.HasPrefix(p.text, "//") || strings.Contains(p.text, `\`):
			c.errorf(where+".path", "%q: the path starts from the connection's address, so it names no server", p.text)
		case slices.ContainsFunc(strings.Split(strings.ReplaceAll(strings.ToLower(p.text), "%2e", "."), "/"),
			func(s string) bool { return s == "." || s == ".." }):
			c.errorf(where+".path", "%q: the path cannot climb with . or ..", p.text)
		}
	}
}
