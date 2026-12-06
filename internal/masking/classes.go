// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"slices"
	"strings"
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

// Where a class comes from. Of two sources that class a field alike, the first in this order is
// the one reported.
const (
	// SourceBuiltIn is the node's own defaults: secret-shaped names, the fields that identify
	// nobody and the common free-text fields.
	SourceBuiltIn = "built-in"
	// SourceConnector is the connector's module, on its own connections.
	SourceConnector = "connector"
	// SourceSchema is the schema the system describes, such as a directory's attribute types or
	// an API document.
	SourceSchema = "schema"
	// SourceYou is the owner's choice.
	SourceYou = "you"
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

// Class is what field holds on connection conn: the strictest class its sources give it, or
// personal when none classes it.
func (s Settings) Class(field, conn string) Classed {
	name := strings.ToLower(field)
	var c Classed
	if secretKey.MatchString(name) {
		c = Stricter(c, Classed{Class: Credential, Source: SourceBuiltIn, Why: "its name says it holds a secret"})
	}
	if s.Plain[name] {
		if builtInPlain[name] {
			c = Stricter(c, Classed{Class: Organisational, Source: SourceBuiltIn, Why: "it is on the list of fields that identify nobody"})
		} else {
			c = Stricter(c, Classed{Class: Organisational, Source: SourceYou, Why: "listed as identifying nobody"})
		}
	}
	if s.Text[name] {
		c = Stricter(c, Classed{Class: FreeText, Source: SourceBuiltIn, Why: "it is on the list of fields that hold free text"})
	}
	if found, ok := s.schemaClasses(conn)[name]; ok && found.Class != "" {
		found.Kind = ""
		c = Stricter(c, found)
	}
	for _, ch := range s.Classes {
		if ch.Field != name || (ch.Conn != "" && ch.Conn != conn) {
			continue
		}
		why := "chosen for every connection"
		if ch.Conn != "" {
			why = "chosen for this connection"
		}
		c = Stricter(c, Classed{Class: ch.Class, Source: SourceYou, Why: why})
	}
	if c.Class == "" {
		return Classed{Class: Personal}
	}
	return c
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
	s.resolvedFor = conn
	return s
}

// kindOf is the kind of placeholder a value of field gets on conn: the kind the connector names
// for it, or the generic one its name gives.
func (s Settings) kindOf(field, conn string) string {
	if k := s.schemaClasses(conn)[strings.ToLower(field)].Kind; k != "" {
		return k
	}
	return kindOf(field)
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
