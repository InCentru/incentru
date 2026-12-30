// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/version"
)

// Problem is one thing CheckModule found wrong with a module.
type Problem struct {
	// Severity is "error" (the module does not meet the contract) or "warning".
	Severity string
	// Where names the part of the module, such as "actions.list_users.output_schema".
	Where   string
	Message string
	// UndoOnly is set when nothing but an undo is affected: the module's actions and tasks run,
	// and taking a change back fails.
	UndoOnly bool
}

func (p Problem) String() string {
	if p.Where == "" {
		return p.Severity + ": " + p.Message
	}
	return p.Where + ": " + p.Severity + ": " + p.Message
}

// MaxLogo is the largest logo file a module may have.
const MaxLogo = 16 << 10

var (
	moduleKeyRE   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)
	fieldKeyRE    = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	semverRE      = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
	personShapeRE = regexp.MustCompile(`(?i)mail|phone|name|user|login`)
)

// CheckModule checks the module whose directory is fsys against the contract: what any module
// must meet whatever its kind, and what its kind adds. It runs a wasm module's code in the
// sandbox to read its description, and runs the test fixtures in tests/*.json against a local
// server that gives each fixture's responses; it contacts nothing else.
func CheckModule(fsys fs.FS) []Problem {
	problems, _ := CheckModuleFixtures(fsys)
	return problems
}

// CheckModuleFixtures is CheckModule, and also returns the result of each fixture it ran.
func CheckModuleFixtures(fsys fs.FS) ([]Problem, []FixtureResult) {
	c := &checker{}
	c.check(fsys)
	return c.out, c.ran
}

func (c *checker) check(fsys fs.FS) {
	raw, err := fs.ReadFile(fsys, contract.File)
	if err != nil {
		c.errorf("", "cannot read %s: %v", contract.File, err)
		return
	}
	m, err := contract.Parse(raw)
	if err != nil {
		if ve := (*contract.VersionError)(nil); errors.As(err, &ve) {
			c.errorf(contract.File, "%v (this is incentru %s)", err, version.Version)
			return
		}
		c.errorf(contract.File, "%v", err)
		return
	}
	c.identity(m)
	c.logo(fsys, m)
	c.form(m)
	c.actions(m)
	c.privacy(m)
	if err := CheckIndex(m.Index); err != nil {
		c.errorf("index", "%v", err)
	}
	c.out = append(c.out, CheckTasks(m)...)
	switch m.Kind {
	case contract.KindBuiltin:
		c.builtin(m)
	case contract.KindDeclarative:
		c.declarative(m)
		if !c.failed() {
			c.declarativeFixtures(fsys)
		}
	case contract.KindWasm:
		c.wasm(fsys, m)
	}
}

// declarativeFixtures runs a declarative module's tests/*.json.
func (c *checker) declarativeFixtures(fsys fs.FS) {
	loaded, err := contract.Load(fsys, ".")
	if err != nil {
		c.errorf(contract.File, "%v", err)
		return
	}
	conn, err := FromModule(loaded)
	if err != nil {
		c.errorf(contract.File, "%v", err)
		return
	}
	c.fixtures(context.Background(), fsys, conn, loaded)
}

// Failed reports whether problems hold an error.
func Failed(problems []Problem) bool {
	return slices.ContainsFunc(problems, func(p Problem) bool { return p.Severity == "error" })
}

// Released are the problems of a module that is released, whose files can no longer change: an
// error that only makes an undo fail is a warning, since everything else in the module works.
func Released(problems []Problem) []Problem {
	out := slices.Clone(problems)
	for i := range out {
		if out[i].UndoOnly {
			out[i].Severity = "warning"
		}
	}
	return out
}

type checker struct {
	out []Problem
	ran []FixtureResult
}

func (c *checker) errorf(where, format string, args ...any) {
	c.out = append(c.out, Problem{Severity: "error", Where: where, Message: fmt.Sprintf(format, args...)})
}

func (c *checker) warnf(where, format string, args ...any) {
	c.out = append(c.out, Problem{Severity: "warning", Where: where, Message: fmt.Sprintf(format, args...)})
}

func (c *checker) identity(m *Module) {
	if m.Contract != contract.Version {
		c.errorf("contract", "say which contract the module follows: \"contract\": %d", contract.Version)
	}
	if !slices.Contains(contract.Kinds, m.Kind) {
		c.errorf("kind", "say what kind of module this is: one of %s", strings.Join(contract.Kinds, ", "))
	}
	if !moduleKeyRE.MatchString(m.Key) {
		c.errorf("key", "%q is not a key: lower-case letters, digits and _, starting with a letter, 2 to 41 characters", m.Key)
	}
	if strings.TrimSpace(m.Name) == "" {
		c.errorf("name", "the module has no name")
	}
	if !semverRE.MatchString(m.Version) {
		c.errorf("version", "%q is not a semantic version such as 1.0.0", m.Version)
	}
	if strings.TrimSpace(m.Publisher) == "" {
		c.errorf("publisher", "say who publishes the module")
	}
	if !slices.Contains(contract.Categories, m.Category) {
		c.errorf("category", "%q is not a category: one of %s", m.Category, strings.Join(contract.Categories, ", "))
	}
	switch d := m.Description; {
	case strings.TrimSpace(d) == "":
		c.errorf("description", "the module has no description")
	case strings.ContainsAny(d, "\n\r") || len([]rune(d)) > 140:
		c.errorf("description", "the description is one line of at most 140 characters")
	}
	if m.Docs != "" {
		if u, err := url.Parse(m.Docs); err != nil || u.Scheme != "https" || u.Host == "" {
			c.errorf("docs", "%q is not an https link", m.Docs)
		}
	}
	if m.Signature != nil {
		c.warnf("signature", "incentru does not verify module signatures; the signature is not checked")
	}
	for _, name := range m.Capabilities {
		if !slices.Contains(contract.Capabilities, name) {
			c.errorf("capabilities", "%q is not a capability: one of %s", name, strings.Join(contract.Capabilities, ", "))
		}
	}
}

func (c *checker) logo(fsys fs.FS, m *Module) {
	p, ok := contract.LocalPath(m.Logo)
	if !ok {
		c.errorf("logo", "name an SVG file inside the module's directory")
		return
	}
	raw, err := fs.ReadFile(fsys, p)
	if err != nil {
		c.errorf("logo", "cannot read %s: %v", p, err)
		return
	}
	if len(raw) > MaxLogo {
		c.errorf("logo", "%s is %d bytes; a logo is at most %d", p, len(raw), MaxLogo)
		return
	}
	if err := checkSVG(raw); err != nil {
		c.errorf("logo", "%s: %v", p, err)
	}
}

// CheckLogo accepts a logo as a module may ship it: SVG of at most MaxLogo bytes that runs
// nothing and loads nothing.
func CheckLogo(raw []byte) error {
	if len(raw) > MaxLogo {
		return fmt.Errorf("the logo is %d bytes; a logo is at most %d", len(raw), MaxLogo)
	}
	return checkSVG(raw)
}

// checkSVG accepts well-formed SVG with a viewBox that runs nothing and loads nothing.
func checkSVG(raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true
	root := true
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("not well-formed XML: %v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if root {
				if name != "svg" {
					return errors.New("the root element is not <svg>")
				}
				if !slices.ContainsFunc(t.Attr, func(a xml.Attr) bool { return a.Name.Local == "viewBox" }) {
					return errors.New("the <svg> has no viewBox")
				}
				root = false
			}
			switch name {
			case "script", "foreignobject", "image":
				return fmt.Errorf("a logo has no <%s>", t.Name.Local)
			}
			for _, a := range t.Attr {
				attr := strings.ToLower(a.Name.Local)
				if strings.HasPrefix(attr, "on") {
					return fmt.Errorf("a logo has no event attributes such as %s", a.Name.Local)
				}
				if attr == "href" && !strings.HasPrefix(strings.TrimSpace(a.Value), "#") {
					return errors.New("a logo links only inside itself (href=\"#...\")")
				}
			}
		case xml.Directive:
			return errors.New("a logo has no DTD or entity declarations")
		case xml.ProcInst:
			if t.Target != "xml" {
				return fmt.Errorf("a logo has no <?%s?> instruction", t.Target)
			}
		}
	}
	if root {
		return errors.New("there is no <svg> element")
	}
	return nil
}

func (c *checker) form(m *Module) {
	seen := map[string]bool{}
	if len(m.Connection.Fields) > 0 && len(m.Connection.Setup) == 0 {
		c.warnf("connection.setup", "say what to set up in the system before a connection works, such as the account and the rights it needs")
	}
	for i, f := range m.Connection.Fields {
		where := fmt.Sprintf("connection.fields[%d]", i)
		if f.Key != "" {
			where = "connection.fields." + f.Key
		}
		if !fieldKeyRE.MatchString(f.Key) {
			c.errorf(where, "%q is not a field key: lower-case letters, digits and _, starting with a letter", f.Key)
		}
		if seen[f.Key] {
			c.errorf(where, "the form has two fields %q", f.Key)
		}
		seen[f.Key] = true
		typ := cmpOr(f.Type, "string")
		if !slices.Contains(contract.FieldTypes, typ) {
			c.errorf(where, "%q is not a field type: one of %s", f.Type, strings.Join(contract.FieldTypes, ", "))
		}
		group := cmpOr(f.Group, "simple")
		if !slices.Contains(contract.FieldGroups, group) {
			c.errorf(where, "%q is not a group: simple or advanced", f.Group)
		}
		if f.Required && group != "simple" {
			c.errorf(where, "a required field belongs in the simple group")
		}
		if strings.TrimSpace(f.Label) == "" {
			c.errorf(where, "the field has no label")
		}
		if strings.TrimSpace(f.Help) == "" {
			c.errorf(where, "say what the field is and where to find it (help)")
		}
		if masking.SecretShaped(f.Key) && !f.Secret {
			c.errorf(where, "its name says it holds a secret: mark it \"secret\": true")
		}
		if f.Secret && f.Default != nil {
			c.errorf(where, "a secret field has no default")
		}
		if typ == "select" && len(f.Options) == 0 {
			c.errorf(where, "a select field lists its options")
		}
		if f.Pattern != "" {
			if _, err := regexp.Compile(f.Pattern); err != nil {
				c.errorf(where, "the pattern does not compile: %v", err)
			}
		}
		if f.Default != nil && !fitsType(f.Default, typ, f.Options) {
			c.errorf(where, "the default %v is not a %s", f.Default, typ)
		}
		if f.Required && f.Default != nil {
			c.warnf(where, "a required field with a default is never missing; make it optional")
		}
		if f.Link != nil {
			if strings.TrimSpace(f.Link.Label) == "" {
				c.errorf(where+".link", "the link has no label")
			}
			c.linkURL(m, where+".link", f.Link.URL)
		}
	}
	for kind, t := range m.Connection.Problems {
		where := "connection.problems." + kind
		if !slices.Contains(contract.ProblemKinds, kind) {
			c.errorf(where, "%q is not a problem kind: one of %s", kind, strings.Join(contract.ProblemKinds, ", "))
		}
		if strings.TrimSpace(t.Title) == "" && strings.TrimSpace(t.Fix) == "" {
			c.errorf(where, "say what went wrong (title) or how to fix it (fix)")
		}
	}
	if s := m.Connection.SignIn; s != nil {
		c.signIn(m, s)
	}
	for i, s := range m.ScriptSigns {
		where := fmt.Sprintf("script_signs %d", i+1)
		if err := s.Check(); err != nil {
			c.errorf(where, "%v", err)
		}
		for opt, key := range s.Options {
			if _, ok := m.Field(key); !ok || strings.TrimSpace(opt) == "" {
				c.errorf(where+".options", "%q must name a connection field", opt)
			}
		}
		for key := range s.Set {
			if f, ok := m.Field(key); !ok || f.Secret {
				c.errorf(where+".set", "%q must name a non-secret connection field", key)
			}
		}
	}
	if m.Recognise != nil {
		c.recognise(m, *m.Recognise)
	}
}

func (c *checker) recognise(m *Module, r contract.Recognise) {
	const where = "recognise"
	if _, err := NewRecogniser(r); err != nil {
		c.errorf(where, "%v", err)
	}
	if r.On == m.Key {
		c.errorf(where+".on", "it names this module itself")
	}
	for _, field := range slices.Sorted(maps.Keys(r.Settings())) {
		f, ok := m.Field(field)
		switch {
		case !ok && len(r.Set) == 0:
			c.errorf(where, "the module has no field base_url: say which fields the address fills (set)")
		case !ok:
			c.errorf(where+".set."+field, "%q names no field of the connection", field)
		case f.Secret:
			c.errorf(where+".set."+field, "%q is a secret, which no page gives", field)
		}
	}
}

// placeholderRE finds the {key} placeholders of a sign-in or link URL.
var placeholderRE = regexp.MustCompile(`\{([^{}]*)\}`)

// linkURL checks a URL that may start with or hold {key} placeholders of other fields.
func (c *checker) linkURL(m *Module, where, raw string) {
	if raw == "" {
		c.errorf(where, "the URL is empty")
		return
	}
	for _, p := range placeholderRE.FindAllStringSubmatch(raw, -1) {
		f, ok := m.Field(p[1])
		switch {
		case !ok:
			c.errorf(where, "{%s} names no field of the connection", p[1])
		case f.Secret:
			c.errorf(where, "{%s} is a secret, which never goes in a URL", p[1])
		}
	}
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "{") {
		c.errorf(where, "the URL starts with https:// or a {field}")
	}
}

func (c *checker) signIn(m *Module, s *contract.SignIn) {
	const where = "connection.sign_in"
	switch s.TheType() {
	case contract.SignInOAuth:
		c.oauthSignIn(m, where, s)
	case contract.SignInWordPress, contract.SignInNextcloud:
		c.passwordSignIn(m, where, s)
	default:
		c.errorf(where+".type", "%q is not a way to sign in: one of %s", s.Type, strings.Join(contract.SignInTypes, ", "))
	}
}

// passwordSignIn checks a sign-in in which the site itself makes a password for incentru.
func (c *checker) passwordSignIn(m *Module, where string, s *contract.SignIn) {
	c.linkURL(m, where+".address", s.Address)
	if s.AuthorizeURL != "" || s.TokenURL != "" || s.ClientID != "" || s.ClientSecret != "" || len(s.Scopes) > 0 || len(s.Params) > 0 {
		c.errorf(where, "a %s sign-in takes address and store, and none of authorize_url, token_url, client_id, client_secret, scopes and params", s.Type)
	}
	for _, from := range []string{"username", "password"} {
		if s.Store[from] == "" {
			c.errorf(where+".store", "say which field keeps the %s", from)
		}
	}
	for _, from := range slices.Sorted(maps.Keys(s.Store)) {
		to := s.Store[from]
		f, ok := m.Field(to)
		switch {
		case from != "username" && from != "password":
			c.errorf(where+".store."+from, "a %s sign-in gives a username and a password, and no %q", s.Type, from)
		case to == "":
		case !ok:
			c.errorf(where+".store."+from, "%q names no field of the connection", to)
		case from == "password" && !f.Secret:
			c.errorf(where+".store."+from, "a password is kept in a secret field, and %q is not one", to)
		}
	}
	if to := s.Store["username"]; to != "" && to == s.Store["password"] {
		c.errorf(where+".store", "the username and the password go in two fields")
	}
}

func (c *checker) oauthSignIn(m *Module, where string, s *contract.SignIn) {
	if s.Address != "" {
		c.errorf(where+".address", "only a wordpress or nextcloud sign-in has an address")
	}
	c.linkURL(m, where+".authorize_url", s.AuthorizeURL)
	c.linkURL(m, where+".token_url", s.TokenURL)
	if strings.TrimSpace(s.ClientID) == "" {
		c.errorf(where, "say the app's client_id")
	}
	for _, p := range placeholderRE.FindAllStringSubmatch(s.ClientID, -1) {
		if f, ok := m.Field(p[1]); !ok || f.Secret {
			c.errorf(where+".client_id", "{%s} names no field of the connection that is not secret", p[1])
		}
	}
	if len(s.Store) == 0 {
		c.errorf(where+".store", "say which field keeps the token (store)")
	}
	for from, to := range s.Store {
		f, ok := m.Field(to)
		switch {
		case !ok:
			c.errorf(where+".store."+from, "%q names no field of the connection", to)
		case (from == "refresh_token" || from == "access_token") && !f.Secret:
			c.errorf(where+".store."+from, "a token is kept in a secret field, and %q is not one", to)
		}
	}
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// fitsType reports whether v, decoded from JSON, is a value of a field of type typ.
func fitsType(v any, typ string, options []contract.Option) bool {
	switch typ {
	case "string", "text", "url":
		_, ok := v.(string)
		return ok
	case "integer":
		n, ok := v.(float64)
		return ok && n == float64(int64(n))
	case "number":
		_, ok := v.(float64)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "select":
		s, ok := v.(string)
		return ok && slices.ContainsFunc(options, func(o contract.Option) bool { return o.Value == s })
	case "list":
		_, ok := v.([]any)
		return ok
	}
	return true // json takes any value
}

// defaultClass is the class incentru gives field on every connection, or "".
func defaultClass(field string) string {
	switch {
	case masking.SecretShaped(field):
		return contract.ClassCredential
	case slices.Contains(masking.DefaultText, field):
		return contract.ClassText
	case slices.Contains(masking.DefaultPlain, field):
		return contract.ClassOrganisational
	}
	return ""
}

func (c *checker) actions(m *Module) {
	if len(m.Actions) == 0 {
		c.errorf("actions", "the module has no actions")
	}
	classed := map[string]map[string]string{} // field → class → action
	for _, k := range m.ActionKeys() {
		a := m.Actions[k]
		where := "actions." + k
		if !fieldKeyRE.MatchString(k) {
			c.errorf(where, "%q is not an action key: lower-case letters, digits and _, starting with a letter", k)
		}
		if strings.HasPrefix(k, contract.OwnPrefix) {
			c.errorf(where, "keys that start with %s are for the actions a user adds", contract.OwnPrefix)
		}
		c.action(where, m, a)
		for f, class := range a.Classes {
			f = strings.ToLower(f)
			if classed[f] == nil {
				classed[f] = map[string]string{}
			}
			classed[f][class] = k
		}
	}
	for _, f := range slices.Sorted(maps.Keys(classed)) {
		if len(classed[f]) > 1 {
			c.warnf("actions", "actions give %q different classes (%s); the strictest applies on every action",
				f, strings.Join(slices.Sorted(maps.Keys(classed[f])), ", "))
		}
	}
}

// action checks that action a says what it does, what it takes and what each field it returns holds.
func (c *checker) action(where string, m *Module, a *contract.Action) {
	if strings.TrimSpace(a.Title) == "" {
		c.errorf(where, "the action has no title")
	}
	if strings.TrimSpace(a.Description) == "" {
		c.errorf(where, "the action has no description")
	}
	c.schema(where+".input_schema", a.InputSchema)
	c.schema(where+".output_schema", a.OutputSchema)
	c.facts(where+".output_schema", "", a.OutputSchema, a)
	for _, f := range outputFields(a.OutputSchema) {
		if _, ok := classOf(m, a, f); !ok {
			c.errorf(where+".classes", "say what the output field %q holds: give it a class", f)
		}
	}
}

// facts checks that each fact of an output is one that an input asks for.
func (c *checker) facts(where, key string, p map[string]any, a *contract.Action) {
	if v, ok := p[contract.WordFact]; ok {
		input, _ := v.(string)
		asks := a.InputProperty(input)
		items, _ := asks["items"].(map[string]any)
		names, _ := items["enum"].([]any)
		if input == "" || asks["type"] != "array" || !slices.Contains(names, any(key)) {
			c.errorf(where, "%s names the input that asks for %q: a list whose items have an enum with %q in it", contract.WordFact, key, key)
		}
	}
	for _, in := range contract.InnerProperties(p) {
		c.facts(where+"."+in.Path, strings.TrimPrefix(in.Path, "properties."), in.Schema, a)
	}
}

// classOf is the class field has in action a's output: the action's, the module's or incentru's
// default.
func classOf(m *Module, a *contract.Action, field string) (string, bool) {
	for f, class := range a.Classes {
		if strings.EqualFold(f, field) {
			return class, true
		}
	}
	for f, class := range m.Privacy.Classes {
		if strings.EqualFold(f, field) {
			return class, true
		}
	}
	class := defaultClass(field)
	return class, class != ""
}

// schema checks that s is a JSON Schema object describing an object whose required names are
// all described.
func (c *checker) schema(where string, s map[string]any) {
	if s == nil {
		c.errorf(where, "describe it as a JSON Schema of an object: {\"type\": \"object\", ...}")
		return
	}
	if s["type"] != "object" {
		c.errorf(where, "the schema's type is \"object\"")
	}
	props, _ := s["properties"].(map[string]any)
	if req, ok := s["required"]; ok {
		names, ok := req.([]any)
		if !ok {
			c.errorf(where, "required is a list of property names")
		}
		for _, n := range names {
			if name, _ := n.(string); props[name] == nil {
				c.errorf(where, "%v is required and not described in properties", n)
			}
		}
	}
}

// outputFields are the lower-case names of every property schema describes, at any depth, that
// holds values: masking classes values, so an object, or a list of objects, takes the classes of
// the fields inside it.
func outputFields(schema map[string]any) []string {
	set := map[string]bool{}
	var walk func(s map[string]any)
	walk = func(s map[string]any) {
		if props, ok := s["properties"].(map[string]any); ok {
			for name, sub := range props {
				sm, _ := sub.(map[string]any)
				if !container(sm) {
					set[strings.ToLower(name)] = true
				}
				if sm != nil {
					walk(sm)
				}
			}
		}
		for _, key := range []string{"items", "additionalProperties"} {
			if sm, ok := s[key].(map[string]any); ok {
				walk(sm)
			}
		}
		for _, key := range []string{"anyOf", "oneOf", "allOf"} {
			if list, ok := s[key].([]any); ok {
				for _, x := range list {
					if sm, ok := x.(map[string]any); ok {
						walk(sm)
					}
				}
			}
		}
	}
	if schema != nil {
		walk(schema)
	}
	return slices.Sorted(maps.Keys(set))
}

// container reports whether schema describes an object with properties, or a list of such
// objects.
func container(schema map[string]any) bool {
	if schema == nil {
		return false
	}
	if schema["type"] == "array" {
		items, _ := schema["items"].(map[string]any)
		return container(items)
	}
	_, props := schema["properties"].(map[string]any)
	return schema["type"] == "object" && props
}

func (c *checker) privacy(m *Module) {
	for f, kind := range m.Privacy.Kinds {
		if !slices.Contains(contract.PlaceholderKinds, kind) {
			c.errorf("privacy.kinds."+f, "%q is not a placeholder kind: one of %s", kind, strings.Join(contract.PlaceholderKinds, ", "))
		}
	}
	check := func(where string, classes map[string]string) {
		for _, f := range slices.Sorted(maps.Keys(classes)) {
			class := classes[f]
			if masking.SecretShaped(f) && class != contract.ClassCredential {
				c.errorf(where+"."+f, "its name says it holds a secret: its class is credential")
			}
			if class == contract.ClassOrganisational && personShapeRE.MatchString(f) {
				c.warnf(where+"."+f, "its name reads like a person's detail, and organisational sends it as it is; be sure it never names a person")
			}
		}
	}
	check("privacy.classes", m.Privacy.Classes)
	for _, k := range m.ActionKeys() {
		check("actions."+k+".classes", m.Actions[k].Classes)
	}
	out := map[string]bool{}
	for f := range m.Privacy.Classes {
		out[strings.ToLower(f)] = true
	}
	for _, k := range m.ActionKeys() {
		for _, f := range outputFields(m.Actions[k].OutputSchema) {
			out[f] = true
		}
	}
	for _, ctl := range m.Privacy.Controls {
		for _, f := range ctl.Fields {
			if masking.SecretShaped(f) {
				c.errorf("privacy.controls."+ctl.Key, "%q: its name says it holds a secret, which is never sent", f)
			} else if !out[f] {
				c.errorf("privacy.controls."+ctl.Key, "%q is not an output field of any action", f)
			}
		}
	}
}

// engineKeys names the declarative language's keys m sets at its top level.
func engineKeys(m *Module) []string {
	var out []string
	add := func(set bool, key string) {
		if set {
			out = append(out, key)
		}
	}
	add(len(m.Checks) > 0, "checks")
	add(m.BaseURL != "", "base_url")
	add(m.TimeoutS != "", "timeout_s")
	add(m.VerifyTLS != "", "verify_tls")
	add(m.CACert != "", "ca_cert")
	add(m.ClientCert != "", "client_cert")
	add(m.ClientKey != "", "client_key")
	add(m.Retry != nil, "retry")
	add(len(m.Auth) > 0, "auth")
	add(m.ErrorMessage != "", "error_message")
	add(len(m.Headers) > 0, "headers")
	add(m.Test != nil, "test")
	add(m.Discover != nil, "discover")
	add(m.Classify != nil, "classify")
	add(m.Search != nil, "search")
	return out
}

// actionEngine names the declarative language's keys action a sets.
func actionEngine(a *contract.Action) []string {
	var out []string
	add := func(set bool, key string) {
		if set {
			out = append(out, key)
		}
	}
	add(a.Defaults != nil, "defaults")
	add(len(a.Require) > 0, "require")
	add(len(a.Checks) > 0, "checks")
	add(len(a.Vars) > 0, "vars")
	add(len(a.Requests) > 0, "requests")
	add(a.Output != "", "output")
	return out
}

// notDeclarative refuses the declarative language's keys in a module of another kind.
func (c *checker) notDeclarative(m *Module) {
	if keys := engineKeys(m); len(keys) > 0 {
		c.errorf("", "a %s module has no declarative keys (%s)", m.Kind, strings.Join(keys, ", "))
	}
	for _, k := range m.ActionKeys() {
		if keys := actionEngine(m.Actions[k]); len(keys) > 0 {
			c.errorf("actions."+k, "a %s module's action has no declarative keys (%s)", m.Kind, strings.Join(keys, ", "))
		}
	}
	// A module that is not declarative names a language only when it uses something newer than
	// what such a module always had (translations, an index, watches, a sign-in type), and then the
	// one that needs.
	if need, _ := m.LanguageNeeded(); m.Language != 0 && (need < contract.TranslationsLanguage || m.Language != need) {
		if need < contract.TranslationsLanguage {
			c.errorf("language", "a %s module names no language unless it has something that needs one, such as translations (%d), and this one has nothing: leave it out",
				m.Kind, contract.TranslationsLanguage)
		} else {
			c.errorf("language", "a %s module names the language that what it uses needs: \"language\": %d", m.Kind, need)
		}
	}
}

func (c *checker) builtin(m *Module) {
	c.notDeclarative(m)
	if m.Host != 0 {
		c.errorf("host", "only a wasm module names a host API")
	}
	impl := CompiledConnector(m.Key)
	if impl == nil {
		c.errorf("key", "a builtin module describes a connector compiled into incentru, and none has the key %q", m.Key)
		return
	}
	c.capabilities(m, implemented(impl))
	have := map[string]bool{}
	for _, a := range impl.Manifest().Actions {
		have[a.Key] = true
		if ma := m.Actions[a.Key]; ma != nil && ma.ReadOnly != a.ReadOnly {
			c.errorf("actions."+a.Key, "read_only is %v, and the connector's action is %v", ma.ReadOnly, a.ReadOnly)
		}
		if ma := m.Actions[a.Key]; ma != nil && ma.AlwaysApprove != a.AlwaysApprove {
			c.errorf("actions."+a.Key, "always_approve is %v, and the connector's action is %v", ma.AlwaysApprove, a.AlwaysApprove)
		}
	}
	for _, k := range m.ActionKeys() {
		if !have[k] {
			c.errorf("actions."+k, "the %s connector has no action %q", m.Key, k)
		}
	}
}

// Capabilities are the optional operations connector c has: test, discover, classify, search
// and poll, in that order.
func Capabilities(c Connector) []string { return implemented(c) }

// implemented are the capabilities connector impl has.
func implemented(impl Connector) []string {
	var out []string
	part, partial := impl.(Partial)
	has := func(name string, ok bool) {
		if ok && (!partial || name == "poll" || part.Supports(name)) {
			out = append(out, name)
		}
	}
	_, test := impl.(Tester)
	_, discover := impl.(Discoverer)
	_, classify := impl.(Classifier)
	_, search := impl.(Searcher)
	_, poll := impl.(Poller)
	has("test", test)
	has("discover", discover)
	has("classify", classify)
	has("search", search)
	has("poll", poll)
	return out
}

// capabilities checks that the module declares exactly the capabilities it has.
func (c *checker) capabilities(m *Module, has []string) {
	for _, name := range contract.Capabilities {
		declared, ok := m.HasCapability(name), slices.Contains(has, name)
		switch {
		case declared && !ok:
			c.errorf("capabilities", "the module declares %s, and the connector does not have it", name)
		case ok && !declared:
			c.errorf("capabilities", "the connector has %s: declare it", name)
		}
	}
}

func (c *checker) declarative(m *Module) {
	if m.Language < contract.MinLanguage || m.Language > contract.LanguageVersion {
		need, _ := m.LanguageNeeded()
		c.errorf("language", "say which declarative language the module is written in: \"language\": %d", need)
	}
	for i, a := range m.Auth {
		if !slices.Contains(contract.AuthTypesFor(m.Language), a.Type) {
			c.errorf(fmt.Sprintf("auth.%d", i), "unknown auth type %q", a.Type)
		}
	}
	if m.Host != 0 {
		c.errorf("host", "only a wasm module names a host API")
	}
	if m.BaseURL == "" {
		c.errorf("base_url", "a declarative module has a base_url")
		return
	}
	for _, expr := range expressions(m) {
		if _, err := program(expr); err != nil {
			c.errorf("", "the expression %q does not compile: %v", expr, err)
		}
	}
	c.signInWith(m)
	var has []string
	for name, op := range map[string]*contract.Action{"test": m.Test, "discover": m.Discover, "classify": m.Classify, "search": m.Search} {
		if op != nil {
			has = append(has, name)
		}
	}
	c.capabilities(m, has)
	for _, e := range expressions(m) {
		for _, g := range connRef.FindAllStringSubmatch(e, -1) {
			if _, ok := m.Field(g[1] + g[2]); !ok {
				c.errorf("connection.fields", "the module reads conn.%s, which is not a field of its form", g[1]+g[2])
			}
		}
	}
	for _, ch := range m.Checks {
		if g := requiredCheck.FindStringSubmatch(ch.If); g != nil {
			if f, ok := m.Field(g[1]); ok && !f.Required {
				c.errorf("connection.fields."+g[1], "a check refuses a connection without it: mark it required")
			}
		}
	}
	for _, k := range m.ActionKeys() {
		a := m.Actions[k]
		where := "actions." + k
		c.steps(where, a)
	}
}

// steps checks that a declarative action does something and that what it requires is what its schema
// says.
func (c *checker) steps(where string, a *contract.Action) {
	if a.Output == "" && len(a.Requests) == 0 {
		c.errorf(where, "a declarative action makes requests or builds an output")
	}
	props, _ := a.InputSchema["properties"].(map[string]any)
	var required []string
	if list, ok := a.InputSchema["required"].([]any); ok {
		for _, r := range list {
			if s, ok := r.(string); ok {
				required = append(required, s)
			}
		}
	}
	if a.InputSchema != nil && !sameSet(required, a.Require) {
		c.errorf(where+".input_schema", "required is %v, and the action requires %v", required, a.Require)
	}
	for _, d := range slices.Sorted(maps.Keys(a.Defaults)) {
		if a.InputSchema != nil && props[d] == nil {
			c.errorf(where+".input_schema", "the action has a default for %q: describe it in properties", d)
		}
	}
}

// signInWith refuses a sign_in_with value that no auth rule reads: the request would sign in as
// the others do, and its result would say nothing about the value.
func (c *checker) signInWith(m *Module) {
	if m.Test == nil {
		return
	}
	auth := strings.Join(expressions(&Module{Auth: m.Auth}), "\n")
	for i, r := range m.Test.Requests {
		for _, k := range slices.Sorted(maps.Keys(r.SignInWith)) {
			if !regexp.MustCompile(`\b` + regexp.QuoteMeta(k) + `\b`).MatchString(auth) {
				c.errorf(fmt.Sprintf("test.requests.%d.sign_in_with", i), "no auth rule reads v.%s", k)
			}
		}
	}
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}
