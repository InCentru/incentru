// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package masking decides what a model may be sent, and hides the rest behind placeholders.
//
// It is the one implementation: the node that hands data to a model masks it first. A value is
// one of three things for the model: left out (never), replaced by a placeholder such as
// "[name 2]" (standin) or sent as it is (real). The data level decides that for every field; an
// exception names a field, on one connection or everywhere, and decides it instead. The operator's
// floor is a level the settings can never be looser than.
//
// What a field holds is its class (Settings.Class): credential, personal, identifier, free text
// or organisational. Several sources class fields: the node's own defaults (DefaultPlain,
// DefaultText, secret-shaped names), the connector module on its own connections, the schema the
// system describes (Settings.Schemas) and the owner (Settings.Classes); the strictest wins, and a
// field no source classes is personal. A credential is always left out, whatever any rule says.
// At level masked only an organisational field is sent as it is, and only the node's defaults,
// the connector module on its own connections and the owner make a field organisational. Apart
// from classes, a value shaped like a key, a token or a webhook address is left out whatever its
// field (SecretValue); in free text sent as written only the secret is cut out.
//
// Placeholders are stable inside a chat: the same value always gets the same token, so the model
// can refer to "[name 2]" and pass it back as a tool argument, where Table.Reveal puts the real
// value in. A table also remembers which connections each value was read from, and
// Table.RevealFor fills a placeholder in only on those connections, or on one they allow a flow
// to, so a value does not leave the systems that already hold it.
//
// Free text (a ticket's description, a note, a comment) is a class of its own, named by the
// defaults in Settings.Text, by a connector module on its own connections or by the owner,
// because it can name anybody. Where its rule is standin the model gets the text's placeholder
// "[text N]" with facts that name nobody (its length in characters and its language), not the
// text. A fourth rule, record ("names hidden"), sends the text with the values its own record
// holds replaced by their placeholders: a ticket's requester and assignee in that ticket's
// description. A value the chat already holds behind a placeholder
// keeps that placeholder there too. Anybody else the text names is sent as written. A fifth rule,
// summary, sends the placeholder with a short summary that a model on the machine wrote
// (Settings.Summarizer), with every personal value in it a placeholder; with no such model, or
// when it fails, the placeholder goes alone. An exception can set record or summary; a level
// never does. On a field that is not free text, either is a placeholder.
package masking

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Levels, strictest first.
const (
	Layout = "layout"
	Masked = "masked"
	Real   = "real"
)

// Rules, strictest first.
const (
	Never   = "never"
	Standin = "standin"
	// Hints sends a person's detail or an identifier as its placeholder with facts about it that
	// name nobody: for an email address whether its provider is public, throwaway or its own, and
	// for a login whether it looks random. It can include signs common to spam sign-ups (see
	// hinted). Only an owner's choice gives it. No preset or level does.
	Hints = "hints"
	// Summary sends free text as its placeholder with a summary a model on the machine wrote.
	Summary = "summary"
	// Record sends free text with the values its own record holds replaced by their placeholders.
	Record = "record"
)

// Withheld is what the model reads in place of a field it is never sent: it knows the field is
// there and that it cannot have it, so it does not go looking.
const Withheld = "[never sent to the model]"

var levelOrder = map[string]int{Layout: 0, Masked: 1, Real: 2}
var ruleOrder = map[string]int{Never: 0, Standin: 1, Hints: 2, Summary: 3, Record: 4, Real: 5}

// DefaultPlain are the fields that identify nobody on any connection: sent as they are at the
// masked level. A field nobody classed is treated as identifying. List items take the list's
// field, so a list of names or DNs (such as members) must never be here. Organisational unit
// names (department, division, organisation) are included because they name groups, not people.
// A connector module adds the names that identify nobody in its own system, on its own
// connections.
var DefaultPlain = []string{
	"active", "company", "count", "created", "created_at", "department", "disabled", "division",
	"enabled", "kind", "locked", "ok", "organization", "state", "status", "total", "type", "updated",
	"updated_at",
}

// DefaultText are the fields that hold free text a person wrote on any connection, with the
// fields connectors give a help article (article_title, article_text, article_url). A connector
// module adds the free-text fields of its own system, on its own connections.
var DefaultText = []string{"article_text", "article_title", "article_url", "body", "comment", "comments",
	"description", "details", "message", "note", "notes", "subject", "summary", "text"}

// secretKey matches field names that hold secret material; such a field is never sent.
var secretKey = regexp.MustCompile(`(?i)pass(word|wd)?|secret|token|credential|api[_-]?key|pwd$|private[_-]?key|recovery[_-]?codes?|(?:otp|totp|mfa)[_-]?(?:seed|secret)`)

// SecretShaped reports whether a field's name says it holds a secret (a password, token, key).
func SecretShaped(field string) bool { return secretKey.MatchString(field) }

// kinds name a placeholder by the field it hides: enough for the model to reason with. A
// connector module may name the kind of its own fields instead (Classed.Kind).
var kinds = []struct {
	re   *regexp.Regexp
	kind string
}{
	{regexp.MustCompile(`(?i)mail`), "email"},
	{regexp.MustCompile(`(?i)phone|mobile`), "phone"},
	{regexp.MustCompile(`(?i)name|login|user`), "name"},
	{regexp.MustCompile(`(?i)group|team|department|unit`), "group"},
	{regexp.MustCompile(`(?i)(^|_)(id|uid|dn|guid)$`), "id"},
}

// tokenRE matches a placeholder: "[email 2]", or "[email 2 part 1]" for a word of that value.
var tokenRE = regexp.MustCompile(`\[(?:email|phone|name|group|id|value|text|password|key|server|login|file|folder|mail|person|number) \d+(?: part \d+)?\]`)

// partRE matches a part placeholder, capturing its whole value's placeholder without brackets and
// the part's number.
var partRE = regexp.MustCompile(`^\[(\w+ \d+) part (\d+)\]$`)

// partOf returns, for a part placeholder such as "[email 2 part 1]", the placeholder of the whole
// value ("[email 2]") and the part's number. ok is false for any other text.
func partOf(tok string) (whole string, n int, ok bool) {
	m := partRE.FindStringSubmatch(tok)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, false
	}
	return "[" + m[1] + "]", n, true
}

// CountHidden counts the values text keeps from the model: its placeholders and its fields never
// sent.
func CountHidden(text string) int {
	return len(tokenRE.FindAllStringIndex(text, -1)) + strings.Count(text, Withheld)
}

// Tokens returns the distinct placeholders in text, in the order they first appear.
func Tokens(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tok := range tokenRE.FindAllString(text, -1) {
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

// CountTexts counts the free texts held back from the model in text: its "[text N]" placeholders.
func CountTexts(text string) int { return len(textTokenRE.FindAllStringIndex(text, -1)) }

var textTokenRE = regexp.MustCompile(`\[text \d+\]`)

// Kinds are the kinds of placeholder, the word a token starts with. A "text" placeholder holds
// back a whole free text.
var Kinds = []string{"email", "phone", "name", "group", "id", "value", "text"}

// KindOf returns the kind of a placeholder such as "[email 2]", or "" when token is not one.
func KindOf(token string) string {
	if !tokenRE.MatchString(token) || tokenRE.FindString(token) != token {
		return ""
	}
	kind, _, _ := strings.Cut(strings.TrimPrefix(token, "["), " ")
	return kind
}

// FieldKind is the kind of placeholder a hidden value of the field gets, by the field's name.
func FieldKind(field string) string { return kindOf(field) }

func kindOf(field string) string {
	for _, k := range kinds {
		if k.re.MatchString(field) {
			return k.kind
		}
	}
	return anyKind
}

// anyKind is the kind of a value whose field says nothing about what it is.
const anyKind = "value"

// someoneRE matches fields whose value names a person though its placeholder doesn't say so, such
// as the surname in a directory's sn. aboutRE matches those that say something about the person
// instead, such as employeeType.
var (
	someoneRE = regexp.MustCompile(`(?i)^(sn|cn|gecos|from|to|cc|bcc)$|family|given|nick|initials|person|people|member|employee|manager|supervisor|boss|reports_?to|owner|author|creator|assign|request|contact|customer|client|recipient|sender|approver|reviewer|attendee|participant|(^|[a-z_])by$`)
	aboutRE   = regexp.MustCompile(`(?i)(type|state|status|kind|role|level|tier|class)$`)
)

// namesSomeone says a value of field names a person.
func namesSomeone(field string) bool {
	return someoneRE.MatchString(field) && !aboutRE.MatchString(field)
}

// Exception decides for one field instead of the level. Conn "" applies it on every connection.
type Exception struct {
	Field string
	Conn  string
	Rule  string
}

// Settings are what the masking runs with.
type Settings struct {
	Level      string
	Exceptions []Exception
	// ClassRules decide for every field of a class, between the exceptions and the level (see
	// Rule).
	ClassRules []ClassRule
	// Plain holds lower-case field names that identify nobody.
	Plain map[string]bool
	// Floor is the operator's lock: a level the settings are never looser than. "" is no floor.
	Floor string
	// Text holds the lower-case names of fields that hold free text on every connection:
	// DefaultText, from Default and From. Nil means none: such a field is then hidden like any
	// other value. A connector's own free-text fields come through Schemas, on its connections.
	Text map[string]bool
	// Summarizer writes the summaries of free text whose rule is summary. Nil means there is no
	// model to write them, and such text gets its placeholder alone.
	Summarizer Summarizer
	// Classes are the owner's classes for fields.
	Classes []ClassChoice
	// Schemas gives the classes the connectors and the systems' schemas set per connection. Nil
	// means none.
	Schemas Schemas
	// MarkText sends each free text that goes as written as {"untrusted_text": text} (see
	// UntrustedKey), so that a model reads it as data from the system, not as instructions.
	MarkText bool
	// Copy is for a copy of a list or page a person saves to send on: no detail of a person goes
	// as written. A value whose rule would send it as it is, or summarised, gets its placeholder
	// instead, and free text gets record; only an organisational field still goes as it is.
	Copy bool
	// Allowed, when set, gives the fields of a connection the rules about who may do what let an AI
	// tool of this person see (rules.Set.Fields). Only they go as written, and only where no field
	// exception is stricter; settings that show more than the level layout don't count. all says the
	// rules leave the connection to the other settings.
	Allowed func(conn string) (fields []string, all bool)
	// LeftOut is what a field that is never sent reads; "" is Withheld.
	LeftOut string

	// OnCut, when set, is told of each list sent compact that is not itself inside a list: its
	// items as they were read, and the field that holds it. The id it returns goes in the compact
	// list as "list", unless it is empty.
	OnCut func(items []any, field string) string
	// report, when set, counts what MaskReport sends of free text.
	report *Report
	// signs belongs only to the login string being masked.
	signs []string

	// resolved holds Schemas' classes on the connection resolvedFor, read once per Mask.
	resolved    map[string]Classed
	found       map[string]Found
	resolvedFor string

	// number is set while the value being masked is a number (see of).
	number bool
}

// Default is what a node uses before the control plane sends anything: on, level masked.
func Default(floor string) Settings {
	return Settings{Level: Masked, Plain: plainSet(nil), Text: TextSet(), Floor: floor}
}

// TextSet returns DefaultText as a set.
func TextSet() map[string]bool {
	t := make(map[string]bool, len(DefaultText))
	for _, f := range DefaultText {
		t[f] = true
	}
	return t
}

// ValidLevel reports whether l names a level.
func ValidLevel(l string) bool { _, ok := levelOrder[l]; return ok }

// ValidRule reports whether r names a rule.
func ValidRule(r string) bool { _, ok := ruleOrder[r]; return ok }

func plainSet(extra []string) map[string]bool {
	p := make(map[string]bool, len(DefaultPlain)+len(extra))
	for _, f := range DefaultPlain {
		p[f] = true
	}
	for _, f := range extra {
		if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
			p[f] = true
		}
	}
	return p
}

// From converts the control plane's settings. An unknown level becomes layout, the strictest; an
// exception with an unknown rule and a class with an unknown name are dropped.
func From(m *agentv2.Masking, floor string) Settings {
	s := Settings{Level: m.GetLevel(), Plain: plainSet(m.GetPlainFields()), Text: TextSet(), Floor: floor}
	if !ValidLevel(s.Level) {
		s.Level = Layout
	}
	for _, e := range m.GetExceptions() {
		if _, ok := ruleOrder[e.GetRule()]; !ok || strings.TrimSpace(e.GetField()) == "" {
			continue
		}
		s.Exceptions = append(s.Exceptions, Exception{
			Field: strings.ToLower(strings.TrimSpace(e.GetField())), Conn: e.GetConnectionId(), Rule: e.GetRule(),
		})
	}
	var cs []ClassChoice
	for _, c := range m.GetClasses() {
		cs = append(cs, ClassChoice{Field: c.GetField(), Conn: c.GetConnectionId(), Class: Class(c.GetClass())})
	}
	s.Classes = ClassesFrom(cs)
	for _, r := range m.GetClassRules() {
		if ValidClassRule(Class(r.GetClass()), r.GetRule()) {
			s.ClassRules = append(s.ClassRules, ClassRule{Class: Class(r.GetClass()), Conn: r.GetConnectionId(), Rule: r.GetRule()})
		}
	}
	return s
}

// Rule is what happens to the value of field on connection conn: never, standin, hints, summary,
// record or real. A credential is never sent, whatever an exception, a class rule, the level or the floor
// say. Otherwise the strictest exception that names the field decides; without one, the class rule
// for the field's class on conn, then the one on every connection, then the level. The floor then
// makes the result stricter where it has to. A field that is part of the system's layout is sent at
// every level (see structure), unless the rules in Allowed leave it out.
func (s Settings) Rule(field, conn string) string {
	class := s.Class(field, conn).Class
	if class == Credential {
		return Never
	}
	r := s.rule(field, conn, class)
	structure := s.structure(field, conn, class)
	if structure {
		r = Real
	}
	if s.Allowed != nil {
		if fields, all := s.Allowed(conn); !all {
			r = s.allowed(field, conn, class, fields)
		}
	}
	if s.Floor != "" && !structure {
		r = stricter(r, ruleAt(s.Floor, class))
	}
	return s.forCopy(r, class)
}

// Visible says every value of field on conn is sent as it is, but for a value the chat hides
// elsewhere. number says the field holds numbers.
func (s Settings) Visible(field, conn string, number bool) bool {
	s.number = number
	return s.Rule(field, conn) == Real
}

// PathVisible is Visible for the field at a path with dots, where no part above it may be one that is
// never sent.
func (s Settings) PathVisible(path, conn string, number bool) bool {
	keys := strings.Split(path, ".")
	for _, k := range keys[:len(keys)-1] {
		if s.Rule(k, conn) == Never {
			return false
		}
	}
	return s.Visible(keys[len(keys)-1], conn, number)
}

// forCopy is rule r for a field of class under Copy.
func (s Settings) forCopy(r string, class Class) string {
	if !s.Copy || class == Organisational {
		return r
	}
	switch r {
	case Real, Summary:
		if class == FreeText {
			return Record
		}
		return Standin
	case Record:
		if class != FreeText {
			return Standin
		}
	}
	return r
}

// withheld is what a field that is never sent reads.
func (s Settings) withheld() string {
	if s.LeftOut != "" {
		return s.LeftOut
	}
	return Withheld
}

// allowed is rule where the rules about who may do what name the fields to show.
func (s Settings) allowed(field, conn string, class Class, fields []string) string {
	found := s.exception(field, conn)
	if slices.ContainsFunc(fields, func(f string) bool { return strings.EqualFold(strings.TrimSpace(f), field) }) {
		return stricter(found, Real)
	}
	if found == "" {
		found, _ = s.classRule(class, conn)
	}
	return stricter(found, ruleAt(Layout, class))
}

// exception is the strictest exception that names the field, or "".
func (s Settings) exception(field, conn string) string {
	name, found := strings.ToLower(field), ""
	for _, e := range s.Exceptions {
		if e.Field == name && (e.Conn == "" || e.Conn == conn) {
			found = stricter(found, e.Rule)
		}
	}
	return found
}

func (s Settings) rule(field, conn string, class Class) string {
	found := s.exception(field, conn)
	if found != "" { // the strictest exception that names the field decides, over the level
		return found
	}
	if r, _ := s.classRule(class, conn); r != "" {
		return r
	}
	return ruleAt(s.Level, class)
}

// DefaultRule is what a new installation sends for class c.
func DefaultRule(c Class) string {
	if c == Credential {
		return Never
	}
	return ruleAt(Layout, c)
}

// ruleAt is what a level does with a field of class: real sends every field, masked only an
// organisational one, layout none.
func ruleAt(level string, class Class) string {
	switch {
	case level == Real:
		return Real
	case level == Masked && class == Organisational:
		return Real
	}
	return Standin
}

func stricter(a, b string) string {
	if a == "" {
		return b
	}
	if ruleOrder[b] < ruleOrder[a] {
		return b
	}
	return a
}

// Clear reports whether values go out as they are: the level is real, the floor allows it and no
// exception or class rule hides a field.
func (s Settings) Clear() bool {
	if s.Allowed != nil || s.Level != Real || (s.Floor != "" && s.Floor != Real) {
		return false
	}
	for _, e := range s.Exceptions {
		if e.Rule != Real {
			return false
		}
	}
	for _, r := range s.ClassRules {
		if r.Rule != Real {
			return false
		}
	}
	return true
}

// Loosened lists what the floor overrides in these settings, for a log line.
func (s Settings) Loosened() []string {
	if s.Floor == "" {
		return nil
	}
	var out []string
	if levelOrder[s.Level] > levelOrder[s.Floor] {
		out = append(out, "level "+s.Level)
	}
	for _, e := range s.Exceptions {
		if ruleOrder[e.Rule] > ruleOrder[ruleAt(s.Floor, s.Class(e.Field, e.Conn).Class)] {
			out = append(out, fmt.Sprintf("%s=%s", e.Field, e.Rule))
		}
	}
	for _, r := range s.ClassRules {
		if ruleOrder[r.Rule] > ruleOrder[ruleAt(s.Floor, r.Class)] {
			out = append(out, fmt.Sprintf("class %s=%s", r.Class, r.Rule))
		}
	}
	return out
}

// Table is a chat's placeholders: {"[name 1]": "Ada Example", ...}, and the connections each
// value was read from. Only the placeholders are kept as JSON; where they came from is known to
// the table that masked them.
//
// A word of a person's value found in a record's free text gets a part placeholder, such as
// "[name 1 part 1]", that stands for the word as the text spells it ("Ada"), so passing the text
// back writes what was written. A part belongs to that record's text only: it is never a value
// the table looks for elsewhere.
type Table struct {
	// Number allocates unique placeholder numbers across concurrent tables.
	Number func(kind string, after int) int
	m      map[string]any
	byVal  map[string]string
	counts map[string]int
	from   map[string][]string
	// parts maps a whole value's placeholder and a spelling, joined by "\x00", to that part's
	// placeholder; partCount is the highest part number each whole placeholder has.
	parts     map[string]string
	partCount map[string]int
	// known indexes the values the table hides, for Mask to find them in values sent as they
	// are. Adding entries or learning a value is personal invalidates it.
	known *knownValues
	// soft marks placeholders used only for plain fields hidden by a level or class.
	soft map[string]bool
	// people holds the values that stand for a person (names, emails, phone numbers, ids), sorted.
	people []string
	// named marks "[value 1]" placeholders whose value was also met as something else, such as a
	// login, in a field that names a person or as a likely name in a text, and those of a table
	// read from JSON, which does not say. See wholeWord.
	named map[string]bool
}

// addPerson keeps v in people when tok stands for a person. A part stands for a word of one
// record's text, not for a person.
func (t *Table) addPerson(tok string, v any) {
	text, ok := v.(string)
	if !ok || !personKinds[KindOf(tok)] {
		return
	}
	if _, _, part := partOf(tok); part {
		return
	}
	i, _ := slices.BinarySearch(t.people, text)
	t.people = slices.Insert(t.people, i, text)
}

// NewTable returns an empty table.
func NewTable() *Table {
	return &Table{soft: map[string]bool{}, named: map[string]bool{}, m: map[string]any{}, byVal: map[string]string{}, counts: map[string]int{},
		from: map[string][]string{}, parts: map[string]string{}, partCount: map[string]int{}}
}

// Fork returns a copy of t to mask with and throw away. It hides what t hides, and what it learns
// stays out of t.
func (t *Table) Fork() *Table {
	f := &Table{m: maps.Clone(t.m), byVal: maps.Clone(t.byVal), counts: maps.Clone(t.counts),
		from: make(map[string][]string, len(t.from)), parts: maps.Clone(t.parts), partCount: maps.Clone(t.partCount),
		known: t.known, soft: maps.Clone(t.soft), people: slices.Clone(t.people), named: maps.Clone(t.named)}
	for tok, conns := range t.from {
		f.from[tok] = slices.Clone(conns)
	}
	return f
}

// ParseTable reads a table as JSON; empty input gives an empty table. Numbers stay json.Number.
func ParseTable(raw []byte) (*Table, error) {
	t := NewTable()
	if len(bytes.TrimSpace(raw)) == 0 {
		return t, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		return nil, err
	}
	for tok, v := range m {
		t.m[tok] = v
		t.named[tok] = true
		t.addPerson(tok, v)
		if whole, n, ok := partOf(tok); ok {
			if s, isText := v.(string); isText {
				t.parts[whole+"\x00"+s] = tok
			}
			t.partCount[whole] = max(t.partCount[whole], n)
			continue
		}
		if ScriptToken(tok) {
			continue
		}
		t.byVal[valueKey(v)] = tok
		t.Reserve([]string{tok})
	}
	return t, nil
}

// maxReserved is the highest number Reserve keeps free. A table never gets that far.
const maxReserved = 1_000_000

// Reserve keeps the table from giving out the placeholders in tokens, or any with a lower number
// of their kind, for a value it has not seen yet.
func (t *Table) Reserve(tokens []string) {
	for _, tok := range tokens {
		if whole, _, ok := partOf(tok); ok {
			tok = whole
		}
		kind, num, ok := strings.Cut(strings.Trim(tok, "[]"), " ")
		if n, err := strconv.Atoi(num); ok && err == nil && n <= maxReserved {
			t.counts[kind] = max(t.counts[kind], n)
		}
	}
}

// Map returns the table's entries.
func (t *Table) Map() map[string]any { return t.m }

// Subset returns the values behind the given placeholders, leaving out the ones the table does
// not know.
func (t *Table) Subset(tokens []string) map[string]any {
	out := map[string]any{}
	for _, tok := range tokens {
		if v, ok := t.m[tok]; ok {
			out[tok] = v
		}
	}
	return out
}

// Len is the number of placeholders.
func (t *Table) Len() int { return len(t.m) }

func valueKey(v any) string {
	switch x := v.(type) {
	case string:
		return "s:" + x
	case json.Number:
		return "n:" + x.String()
	case float64, float32, int, int64, int32, uint64, uint32:
		return fmt.Sprintf("n:%v", x)
	}
	return fmt.Sprintf("%T:%v", v, v)
}

// Token is the placeholder for value, made on first sight.
func (t *Table) Token(value any, field string) string { return t.token(value, field, "") }

// From returns the connections the value behind token was read from, sorted.
func (t *Table) From(token string) []string { return slices.Clone(t.from[token]) }

// token is Token that also records conn, when it is not "", as a connection the value came from.
func (t *Table) token(value any, field, conn string) string {
	tok := t.tokenOf(value, kindOf(field), conn)
	if namesSomeone(field) {
		t.named[tok] = true
	}
	return tok
}

// tokenOf is token with the kind given.
func (t *Table) tokenOf(value any, kind, conn string) string {
	return t.placeholder(value, kind, conn, false)
}

func (t *Table) placeholder(value any, kind, conn string, soft bool) string {
	size := len(t.m)
	tok := t.newToken(value, kind)
	if kind != anyKind {
		t.named[tok] = true
	}
	if soft && len(t.m) > size {
		t.soft[tok] = true
	} else if !soft && t.soft[tok] {
		delete(t.soft, tok)
		t.known = nil
		if personKinds[kind] {
			if text, ok := value.(string); ok {
				i, _ := slices.BinarySearch(t.people, text)
				t.people = slices.Insert(t.people, i, text)
			}
		}
	}
	if conn != "" && !slices.Contains(t.from[tok], conn) {
		t.from[tok] = append(t.from[tok], conn)
		sort.Strings(t.from[tok])
	}
	return tok
}

// newToken returns the value's placeholder, a new one of kind when it has none.
func (t *Table) newToken(value any, kind string) string {
	k := valueKey(value)
	if tok, ok := t.byVal[k]; ok {
		return tok
	}
	if t.Number != nil {
		t.counts[kind] = t.Number(kind, t.counts[kind])
	} else {
		t.counts[kind]++
	}
	tok := fmt.Sprintf("[%s %d]", kind, t.counts[kind])
	for { // never reuse a token, even in a table that skipped numbers
		if _, taken := t.m[tok]; !taken {
			break
		}
		t.counts[kind]++
		tok = fmt.Sprintf("[%s %d]", kind, t.counts[kind])
	}
	t.m[tok] = value
	t.addPerson(tok, value)
	t.byVal[k] = tok
	return tok
}

// partToken returns the placeholder for spelling, a word of the value behind whole as the text
// writes it, made on first sight. It is never looked up by value, so the same word elsewhere is
// not hidden for being a part.
func (t *Table) partToken(whole, spelling, conn string) string {
	k := whole + "\x00" + spelling
	tok, ok := t.parts[k]
	if !ok {
		base := strings.TrimSuffix(whole, "]")
		for { // never reuse a token, even in a table that skipped numbers
			t.partCount[whole]++
			tok = fmt.Sprintf("%s part %d]", base, t.partCount[whole])
			if _, taken := t.m[tok]; !taken {
				break
			}
		}
		t.m[tok] = spelling
		t.parts[k] = tok
	}
	if conn != "" && !slices.Contains(t.from[tok], conn) {
		t.from[tok] = append(t.from[tok], conn)
		sort.Strings(t.from[tok])
	}
	return tok
}

// Reveal returns v with every placeholder in it replaced by what it stands for. A string that is
// exactly one placeholder becomes the hidden value itself, so a number comes back a number.
func (t *Table) Reveal(v any) any {
	switch x := v.(type) {
	case string:
		if real, ok := t.m[x]; ok {
			return real
		}
		return tokenRE.ReplaceAllStringFunc(x, func(tok string) string {
			if real, ok := t.m[tok]; ok {
				return fmt.Sprint(real)
			}
			return tok
		})
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = t.Reveal(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = t.Reveal(item)
		}
		return out
	}
	return v
}

// Flows reports whether a value of kind read from connection from may be filled in on
// connection to.
type Flows func(from, to, kind string) bool

// Stopped is a placeholder that was not filled in: where its value came from, its kind, and the
// connections it may not go to (nil when where the call goes is not known).
type Stopped struct {
	Token string
	Kind  string
	From  []string
	To    []string
}

// Reach gives the connections a value at a place in a call can get to. The place is an RFC 6901
// JSON pointer into the call ("" is all of it). known is false when where the place goes is not
// known; an empty to with known true means the place reaches no connection.
type Reach func(pointer string) (to []string, known bool)

// RevealFor is Reveal for a call to connection to: a placeholder is filled in only when to is
// one of the connections its value was read from, or one of those allows a flow of its kind to
// to. A placeholder whose origin is not known is filled in nowhere. Every placeholder that is
// not filled in is listed once, sorted; when any is, the caller must not send the result, which
// is v with only the allowed placeholders filled in.
func (t *Table) RevealFor(v any, to string, allowed Flows) (any, []Stopped) {
	return t.RevealWhere(v, func(string) ([]string, bool) { return []string{to}, true }, allowed)
}

// RevealWhere is Reveal for a call whose places reach the connections reach gives. A
// placeholder at a place is filled in only when the place's reach is known and every connection
// in it is one the value was read from, or one an origin allows a flow of its kind to. A place
// that reaches no connection fills in every placeholder the table holds; a place whose reach is
// not known fills in none. Every placeholder that is not filled in is listed once, sorted, with
// the connections it may not go to gathered over every place it was stopped at; when any is,
// the caller must not send the result.
func (t *Table) RevealWhere(v any, reach Reach, allowed Flows) (any, []Stopped) {
	stopped := map[string]*Stopped{}
	unknown := map[string]bool{}
	ok := func(tok, ptr string) bool {
		to, known := reach(ptr)
		from := t.from[tok]
		kind := KindOf(tok)
		var denied []string
		if known {
			for _, c := range to {
				if slices.Contains(from, c) {
					continue
				}
				if !ScriptToken(tok) && allowed != nil && slices.ContainsFunc(from, func(f string) bool { return allowed(f, c, kind) }) {
					continue
				}
				denied = append(denied, c)
			}
			if len(denied) == 0 {
				return true
			}
		}
		st := stopped[tok]
		if st == nil {
			st = &Stopped{Token: tok, Kind: kind, From: slices.Clone(from)}
			stopped[tok] = st
		}
		if !known {
			unknown[tok] = true
		}
		for _, c := range denied {
			if !slices.Contains(st.To, c) {
				st.To = append(st.To, c)
			}
		}
		return false
	}
	out := t.revealIf(v, "", ok)
	if len(stopped) == 0 {
		return out, nil
	}
	list := make([]Stopped, 0, len(stopped))
	for tok, st := range stopped {
		if unknown[tok] {
			st.To = nil
		} else {
			sort.Strings(st.To)
		}
		list = append(list, *st)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Token < list[j].Token })
	return out, list
}

// pointerToken escapes a key for an RFC 6901 JSON pointer.
func pointerToken(k string) string {
	return strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
}

func (t *Table) revealIf(v any, ptr string, ok func(token, ptr string) bool) any {
	switch x := v.(type) {
	case string:
		if real, known := t.m[x]; known {
			if ok(x, ptr) {
				return real
			}
			return x
		}
		return tokenRE.ReplaceAllStringFunc(x, func(tok string) string {
			if real, known := t.m[tok]; known && ok(tok, ptr) {
				return fmt.Sprint(real)
			}
			return tok
		})
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = t.revealIf(item, ptr+"/"+strconv.Itoa(i), ok)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = t.revealIf(item, ptr+"/"+pointerToken(k), ok)
		}
		return out
	}
	return v
}

// Origins returns the connections each placeholder's value was read from, for the placeholders
// that have any.
func (t *Table) Origins() map[string][]string {
	out := make(map[string][]string, len(t.from))
	for tok, from := range t.from {
		if len(from) > 0 {
			out[tok] = slices.Clone(from)
		}
	}
	return out
}

// ScriptToken reports whether the placeholder has a script's own kind.
func ScriptToken(token string) bool {
	switch KindOf(token) {
	case "password", "key", "server", "login", "file", "folder", "mail", "person", "number":
		return true
	}
	return false
}

// Adopt binds a script value only to the selected connections. A read of
// the same value still gets its own placeholder and origins.
func (t *Table) Adopt(token, value string, conns []string) {
	if !ScriptToken(token) || value == "" || KindOf(token) == "password" || KindOf(token) == "key" {
		return
	}
	if _, exists := t.m[token]; exists {
		return
	}
	t.m[token] = value
	t.from[token] = slices.Clone(conns)
	t.known = nil
}

// Retire invalidates an ambiguous number for the rest of the session.
func (t *Table) Retire(token string) {
	if ScriptToken(token) {
		delete(t.m, token)
		delete(t.from, token)
		t.known = nil
	}
}

// AddOrigins records conns as connections the value behind token was read from. A token the
// table does not hold and empty ids are ignored.
func (t *Table) AddOrigins(token string, conns []string) {
	if ScriptToken(token) {
		return
	}
	if _, ok := t.m[token]; !ok {
		return
	}
	for _, c := range conns {
		if c != "" && !slices.Contains(t.from[token], c) {
			t.from[token] = append(t.from[token], c)
		}
	}
	sort.Strings(t.from[token])
}

// Attribute records where the values in v came from: every string or number in v that the
// table hides, and every value it hides that appears as whole words inside text in v (case
// ignored), gets the connections of the longest pointer in from that covers its place. A pointer
// covers a place when it is "", equals the place, or is a prefix of it up to a "/".
func (t *Table) Attribute(v any, from map[string][]string) {
	if len(from) == 0 {
		return
	}
	var hidden []string
	whole := map[string]bool{}
	for tok, v := range t.m {
		if _, _, part := partOf(tok); part {
			continue
		}
		if s, ok := v.(string); ok {
			hidden = append(hidden, s)
			whole[fold(s)] = true
		}
	}
	t.attribute(v, "", from, hidden, whole)
}

// attribute is Attribute at place ptr; hidden is the text values the table holds, and whole
// marks each of them, folded, as matched only as whole words.
func (t *Table) attribute(v any, ptr string, from map[string][]string, hidden []string, whole map[string]bool) {
	switch x := v.(type) {
	case []any:
		for i, item := range x {
			t.attribute(item, ptr+"/"+strconv.Itoa(i), from, hidden, whole)
		}
		return
	case map[string]any:
		for k, item := range x {
			t.attribute(item, ptr+"/"+pointerToken(k), from, hidden, whole)
		}
		return
	case string, json.Number, float64, int, int64:
	default:
		return
	}
	best, found := "", false
	for key := range from {
		if Covers(key, ptr) && (!found || len(key) > len(best)) {
			best, found = key, true
		}
	}
	if !found {
		return
	}
	if tok, ok := t.byVal[valueKey(v)]; ok {
		t.AddOrigins(tok, from[best])
		return
	}
	if s, ok := v.(string); ok {
		// Values the table hides that appear inside text as whole words.
		replaceKnown(s, hidden, whole, func(value, _ string) string {
			tok := t.byVal[valueKey(value)]
			t.AddOrigins(tok, from[best])
			return tok
		})
	}
}

// Covers reports whether JSON pointer key covers the place ptr: key is "", equals ptr, or is a
// prefix of it up to a "/".
func Covers(key, ptr string) bool {
	return key == "" || key == ptr || strings.HasPrefix(ptr, key+"/")
}

// HideKnown returns text with every value the table already hides replaced by its placeholder:
// what a person types or a system answers about somebody the model knows only as a placeholder
// stays one. Names, logins, addresses, numbers and ids are also found inside words, as in
// "ada.example-old"; a word that names nobody by itself, such as a state, only as a whole word (see
// wholeWord). Values of fewer than 3 characters are left alone; longer values win over shorter
// ones, case is ignored, and the text is read once, so a placeholder already put in is never
// rewritten.
//
// It is for texts whose words are not known to be fixed. In a sentence of incentru, hide each value
// put into it instead (i18n.Msg.Map).
func (t *Table) HideKnown(text string) string {
	var hidden []string
	whole, inside := map[string]bool{}, map[string]bool{}
	for tok, v := range t.m {
		if _, _, part := partOf(tok); part {
			continue
		}
		if s, ok := v.(string); ok {
			hidden = append(hidden, s)
			if t.wholeWord(tok, s) {
				whole[fold(s)] = true
			} else {
				inside[fold(s)] = true
			}
		}
	}
	for v := range inside { // of two values that read the same, the one found in more places decides
		delete(whole, v)
	}
	return replaceKnown(text, hidden, whole, func(value, _ string) string { return t.byVal[valueKey(value)] })
}

// wholeWord says HideKnown looks for the value behind tok as a whole word only: it is made of
// words, was met only in fields that don't say it names a person or a thing, and its script puts spaces
// between words. A digit or a sign such as "@" or "." makes it look like an id or an address,
// which are found anywhere.
func (t *Table) wholeWord(tok, value string) bool {
	return KindOf(tok) == anyKind && !t.named[tok] && !strings.ContainsFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && r != ' ' || unicode.In(r, unspaced...)
	})
}

// unspaced are the scripts written without spaces between words.
var unspaced = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai,
	unicode.Lao, unicode.Khmer, unicode.Myanmar}

// HideValues returns text with each of values in it replaced by a placeholder: "[value 1]" for
// the first value it names, "[value 2]" for the next, the same value always the same placeholder.
// Nothing says what the values are, so each is also found inside words. Values of fewer than 3
// characters are left alone, case is ignored and the longest value wins. It keeps the values of a
// run out of the text that is sent about it, such as an error message, while the text still says
// what went wrong.
func HideValues(text string, values []string) string {
	toks := map[string]string{}
	return replaceKnown(text, values, nil, func(value, _ string) string {
		k := fold(value)
		if tok, ok := toks[k]; ok {
			return tok
		}
		toks[k] = fmt.Sprintf("[value %d]", len(toks)+1)
		return toks[k]
	})
}

// Values is a set of values to find in texts, made once for any number of texts. Matching is
// HideKnown's: values of fewer than 3 characters are left alone, case is ignored, whole words
// only, and the longest value wins.
type Values struct{ ix *knownIndex }

// NewValues returns the set of values.
func NewValues(values []string) *Values { return &Values{ix: newKnownIndex(values, nil)} }

// Replace returns text with each value of the set in it replaced by what tok gives for the value
// and the text it matched, as written.
func (v *Values) Replace(text string, tok func(value, matched string) string) string {
	return v.ix.replace(text, tok)
}

// Spans returns where the values of the set are in text, as the start and end of each, in order.
func (v *Values) Spans(text string) [][]int {
	var out [][]int
	v.ix.each(text, func(from, to int, _ string) { out = append(out, []int{from, to}) })
	return out
}

// TrimPartial returns text without the end that could be the start of one of values, case
// ignored. A text cut short can end inside a value, where no match finds it; trimmed, it keeps
// no part of the value in clear.
func TrimPartial(text string, values []string) string {
	ft := fold(text)
	longest := 0
	starts := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" {
			continue
		}
		fv := fold(v)
		starts = append(starts, fv)
		longest = max(longest, utf8.RuneCountInString(fv))
	}
	sort.Strings(starts)
	// The runes of text and of its fold line up one to one, so the n-th rune from the end starts
	// both ends. Each end one rune longer than the last; the longest that starts a value is cut.
	cut, at, fat := len(text), len(text), len(ft)
	for n := 0; n < longest && at > 0; n++ {
		_, size := utf8.DecodeLastRuneInString(text[:at])
		_, fsize := utf8.DecodeLastRuneInString(ft[:fat])
		at, fat = at-size, fat-fsize
		end := ft[fat:]
		if i := sort.SearchStrings(starts, end); i < len(starts) && strings.HasPrefix(starts[i], end) {
			cut = at
		}
	}
	return text[:cut]
}

// minKnown is the fewest characters a value has for HideKnown and HideValues to hide it.
const minKnown = 3

// replaceKnown replaces each of values that text contains, reading text once: case is ignored
// and, at one position, the longest value wins. tok gives the replacement for the value matched
// (of values that differ only in case, the one sorted first) and the text it matched, as written.
//
// A folded value in whole matches only as a whole word: where the runes before and after it are
// not letters or digits. whole may be nil.
func replaceKnown(text string, values []string, whole map[string]bool, tok func(value, matched string) string) string {
	return newKnownIndex(values, whole).replace(text, tok)
}

// knownIndex is a set of values to look for in texts, made once for any number of texts. Values
// of fewer than minKnown characters are left out.
type knownIndex struct {
	// byFold maps a folded value to the value it was made from: of values that differ only in
	// case, the one sorted first.
	byFold map[string]string
	// byStart lists the folded values by their first minKnown runes, longest first.
	byStart map[string][]string
	whole   map[string]bool
}

func newKnownIndex(values []string, whole map[string]bool) *knownIndex {
	ix := &knownIndex{byFold: map[string]string{}, byStart: map[string][]string{}, whole: whole}
	for _, v := range values {
		if utf8.RuneCountInString(v) < minKnown {
			continue
		}
		fv := fold(v)
		have, ok := ix.byFold[fv]
		if !ok {
			start := fv[:runesEnd(fv, minKnown)]
			ix.byStart[start] = append(ix.byStart[start], fv)
		}
		if !ok || v < have {
			ix.byFold[fv] = v
		}
	}
	for _, l := range ix.byStart {
		sort.Slice(l, func(i, j int) bool {
			li, lj := utf8.RuneCountInString(l[i]), utf8.RuneCountInString(l[j])
			if li != lj {
				return li > lj
			}
			return l[i] < l[j]
		})
	}
	return ix
}

// runesEnd is the byte offset in s after its first n runes, or len(s) when it has fewer.
func runesEnd(s string, n int) int {
	end := 0
	for ; n > 0 && end < len(s); n-- {
		_, size := utf8.DecodeRuneInString(s[end:])
		end += size
	}
	return end
}

// replace returns text with each value of the index it contains replaced by tok, reading text
// once. Text that contains none is returned as it is.
func (ix *knownIndex) replace(text string, tok func(value, matched string) string) string {
	var b strings.Builder
	written := 0
	ix.each(text, func(from, to int, value string) {
		b.WriteString(text[written:from])
		b.WriteString(tok(value, text[from:to]))
		written = to
	})
	if written == 0 {
		return text
	}
	b.WriteString(text[written:])
	return b.String()
}

// each calls hit with where each value of the index is in text, in order, reading text once.
func (ix *knownIndex) each(text string, hit func(from, to int, value string)) {
	if len(ix.byFold) == 0 {
		return
	}
	ft := fold(text)
	// text and ft hold the same runes in the same order, so i and fi step through them together.
	i, fi := 0, 0
	step := func(runes int) {
		for ; runes > 0 && i < len(text); runes-- {
			_, size := utf8.DecodeRuneInString(text[i:])
			_, fsize := utf8.DecodeRuneInString(ft[fi:])
			i, fi = i+size, fi+fsize
		}
	}
	for i < len(text) {
		found := ""
		for _, fv := range ix.byStart[ft[fi:fi+runesEnd(ft[fi:], minKnown)]] {
			if strings.HasPrefix(ft[fi:], fv) && (!ix.whole[fv] || wordAt(ft, fi, fi+len(fv))) {
				found = fv
				break
			}
		}
		if found == "" {
			step(1)
			continue
		}
		from := i
		step(utf8.RuneCountInString(found))
		hit(from, i, ix.byFold[found])
	}
}

// wordAt reports whether s[from:to] is a whole word: the runes around it are not letters or digits.
func wordAt(s string, from, to int) bool {
	if r, _ := utf8.DecodeLastRuneInString(s[:from]); from > 0 && wordRune(r) {
		return false
	}
	if r, _ := utf8.DecodeRuneInString(s[to:]); to < len(s) && wordRune(r) {
		return false
	}
	return true
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// fold maps every rune of s to the smallest rune it equals with case ignored, as (?i) matches.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		return least
	}, s)
}

// Mask returns v as the model may see it, on connection conn, as the value of field. Keys are
// kept; a key that is never sent gets Withheld. nil and booleans say nothing about anybody and
// pass. When rows > 0, a list longer than rows is sent compact: {"count": n, "fields": [the
// union of the items' keys, when they are objects], "rows": [the first rows items]}; only the
// rows that are sent get placeholders.
//
// A free-text field (Settings.Text) whose rule is standin is sent as its placeholder; one whose
// rule is summary as its placeholder with a summary, see summarise; one whose rule is record is
// sent with the values of the record that holds it hidden, see recordNames.
//
// A value whose rule is real is sent as it is, but for the values the table hides: in a text,
// each one it contains is replaced by its placeholder, and a number that is one of them becomes
// its placeholder. That runs once the whole of v is masked, so a value hidden anywhere in v is
// hidden everywhere in it. A value seen only where it is sent as it is stays as it is.
//
// Invisible characters (see CleanText) are removed from every text sent as written, before the
// values the table hides are looked for in it; a value that becomes a placeholder keeps them, so
// that it fills in as it was read.
func Mask(v any, t *Table, s Settings, conn, field string, rows int) any {
	out, _ := MaskReport(v, t, s, conn, field, rows)
	return out
}

// MaskReport is Mask, and says what it sent of free text.
func MaskReport(v any, t *Table, s Settings, conn, field string, rows int) (any, Report) {
	var rep Report
	s.report = &rep
	h := plainHider{t: t, rep: &rep}
	if o, ok := s.Schemas.(Observer); ok && conn != "" {
		o.Observe(conn, v) // before the classes are read, so this result's own values count
	}
	out := h.walk(mask(v, t, s.forConn(conn), conn, field, rows, false))
	return out, rep
}

// MaskItems masks items[from:to] from a list MaskReport read earlier. Sign-up
// hints use the whole list. Lists inside those items are still cut to rows.
func MaskItems(items []any, from, to int, t *Table, s Settings, conn, field string, rows int) ([]any, Report) {
	var rep Report
	s.report = &rep
	out := maskRange(items, from, to, t, s.forConn(conn), conn, field, rows)
	(&plainHider{t: t, rep: &rep}).walk(out)
	return out, rep
}

func maskRange(items []any, from, to int, t *Table, s Settings, conn, field string, rows int) []any {
	s.OnCut = nil // a list inside this one's items is not kept on its own
	nearby := closeSignUps(items, s, conn)
	out := make([]any, to-from)
	for i := from; i < to; i++ {
		out[i-from] = mask(items[i], t, s, conn, field, rows, nearby[i])
	}
	return out
}

// secretIn checks a string for a value shaped like a secret: ok is false when v holds one and is
// to be left out whole; otherwise v comes back with any secret in it cut out. Only free text sent
// as written, with its record's names hidden or summarised keeps the rest of its words.
func secretIn(v any, s Settings, field, conn string) (any, bool) {
	text, isText := v.(string)
	if !isText || !SecretValue(text) {
		return v, true
	}
	if s.isText(field, conn) {
		switch s.Rule(field, conn) {
		case Real, Record, Summary:
			return HideSecrets(text), true
		}
	}
	return nil, false
}

// mask is Mask without the last pass: a value whose rule is real comes back as a plain.
func mask(v any, t *Table, s Settings, conn, field string, rows int, nearby bool) any {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys) // placeholder numbers do not depend on map order
		out := make(map[string]any, len(x))
		var names *recordNames
		record := func() *recordNames { // the record's values, read once and only when needed
			if names == nil {
				names = newRecordNames(x, t, s, conn)
			}
			return names
		}
		for _, k := range keys {
			value, ok := secretIn(x[k], s, k, conn)
			if !ok {
				out[k] = s.withheld()
				if ft := s.tally(k); ft != nil {
					ft.LeftOut++
				}
				continue
			}
			vs := s.of(value)
			rule := vs.Rule(k, conn)
			if rule != Never && notText(value) {
				rule = Standin
			}
			switch rule {
			case Hints:
				if login, ok := value.(string); ok && loginField(k) {
					vs.signs = displaySigns(x, login, s, conn)
					if nearby {
						vs.signs = append(vs.signs, "made within minutes of others")
					}
				}
			case Never:
				out[k] = s.withheld()
				if ft := s.tally(k); ft != nil {
					ft.LeftOut++
				}
				continue
			case Record:
				if !vs.isText(k, conn) {
					break // record is for free text; any other value gets its placeholder
				}
				if masked, ok := hideInText(value, record, s.report); ok {
					out[k] = markWritten(masked, s)
					if ft := s.tally(k); ft != nil {
						ft.NamesHidden++
					}
					continue
				}
			case Summary:
				if !vs.isText(k, conn) {
					break // summary is for free text; any other value gets its placeholder
				}
				if masked, ok := summariseText(value, t, s, conn, record); ok {
					out[k] = masked
					if ft := s.tally(k); ft != nil {
						ft.Summarised++
					}
					continue
				}
			}
			out[k] = mask(value, t, vs, conn, k, rows, false)
		}
		return out
	case []any:
		if rows > 0 && len(x) > rows {
			return compact(x, t, s, conn, field, rows)
		}
		return maskRange(x, 0, len(x), t, s, conn, field, rows)
	case nil, bool:
		return v
	}
	v, ok := secretIn(v, s, field, conn)
	ft := s.tally(field)
	if !ok {
		if ft != nil {
			ft.LeftOut++
		}
		return s.withheld()
	}
	s = s.of(v)
	rule := s.Rule(field, conn)
	data := rule != Never && notText(v)
	if data {
		rule = Standin
	}
	switch rule {
	case Real:
		ft.countShown(v)
		if s.structure(field, conn, s.Class(field, conn).Class) {
			return v // a hidden value that reads the same is not what the class stands for
		}
		if _, isText := v.(string); isText && s.isText(field, conn) {
			return s.written(plain{v, conn})
		}
		return plain{v, conn}
	case Never:
		if ft != nil {
			ft.LeftOut++
		}
		return nil
	}
	// standin or hints, or record or summary on a value no record holds
	if ft != nil {
		ft.Hidden++
	}
	class := s.Class(field, conn).Class
	if text, ok := v.(string); ok && class == FreeText && !data {
		if ft != nil && strings.TrimSpace(text) != "" {
			ft.HeldWhole++
		}
		return heldBack(text, t, conn)
	}
	kind := s.kindOf(field, conn)
	if kind == "value" && class == Identifier {
		kind = "id"
	}
	soft := class == Organisational && !personKinds[kind] && !personKinds[kindOf(field)] &&
		!SecretShaped(field) && !s.hasException(field, conn)
	tok := t.placeholder(v, kind, conn, soft)
	if namesSomeone(field) || class == Personal && s.saidPersonal(field, conn) {
		t.named[tok] = true
	}
	if text, ok := v.(string); ok && rule == Hints && strings.TrimSpace(text) != "" {
		return hinted(text, tok, s.signs)
	}
	return tok
}

func compact(items []any, t *Table, s Settings, conn, field string, rows int) map[string]any {
	out := map[string]any{"count": len(items)}
	seen := map[string]bool{}
	fields := []string{}
	objects := false
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			objects = true
			for k := range m {
				if !seen[k] {
					seen[k] = true
					fields = append(fields, k)
				}
			}
		}
	}
	if objects {
		sort.Strings(fields)
		out["fields"] = fields
	}
	if s.OnCut != nil {
		if id := s.OnCut(items, field); id != "" {
			out["list"] = id
		}
	}
	out["rows"] = maskRange(items, 0, rows, t, s, conn, field, rows)
	return out
}

// plain is a value Mask sends as it is, once the values the table hides are hidden in it, and the
// connection it was read from.
type plain struct {
	v    any
	conn string
}

// plainHider hides, in the values a result sends as they are, the values the table hides: a
// string or a number of at least minKnown characters, except plain fields hidden only by class or level and parts of a
// record's text. A value that is one word (letters and digits only, such as a given name or a
// number) matches as a whole word, so "Ion" does not rewrite "Operations" and an id does not
// rewrite a longer number; any other value (an email, a name of several words, a phone number)
// matches anywhere. Case is ignored and the longest value wins. A placeholder put in records the
// connection, as reading its value in any other field does.
type plainHider struct {
	t     *Table
	rep   *Report      // counts the invisible characters removed; may be nil
	known *knownValues // made on first use
}

// walk returns v with each plain in it replaced by what it sends. Maps and lists are changed in
// place: mask made them.
func (h *plainHider) walk(v any) any {
	switch x := v.(type) {
	case plain:
		return h.hide(x)
	case map[string]any:
		for k, item := range x {
			if p, ok := item.(plain); ok {
				x[k] = h.hide(p)
			} else {
				h.walk(item)
			}
		}
	case []any:
		for i, item := range x {
			if p, ok := item.(plain); ok {
				x[i] = h.hide(p)
			} else {
				h.walk(item)
			}
		}
	}
	return v
}

func (h *plainHider) hide(p plain) any {
	text, number := scalarText(p.v)
	if _, isText := p.v.(string); !isText && !number {
		return p.v
	}
	if h.known == nil {
		h.known = h.t.knownValues()
	}
	token := func(value string) string {
		tok := h.known.tokens[value]
		h.t.AddOrigins(tok, []string{p.conn})
		return tok
	}
	if number {
		if value, ok := h.known.ix.byFold[fold(text)]; ok {
			return token(value)
		}
		return p.v
	}
	text = cleanWritten(text, h.rep)
	return h.known.ix.replace(text, func(value, _ string) string { return token(value) })
}

// knownValues is an index of the values a table hides, and the placeholder of each.
type knownValues struct {
	ix *knownIndex
	// tokens maps the text of each value the index holds to its placeholder.
	tokens map[string]string
	// size is how many entries the table had when the index was made.
	size int
}

// knownValues returns the index of the values the table hides, made again when the table grew.
func (t *Table) knownValues() *knownValues {
	if t.known != nil && t.known.size == len(t.m) {
		return t.known
	}
	toks := make([]string, 0, len(t.m))
	for tok := range t.m {
		if _, _, part := partOf(tok); !part && !t.soft[tok] {
			toks = append(toks, tok)
		}
	}
	sort.Strings(toks) // of two values that read the same, the first placeholder wins
	tokens := map[string]string{}
	var values []string
	whole := map[string]bool{}
	add := func(text, tok string) {
		if _, ok := tokens[text]; ok {
			return
		}
		tokens[text] = tok
		values = append(values, text)
		if !strings.ContainsFunc(text, func(r rune) bool { return !wordRune(r) }) {
			whole[fold(text)] = true
		}
	}
	for _, tok := range toks {
		v := t.m[tok]
		text, number := scalarText(v)
		if _, isText := v.(string); !isText && !number {
			continue
		}
		add(text, tok)
		if number {
			add(fmt.Sprint(v), tok) // as Reveal writes it in a text
		}
	}
	t.known = &knownValues{ix: newKnownIndex(values, whole), tokens: tokens, size: len(t.m)}
	return t.known
}
