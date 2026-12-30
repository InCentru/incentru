// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
)

// Class is what a field holds. It decides how the level treats the field's value: a credential
// is never sent, only an organisational field is sent as it is at level masked, and free text
// gets the rules made for it.
type Class string

// Classes, strictest first.
const (
	// Credential is secret material: a password, a key, a recovery code. Never sent.
	Credential Class = "credential"
	// Personal is about a person: a name, an address, a phone number.
	Personal Class = "personal"
	// Identifier points at one record or person: a number, a login, a badge.
	Identifier Class = "identifier"
	// FreeText is text people write, such as a description or a note; it can name anybody.
	FreeText Class = "text"
	// Organisational identifies nobody: a status, a type, a department.
	Organisational Class = "organisational"
)

// ClassNames lists the classes, strictest first.
var ClassNames = []Class{Credential, Personal, Identifier, FreeText, Organisational}

var classOrder = map[Class]int{Credential: 0, Personal: 1, Identifier: 2, FreeText: 3, Organisational: 4}

// ValidClass reports whether c names a class.
func ValidClass(c string) bool { _, ok := classOrder[Class(c)]; return ok }

// Where a class comes from, strongest signal first. Of two sources that class a field alike, the
// first in this order is the one reported. Values, the local model and the built-in name rules
// only ever make a field stricter.
const (
	// SourceSchema is the schema the system describes, such as a directory's attribute types or
	// an API document.
	SourceSchema = "schema"
	// SourceConnector is the connector's module, on its own connections.
	SourceConnector = "connector"
	// SourceYou is the owner's choice.
	SourceYou = "you"
	// SourceValues is what the field's values looked like, read on this machine (FieldProfile).
	SourceValues = "values"
	// SourceModel is a local model's reading of the field's name and description.
	SourceModel = "model"
	// SourceBuiltIn is the node's own defaults: secret-shaped names, the fields that identify
	// nobody and the common free-text fields.
	SourceBuiltIn = "built-in"
)

// Classed is a field's class, the source that set it and why, in words for the owner. A field no
// source classes is personal with Source "".
type Classed struct {
	Class  Class
	Source string
	Why    string
	// Kind, when set, is the kind of placeholder the field's value gets (one of Kinds, never
	// "text"), where the connector knows better than the field's name. It is no class: an entry
	// may carry a Kind and no Class.
	Kind string
	// Structure says the field's values are part of the system's layout, like the names of its
	// fields: they say what kind of thing an entry is. See Settings.structure.
	Structure bool
}

// Schemas gives the classes the connectors and the systems' schemas set on one connection,
// keyed by lower-case field name. Of a connector's and a schema's class for one field, the
// implementation keeps the stricter (Stricter).
type Schemas interface {
	Classes(conn string) map[string]Classed
}

// ClassChoice is the owner's class for a field. Conn "" applies it on every connection.
type ClassChoice struct {
	Field string
	Conn  string
	Class Class
}

// Stricter returns the stricter of a and b, a when they are alike. A zero Classed loses.
func Stricter(a, b Classed) Classed {
	if a.Class == "" {
		return b
	}
	if b.Class != "" && classOrder[b.Class] < classOrder[a.Class] {
		return b
	}
	return a
}

var builtInPlain = func() map[string]bool {
	m := make(map[string]bool, len(DefaultPlain))
	for _, f := range DefaultPlain {
		m[f] = true
	}
	return m
}()

// Found is what a connection's values and a local model say about one of its fields.
type Found struct {
	// Values is the class the field's values show (Source SourceValues); Model the one a local
	// model reads in its name and description (Source SourceModel). Zero when they say nothing.
	Values Classed
	Model  Classed
	// Kind is the kind of placeholder the values show, such as "email".
	Kind string
	// NotKinds are kinds the field's name suggests that its values contradict.
	NotKinds []string
	// New is set for a field first seen after the connection's first inventory: the lists of
	// fields that identify nobody or hold free text do not apply to it until the owner classes it.
	New bool
	// Suggest is a looser class the values suggest; it is shown to the owner and never applied.
	Suggest Class
	// SuggestWhy says why the values suggest it, in words the owner can judge.
	SuggestWhy string
}

// Observer is a Schemas that also reads the results masked on a connection, to profile their
// values (ProfileResult).
type Observer interface {
	Observe(conn string, v any)
}

// Evidence is a Schemas that also knows, per connection, what the fields' values and a local
// model say, keyed by lower-case field name.
type Evidence interface {
	Evidence(conn string) map[string]Found
}

// Unobserved returns s without its Observer, for masking text whose values say nothing about a
// connection's fields, such as the platform's own words.
func Unobserved(s Schemas) Schemas {
	if s == nil {
		return nil
	}
	return unobserved{s}
}

type unobserved struct{ Schemas }

func (u unobserved) Evidence(conn string) map[string]Found {
	if e, ok := u.Schemas.(Evidence); ok {
		return e.Evidence(conn)
	}
	return nil
}

// Class is what field holds on connection conn: the strictest class its sources give it, or
// personal when none classes it.
func (s Settings) Class(field, conn string) Classed {
	var c Classed
	for _, sig := range s.signals(field, conn) {
		c = Stricter(c, sig)
	}
	if c.Class == "" {
		return Classed{Class: Personal}
	}
	c.Kind, c.Structure = "", false
	return c
}

// Explain lists what each source says field holds on conn, strongest source first. The class is
// the strictest of them (Class).
func (s Settings) Explain(field, conn string) []Classed {
	var out []Classed
	for _, sig := range s.signals(field, conn) {
		sig.Kind, sig.Structure = "", false
		out = append(out, sig)
	}
	return out
}

// of returns s for masking the value v: a number is not free text because of its field's name
// alone (see signals).
func (s Settings) of(v any) Settings {
	switch v.(type) {
	case nil, string, bool, map[string]any, []any:
		s.number = false
	default:
		_, s.number = scalarText(v)
	}
	return s
}

// signals are the classes the sources give field on conn, in the order of the sources. What the
// values and a local model say counts only where it is as strict as the class the other sources
// give, or as personal when none does, or stricter: they never loosen a field. For a number, the
// built-in list of free-text names counts only when no schema, connector or owner classes the
// field: "comments" can be a text or how many there are, and they know which.
func (s Settings) signals(field, conn string) []Classed {
	name := strings.ToLower(field)
	var head, tail []Classed
	if found, ok := s.schemaClasses(conn)[name]; ok && found.Class != "" {
		head = append(head, found)
	}
	chosen := false
	for _, ch := range s.Classes {
		if ch.Field != name || (ch.Conn != "" && ch.Conn != conn) {
			continue
		}
		why := i18n.T(i18n.English, "chosen for every connection")
		if ch.Conn != "" {
			why = i18n.T(i18n.English, "chosen for this connection")
		}
		chosen = true
		head = append(head, Classed{Class: ch.Class, Source: SourceYou, Why: why})
	}
	found := s.evidence(conn)[name]
	if secretKey.MatchString(name) {
		tail = append(tail, Classed{Class: Credential, Source: SourceBuiltIn, Why: i18n.T(i18n.English, "its name says it holds a secret")})
	}
	if s.Plain[name] {
		switch {
		case !builtInPlain[name]:
			tail = append(tail, Classed{Class: Organisational, Source: SourceYou, Why: i18n.T(i18n.English, "listed as identifying nobody")})
		case !found.New || chosen:
			tail = append(tail, Classed{Class: Organisational, Source: SourceBuiltIn, Why: i18n.T(i18n.English, "it is on the list of fields that identify nobody")})
		}
	}
	if s.Text[name] && (!found.New || chosen) && !(s.number && len(head) > 0) {
		tail = append(tail, Classed{Class: FreeText, Source: SourceBuiltIn, Why: i18n.T(i18n.English, "it is on the list of fields that hold free text")})
	}
	if found.New && !chosen && len(head)+len(tail) == 0 {
		tail = append(tail, Classed{Class: Personal, Source: SourceBuiltIn, Why: NewFieldWhy})
	}
	out := head
	if !chosen && !s.schemaClasses(conn)[name].Structure {
		base := Classed{Class: Personal}
		if len(head)+len(tail) > 0 {
			base = Classed{}
			for _, c := range append(slices.Clone(head), tail...) {
				base = Stricter(base, c)
			}
		}
		for _, auto := range []Classed{found.Values, found.Model} {
			if auto.Class != "" && auto.Class != Organisational && classOrder[auto.Class] <= classOrder[base.Class] {
				out = append(out, auto)
			}
		}
	}
	return append(out, tail...)
}

// structure says field, of class on conn, is part of the system's layout: its values are shown at
// every level, like the names of the fields. The owner's stricter class or exception for the field
// comes first.
func (s Settings) structure(field, conn string, class Class) bool {
	if class != Organisational || !s.schemaClasses(conn)[strings.ToLower(field)].Structure {
		return false
	}
	e := s.exception(field, conn)
	return e == "" || e == Real
}

// saidPersonal reports whether the owner, the connector or the system's schema says field holds a
// person's detail. A field that nothing classes counts as personal too, but may hold anything.
func (s Settings) saidPersonal(field, conn string) bool {
	switch c := s.Class(field, conn); c.Source {
	case SourceYou, SourceConnector, SourceSchema:
		return c.Class == Personal
	}
	return false
}

// NewFieldWhy is the reason given for a field first seen after the connection's first inventory
// that nothing else classes.
var NewFieldWhy = i18n.T(i18n.English, "new since the first inventory: hidden until you review it")

// evidence returns what the values and a local model say about conn's fields: the ones forConn
// read, or Schemas'.
func (s Settings) evidence(conn string) map[string]Found {
	if s.resolved != nil && s.resolvedFor == conn {
		return s.found
	}
	if e, ok := s.Schemas.(Evidence); ok && conn != "" {
		return e.Evidence(conn)
	}
	return nil
}

// schemaClasses returns the connector's and the schema's classes on conn: the ones forConn read,
// or Schemas'.
func (s Settings) schemaClasses(conn string) map[string]Classed {
	if s.resolved != nil && s.resolvedFor == conn {
		return s.resolved
	}
	if s.Schemas == nil {
		return nil
	}
	return s.Schemas.Classes(conn)
}

// forConn returns s with the classes of conn read once, for masking a whole result.
func (s Settings) forConn(conn string) Settings {
	if s.Schemas == nil {
		return s
	}
	s.resolved = s.Schemas.Classes(conn)
	if s.resolved == nil {
		s.resolved = map[string]Classed{}
	}
	if e, ok := s.Schemas.(Evidence); ok && conn != "" {
		s.found = e.Evidence(conn)
	}
	s.resolvedFor = conn
	return s
}

// kindOf is the kind of placeholder a value of field gets on conn: the kind the connector or the
// schema names for it, else the one its values show, else the generic one its name gives, unless
// its values contradict that.
func (s Settings) kindOf(field, conn string) string {
	name := strings.ToLower(field)
	if k := s.schemaClasses(conn)[name].Kind; k != "" {
		return k
	}
	found := s.evidence(conn)[name]
	if found.Kind != "" {
		return found.Kind
	}
	k := kindOf(field)
	if slices.Contains(found.NotKinds, k) {
		return "value"
	}
	return k
}

// Kind is the kind of placeholder a hidden value of field gets on conn, such as "email".
func (s Settings) Kind(field, conn string) string { return s.kindOf(field, conn) }

// notCount matches the names of fields whose numbers name one thing, such as an order number.
var notCount = regexp.MustCompile(`(?i:number|code|sku)$|I[dD]$`)

// Counts reports whether a number in field on conn is a count or an amount that is sent as it is:
// the field identifies nobody, its rule is real, and it does not hold an id, a phone number, a
// code or the like. Such a number says nothing about an equal value that is hidden elsewhere.
func (s Settings) Counts(field, conn string) bool {
	s.number = true
	return s.Class(field, conn).Class == Organisational && s.Rule(field, conn) == Real &&
		s.kindOf(field, conn) == "value" && !notCount.MatchString(field)
}

// isText reports whether field holds free text on conn.
func (s Settings) isText(field, conn string) bool {
	return s.Class(field, conn).Class == FreeText
}

// ClassesFrom returns the valid choices of cs, with lower-case field names, dropping the ones
// with an empty field or an unknown class.
func ClassesFrom(cs []ClassChoice) []ClassChoice {
	var out []ClassChoice
	for _, c := range cs {
		c.Field = strings.ToLower(strings.TrimSpace(c.Field))
		if c.Field == "" || !ValidClass(string(c.Class)) {
			continue
		}
		out = append(out, c)
	}
	return slices.Clip(out)
}
