// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package extras

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
)

// Form is an action as a person fills it in: one request, what it asks for and what it gives. FromForm
// writes the action. What the person types gets into the action's expressions only as quoted text and
// as the names of inputs.
type Form struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// Changes says the action changes something. Otherwise it reads, with GET.
	Changes bool   `json:"changes"`
	Method  string `json:"method"`
	// Address is what comes after the system's address, with an input in braces:
	// /tickets/{ticket}/notes?state={state}.
	Address string     `json:"address"`
	Asks    []FormAsk  `json:"asks"`
	Sends   []FormSend `json:"sends"`
	// SendsAs is how Sends travel: json (also when empty) or form.
	SendsAs string `json:"sends_as"`
	// List says the system answers with a list, found at ListAt in the answer, or the answer itself.
	List   bool       `json:"list"`
	ListAt string     `json:"list_at"`
	Gives  []FormGive `json:"gives"`
	// Undo is the key of the action that takes the change back, "" when nothing does.
	Undo     string     `json:"undo"`
	UndoWith []FormUndo `json:"undo_with"`
}

// FormAsk is something the action asks for: text, number, yes_no or choice.
type FormAsk struct {
	Name     string   `json:"name"`
	Help     string   `json:"help"`
	Type     string   `json:"type"`
	Options  []string `json:"options,omitempty"`
	Optional bool     `json:"optional,omitempty"`
}

// FormSend is one field of what the request sends. Value is fixed text, or the name of an input in
// braces.
type FormSend struct {
	Field string `json:"field"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// FormGive is one field the action returns. At is where the answer has it, with dots between the
// names, and the field's own name when empty. Holds is identifier, personal or text.
type FormGive struct {
	Name  string `json:"name"`
	At    string `json:"at"`
	Type  string `json:"type"`
	Holds string `json:"holds"`
}

// FormUndo gives the input Field of the undo action the value of the input From.
type FormUndo struct {
	Field string `json:"field"`
	From  string `json:"from"`
}

// FormProblem is something to put right in a form. Field is where, as "address" or "asks.0.name",
// and "" for the form as a whole.
type FormProblem struct {
	Field string
	Msg   i18n.Msg
}

const (
	maxFormRows  = 30
	maxFormName  = 40
	maxFormText  = 300
	maxFormValue = 2000
)

var (
	formNameRE   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	formHoleRE   = regexp.MustCompile(`^\{([^{}]*)\}$`)
	formNumberRE = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]{1,15})?$`)
	formMethods  = []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	// formReserved are the words an expression cannot use as a name.
	formReserved = []string{"as", "break", "const", "continue", "else", "false", "for", "function", "if", "import", "in",
		"let", "loop", "null", "package", "namespace", "return", "true", "var", "void", "while"}
	formTypes = map[string]string{"text": "string", "number": "number", "yes_no": "boolean"}
	formHolds = []string{contract.ClassIdentifier, contract.ClassPersonal, contract.ClassText}
)

// members is a JSON object that keeps its order: people see inputs and outputs in the order they
// were written.
type members []member

type member struct {
	key   string
	value any
}

func (m members) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, x := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(x.key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(x.value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

type formReader struct {
	m      *contract.Module
	others map[string]*contract.Action
	f      Form
	asks   map[string]FormAsk
	used   map[string]bool
	out    []FormProblem
}

func (r *formReader) problem(field, format string, args ...i18n.Msg) {
	r.out = append(r.out, FormProblem{field, i18n.Msg{Key: format, Args: args}})
}

// FromForm writes the action f describes, to be added beside module m where others were added
// before, by the key they go by. The key is made from the title, and is none that m, others or taken
// has. Either problems says what to put right, or the action passes connector.CheckAction.
func FromForm(m *contract.Module, others map[string]*contract.Action, taken func(key string) bool, f Form) (key string, raw json.RawMessage, problems []FormProblem) {
	m = m.Official()
	r := &formReader{m: m, others: others, f: f, asks: map[string]FormAsk{}, used: map[string]bool{}}
	key = formKey(f.Title, func(k string) bool {
		return m.Actions[k] != nil || others[contract.OwnPrefix+k] != nil || taken != nil && taken(k)
	})
	raw = r.action()
	if len(r.out) > 0 {
		return key, nil, r.out
	}
	a, err := contract.ParseAction(raw)
	if err != nil {
		return key, nil, []FormProblem{{Msg: i18n.V(err.Error())}}
	}
	if found := connector.CheckAction(m, key, a, others); connector.Failed(found) {
		return key, nil, []FormProblem{{Msg: i18n.V(failures(found))}}
	}
	return key, raw, nil
}

func (r *formReader) action() json.RawMessage {
	f := r.f
	for _, rows := range []struct {
		field string
		n     int
	}{{"asks", len(f.Asks)}, {"sends", len(f.Sends)}, {"gives", len(f.Gives)}, {"undo_with", len(f.UndoWith)}} {
		if rows.n > maxFormRows {
			r.problem(rows.field, "At most %s of these.", i18n.V(strconv.Itoa(maxFormRows)))
			return nil
		}
	}
	title, description := strings.TrimSpace(f.Title), strings.TrimSpace(f.Description)
	if title == "" {
		r.problem("title", "Give the action a name.")
	}
	if description == "" {
		r.problem("description", "Say in a sentence what the action does.")
	}
	r.text("title", title, connector.MaxOwnTitle)
	r.text("description", description, connector.MaxOwnDescription)

	input, required := r.input()
	method := strings.ToUpper(strings.TrimSpace(f.Method))
	switch {
	case !f.Changes:
		if method != "" && method != http.MethodGet {
			r.problem("method", "An action that only reads uses GET. Say that it changes something, or choose GET.")
		}
		method = http.MethodGet
	case !slices.Contains(formMethods, method):
		r.problem("method", "Choose POST, PUT, PATCH or DELETE.")
	}
	request := members{{"name", "a"}, {"method", method}}
	path, query := r.address()
	request = append(request, member{"path", path})
	if len(query) > 0 {
		request = append(request, member{"query", query})
	}
	if send, ok := r.sends(); ok {
		request = append(request, send)
	}
	for i, a := range f.Asks {
		if !r.used[a.Name] && r.asks[a.Name].Name != "" {
			r.problem(fmt.Sprintf("asks.%d.name", i), "Nothing uses %s. Put it in the address or in what is sent, or take it out.", i18n.V("{"+a.Name+"}"))
		}
	}
	output, properties, classes := r.gives()

	action := members{{"title", title}, {"description", description}}
	if !f.Changes {
		action = append(action, member{"read_only", true})
	}
	in := members{{"type", "object"}, {"properties", input}}
	if len(required) > 0 {
		in = append(in, member{"required", required})
	}
	action = append(action, member{"input_schema", in})
	// An input that has to be there is a text or a number: a yes or no is never empty.
	require := slices.DeleteFunc(slices.Clone(required), func(n string) bool { return r.asks[n].Type == "yes_no" })
	if len(require) > 0 {
		action = append(action, member{"require", require})
	}
	action = append(action, member{"requests", []members{request}}, member{"output", output},
		member{"output_schema", members{{"type", "object"}, {"properties", properties}}})
	if len(classes) > 0 {
		action = append(action, member{"classes", classes})
	}
	if f.Changes {
		action = append(action, member{"undo", r.undo()})
		if method == http.MethodDelete {
			action = append(action, member{"removes", true})
		}
	}
	if len(r.out) > 0 {
		return nil
	}
	raw, err := json.Marshal(action)
	if err != nil {
		r.out = append(r.out, FormProblem{Msg: i18n.V(err.Error())})
	}
	return raw
}

// text says what is wrong with a text people read, or that goes in an expression.
func (r *formReader) text(field, s string, most int) bool {
	_, hidden := masking.CleanText(s)
	switch {
	case !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) || hidden > 0:
		r.problem(field, "Write this on one line, without invisible characters.")
	case utf8.RuneCountInString(s) > most:
		r.problem(field, "This is too long: at most %s characters.", i18n.V(strconv.Itoa(most)))
	default:
		return true
	}
	return false
}

// name says what is wrong with a name the action gives an input or a field.
func (r *formReader) name(field, s string) bool {
	switch {
	case s == "":
		r.problem(field, "Give it a name.")
	case !formNameRE.MatchString(s):
		r.problem(field, "Use lower-case letters, digits and _ in the name, starting with a letter.")
	case len(s) > maxFormName:
		r.problem(field, "This is too long: at most %s characters.", i18n.V(strconv.Itoa(maxFormName)))
	case slices.Contains(formReserved, s):
		r.problem(field, "The name %s can't be used here. Choose another.", i18n.V(s))
	default:
		return true
	}
	return false
}

func (r *formReader) input() (members, []string) {
	properties, required := members{}, []string{}
	for i, a := range r.f.Asks {
		at := fmt.Sprintf("asks.%d.", i)
		if !r.name(at+"name", a.Name) {
			continue
		}
		if r.asks[a.Name].Name != "" {
			r.problem(at+"name", "There are two called %s.", i18n.V(a.Name))
			continue
		}
		r.asks[a.Name] = a
		p := members{}
		typ, ok := formTypes[a.Type]
		switch {
		case a.Type == "choice":
			var options []string
			for _, o := range a.Options {
				if o = strings.TrimSpace(o); o != "" && !slices.Contains(options, o) && r.text(at+"options", o, maxFormText) {
					options = append(options, o)
				}
			}
			if len(options) == 0 || len(options) > 100 {
				r.problem(at+"options", "Write the values to choose from, at most 100.")
			}
			p = append(p, member{"type", "string"}, member{"enum", options})
		case !ok:
			r.problem(at+"type", "Choose what kind of value this is.")
		default:
			p = append(p, member{"type", typ})
		}
		help := strings.TrimSpace(a.Help)
		if help == "" {
			r.problem(at+"help", "Say what to fill in here.")
		}
		r.text(at+"help", help, maxFormText)
		properties = append(properties, member{a.Name, append(p, member{"description", help})})
		if !a.Optional {
			required = append(required, a.Name)
		}
	}
	return properties, required
}

// asked is the input a {name} in field stands for.
func (r *formReader) asked(field, name string) (FormAsk, bool) {
	a := r.asks[name]
	if a.Name == "" {
		r.problem(field, "Nothing asks for %s. Add it under what the action asks for.", i18n.V("{"+name+"}"))
		return a, false
	}
	r.used[name] = true
	return a, true
}

// address is the request's path and query, as expressions.
func (r *formReader) address() (string, map[string]string) {
	const field = "address"
	s := strings.TrimSpace(r.f.Address)
	if s == "" {
		r.problem(field, "Write the address the request goes to, such as /tickets/{ticket}.")
		return "", nil
	}
	if !r.text(field, s, maxFormValue) {
		return "", nil
	}
	path, query, _ := strings.Cut(s, "?")
	plain, err := url.PathUnescape(path)
	switch {
	case strings.Contains(path, "://") || strings.HasPrefix(path, "//"):
		r.problem(field, "Write only what comes after the system's own address, starting with /.")
		return "", nil
	case err != nil || strings.ContainsAny(s, `\#`) || strings.ContainsFunc(s, unicode.IsSpace):
		r.problem(field, "An address has no spaces, no \\ and no #.")
		return "", nil
	case slices.ContainsFunc(strings.Split(plain, "/"), func(p string) bool { return p == "." || p == ".." }):
		r.problem(field, "The address can't have . or .. between two /.")
		return "", nil
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	var parts []string
	for rest := path; rest != ""; {
		i := strings.IndexAny(rest, "{}")
		if i < 0 {
			parts = append(parts, lit(rest))
			break
		}
		if i > 0 {
			parts = append(parts, lit(rest[:i]))
		}
		end := strings.IndexByte(rest, '}')
		if rest[i] != '{' || end < i || strings.Contains(rest[i+1:end], "{") {
			r.problem(field, "Each { needs its own }, with the name of a value between them.")
			return "", nil
		}
		if a, ok := r.asked(field, rest[i+1:end]); ok {
			if a.Optional {
				r.problem(field, "%s is part of the address, so it can't be optional.", i18n.V("{"+a.Name+"}"))
			}
			parts = append(parts, "seg(input."+a.Name+")")
		}
		rest = rest[end+1:]
	}
	return strings.Join(parts, " + "), r.query(query)
}

func (r *formReader) query(s string) map[string]string {
	const field = "address"
	if s == "" {
		return nil
	}
	out := map[string]string{}
	for _, part := range strings.Split(s, "&") {
		name, value, _ := strings.Cut(part, "=")
		k, err := url.QueryUnescape(name)
		if err != nil || strings.TrimSpace(k) == "" || strings.ContainsAny(k, "{}") || !r.text(field, k, maxFormText) {
			r.problem(field, "After the ?, write name=value, with an & between two of them.")
			return nil
		}
		if _, twice := out[k]; twice {
			r.problem(field, "The address has %s twice.", i18n.V(k))
			return nil
		}
		if hole := formHoleRE.FindStringSubmatch(value); hole != nil {
			if a, ok := r.asked(field, hole[1]); ok {
				out[k] = read(a)
			}
			continue
		}
		v, err := url.QueryUnescape(value)
		switch {
		case err != nil || strings.ContainsAny(value, "{}"):
			r.problem(field, "The value of %s is either fixed text or one name in braces.", i18n.V(k))
		case v == "":
			r.problem(field, "Give %s a value.", i18n.V(k))
		case r.text(field, v, maxFormValue):
			out[k] = lit(v)
		}
	}
	return out
}

// read is the value of an input. One that may be left out is then null, which a query and a form
// leave out.
func read(a FormAsk) string {
	if a.Optional {
		return "get(input, " + lit(a.Name) + ")"
	}
	return "input." + a.Name
}

// sends is what the request carries: the key of a request for it, and the value.
func (r *formReader) sends() (member, bool) {
	if len(r.f.Sends) == 0 {
		return member{}, false
	}
	if !r.f.Changes {
		r.problem("sends", "An action that only reads sends nothing but its address. Put what it looks for after a ? there.")
		return member{}, false
	}
	optional := false
	var fields []string
	form := map[string]string{}
	for i, s := range r.f.Sends {
		at := fmt.Sprintf("sends.%d.", i)
		if s.Field == "" {
			r.problem(at+"field", "Write the name of the system's field.")
			continue
		}
		if !r.text(at+"field", s.Field, maxFormText) {
			continue
		}
		if _, twice := form[s.Field]; twice {
			r.problem(at+"field", "There are two called %s.", i18n.V(s.Field))
			continue
		}
		value, left := r.value(at, s)
		optional = optional || left
		form[s.Field] = value
		fields = append(fields, lit(s.Field)+": "+value)
	}
	switch r.f.SendsAs {
	case "form":
		return member{"form", form}, true
	case "", "json":
	default:
		r.problem("sends_as", "Choose how it is sent.")
	}
	body := "{" + strings.Join(fields, ", ") + "}"
	if optional {
		body = "compact(" + body + ")"
	}
	return member{"json", body}, true
}

// value is the expression of what s sends, and whether it can be left out.
func (r *formReader) value(at string, s FormSend) (string, bool) {
	if formTypes[s.Type] == "" {
		r.problem(at+"type", "Choose what kind of value this is.")
		return "", false
	}
	if hole := formHoleRE.FindStringSubmatch(s.Value); hole != nil {
		a, ok := r.asked(at+"value", hole[1])
		if !ok {
			return "", false
		}
		kind := a.Type
		if kind == "choice" {
			kind = "text"
		}
		switch {
		case kind == s.Type:
			return read(a), a.Optional
		case s.Type != "text":
			r.problem(at+"value", "%s is another kind of value than this field takes.", i18n.V("{"+a.Name+"}"))
			return "", false
		case a.Optional:
			name := lit(a.Name)
			return "get(input, " + name + ") == null ? null : text(get(input, " + name + "))", true
		}
		return "text(input." + a.Name + ")", false
	}
	switch {
	case strings.ContainsAny(s.Value, "{}"):
		r.problem(at+"value", "Write either fixed text or one name in braces, such as {ticket}.")
	case !r.text(at+"value", s.Value, maxFormValue):
	case s.Type == "yes_no":
		if s.Value == "true" || s.Value == "false" {
			return s.Value, false
		}
		r.problem(at+"value", "Choose yes or no.")
	case s.Type == "number":
		if formNumberRE.MatchString(s.Value) {
			return number(s.Value), false
		}
		r.problem(at+"value", "Write a number, such as 12 or 0.5.")
	default:
		return lit(s.Value), false
	}
	return "", false
}

// number is s, which formNumberRE matches, as a literal.
func number(s string) string {
	whole, part, ok := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	if whole = strings.TrimLeft(whole, "0"); whole == "" {
		whole = "0"
	}
	if ok {
		whole += "." + part
	}
	if strings.HasPrefix(s, "-") {
		return "-" + whole
	}
	return whole
}

// path says whether s names a place in an answer: names with dots between them.
func (r *formReader) path(field, s string) bool {
	if !r.text(field, s, maxFormText) {
		return false
	}
	if slices.ContainsFunc(strings.Split(s, "."), func(p string) bool { return strings.TrimSpace(p) == "" }) || strings.ContainsAny(s, "[]{}") {
		r.problem(field, "Write the names on the way to it with dots between, such as customer.name.")
		return false
	}
	return true
}

// gives is the action's output, the properties that describe it, and what they hold.
func (r *formReader) gives() (string, members, map[string]string) {
	f := r.f
	if len(f.Gives) == 0 {
		if !f.Changes {
			r.problem("gives", "Say what the action gives: at least one field of the answer.")
		}
		classes := map[string]string{}
		if shown, _ := connector.ShownFrom(r.m, "ok", "ok"); !shown {
			classes["ok"] = contract.ClassText
		}
		return "{'ok': true}", members{{"ok", members{{"type", "boolean"}}}}, classes
	}
	from := "r.a.body"
	if f.List {
		from = "x"
	}
	seen, classes := map[string]bool{}, map[string]string{}
	var fields []string
	properties := members{}
	for i, g := range f.Gives {
		at := fmt.Sprintf("gives.%d.", i)
		if !r.name(at+"name", g.Name) {
			continue
		}
		if seen[g.Name] {
			r.problem(at+"name", "There are two called %s.", i18n.V(g.Name))
			continue
		}
		seen[g.Name] = true
		if g.At == "" {
			g.At = g.Name
		}
		if !r.path(at+"at", g.At) {
			continue
		}
		if formTypes[g.Type] == "" {
			r.problem(at+"type", "Choose what kind of value this is.")
			continue
		}
		if !slices.Contains(formHolds, g.Holds) {
			r.problem(at+"holds", "Choose what this holds.")
			continue
		}
		// A class holds for the field in every action of the integration. So a field AI tools read
		// as it is keeps its class, unless the person says it is about somebody.
		shown, fits := connector.ShownFrom(r.m, g.Name, g.At)
		switch {
		case shown && g.Holds != contract.ClassPersonal && !fits:
			r.problem(at+"name", "AI tools read a field called %s as it is. Take it from the system's field %s, or give it another name.", i18n.V(g.Name), i18n.V(g.Name))
		case !shown || g.Holds == contract.ClassPersonal:
			classes[g.Name] = g.Holds
		}
		fields = append(fields, lit(g.Name)+": get("+from+", "+lit(g.At)+")")
		properties = append(properties, member{g.Name, members{{"type", formTypes[g.Type]}}})
	}
	output := "{" + strings.Join(fields, ", ") + "}"
	if !f.List {
		return output, properties, classes
	}
	rows := "r.a.body"
	if f.ListAt != "" && r.path("list_at", f.ListAt) {
		rows = "get(r.a.body, " + lit(f.ListAt) + ")"
	}
	item := members{{"type", "object"}, {"properties", properties}}
	return "{'rows': objects(" + rows + ").map(x, " + output + ")}",
		members{{"rows", members{{"type", "array"}, {"items", item}}}}, classes
}

// undo is the action's undo: false, or the action and what it gets.
func (r *formReader) undo() any {
	f := r.f
	if f.Undo == "" {
		return false
	}
	target := r.m.Actions[f.Undo]
	if target == nil {
		target = r.others[f.Undo]
	}
	if target == nil || target.ReadOnly {
		r.problem("undo", "Choose an action of this system that changes something.")
		return false
	}
	properties, _ := target.InputSchema["properties"].(map[string]any)
	input := map[string]string{}
	for i, u := range f.UndoWith {
		at := fmt.Sprintf("undo_with.%d.", i)
		a := r.asks[u.From]
		switch {
		case properties[u.Field] == nil:
			r.problem(at+"field", "%s doesn't ask for %s.", i18n.V(target.Title), i18n.V(u.Field))
		case a.Name == "":
			r.problem(at+"from", "Choose one of the values this action asks for.")
		case a.Optional:
			r.problem(at+"from", "Taking it back needs %s, so it can't be optional.", i18n.V(a.Name))
		default:
			input[u.Field] = "input." + a.Name
		}
	}
	for _, k := range connector.Needs(target) {
		if input[k] != "" || slices.ContainsFunc(f.UndoWith, func(u FormUndo) bool { return u.Field == k }) {
			continue
		}
		switch a := r.asks[k]; {
		case a.Name == "":
			r.problem("undo", "%s needs %s. Choose which value it gets.", i18n.V(target.Title), i18n.V(k))
		case a.Optional:
			r.problem("undo", "Taking it back needs %s, so it can't be optional.", i18n.V(k))
		default:
			input[k] = "input." + k
		}
	}
	if len(input) == 0 {
		return f.Undo
	}
	return map[string]any{"action": f.Undo, "input": input}
}

// lit is s as a quoted literal of an expression. It is the only way a text somebody typed gets into
// one; formReader.text has refused the characters that a literal cannot hold as they are.
func lit(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// formKey makes an action's key from its title, one that taken does not have.
func formKey(title string, taken func(string) bool) string {
	var b strings.Builder
	for _, c := range norm.NFD.String(strings.ToLower(title)) {
		switch {
		case c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
			b.WriteRune(c)
		case unicode.Is(unicode.Mn, c): // the accent of the letter before
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	key := strings.Trim(b.String(), "_")
	if !connector.OwnKey(key[:min(len(key), 36)]) {
		key = strings.Trim("action_"+strings.TrimPrefix(key, contract.OwnPrefix), "_")
	}
	cut := func(n int) string { return strings.TrimRight(key[:min(len(key), n)], "_") }
	out := cut(36)
	for i := 2; taken(out); i++ {
		end := "_" + strconv.Itoa(i)
		out = cut(36-len(end)) + end
	}
	return out
}

// Taken are the keys of the actions kept for integration, also of those that cannot be used.
func (s Store) Taken(integration string) map[string]bool {
	out := map[string]bool{}
	for _, f := range s.files() {
		if f.integration == integration {
			out[f.key] = true
		}
	}
	return out
}

// Apply returns reg with the draft beside the actions added before.
func (d Draft) Apply(reg *connector.Registry) (*connector.Registry, error) {
	a, err := d.Check(reg)
	if err != nil {
		return nil, err
	}
	c, _ := reg.Get(d.Integration)
	all := Others(connector.ModuleOf(c))
	all[contract.OwnPrefix+d.Key] = a
	out, errs := reg.WithActions(map[string]map[string]*contract.Action{d.Integration: all}, nil)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	return out, nil
}
