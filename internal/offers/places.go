// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// place says what a value of a file is, which decides how it is read and what can be done about a
// detail in it.
type place int

const (
	placeFixed   place = iota // a value as it is: a detail in it is refused
	placeText                 // a text people read, which can be worded otherwise
	placeCode                 // an expression of an action
	placeRequest              // the expression of a request's path
	placeFormula              // a formula of a task
	placeFilled               // a text of a task with values in it
	placeField                // the name of a field, a step or an action
	placeSample               // a value that only helps to fill in a form: left out with a detail in it
)

// Limits of the texts, in characters.
const (
	maxTitle      = 60
	maxText       = 300
	maxInputTitle = 40
	maxInputWords = 4
	maxOption     = 80
)

// actionPlace is what the value at path in an action is.
func actionPlace(path []string) place {
	if len(path) == 0 {
		return placeField
	}
	last := path[len(path)-1]
	switch path[0] {
	case "title", "description", "undo_note":
		return placeText
	case "says":
		if last == "if" {
			return placeCode
		}
		return placeText
	case "output":
		return placeCode
	case "checks", "vars":
		if last == "name" || last == "code" {
			return placeField
		}
		return placeCode
	case "undo", "preview":
		if last == "action" || last == "read" {
			return placeField
		}
		return placeCode
	case "requests":
		return requestPlace(path[1:])
	case "input_schema", "output_schema":
		return schemaPlace(path[1:])
	case "classes", "require", "parts", "about":
		return placeField
	}
	return placeFixed
}

func requestPlace(path []string) place {
	if len(path) < 2 {
		return placeField
	}
	switch path[1] {
	case "path":
		return placeRequest
	case "when", "json", "body", "for_each", "ok_if", "query", "headers", "form", "sign_in_with":
		return placeCode
	case "after":
		if path[len(path)-1] != "code" {
			return placeCode
		}
	case "multipart":
		if last := path[len(path)-1]; last == "value" || last == "filename" {
			return placeCode
		}
	case "paginate":
		if slices.Contains([]string{"items", "next", "size", "limit", "stop_if"}, path[len(path)-1]) {
			return placeCode
		}
	}
	return placeFixed
}

// schemaPlace follows path through a JSON Schema.
func schemaPlace(path []string) place {
	for len(path) > 0 {
		word := path[0]
		path = path[1:]
		switch word {
		case "properties", "$defs", "patternProperties":
			if len(path) == 0 {
				return placeField
			}
			path = path[1:] // the field's name
		case "anyOf", "oneOf", "allOf":
			if len(path) == 0 {
				return placeField
			}
			path = path[1:]
		case "items", "additionalProperties", "not":
		case contract.WordTitle, "description", contract.WordHelp, contract.WordOptions:
			return placeText
		case "default", "examples":
			return placeSample
		case "type", "format", "required", contract.WordKind, contract.WordField, contract.WordWithin, contract.WordQuery:
			return placeField
		default:
			return placeFixed
		}
	}
	return placeField
}

// taskPlace is what the value at path in a task is.
func taskPlace(path []string) place {
	if len(path) == 0 {
		return placeField
	}
	last := path[len(path)-1]
	switch path[0] {
	case "name", "description":
		return placeText
	case "messages":
		switch {
		case len(path) == 3 && last == "name":
			return placeText
		case len(path) == 5 && path[2] == "texts":
			return placeFilled
		}
		return placeField
	case "inputs", "tables":
		if last == "label" || last == "help" {
			return placeText
		}
	case "when":
		return whenPlace(path[1:])
	case "result":
		if last == "name" {
			return placeText
		}
	}
	if slices.Contains(path, "always") || slices.Contains(path, "value") && len(path) > 1 && !slices.Contains(path, "from") && !slices.Contains(path, "result") {
		return placeFixed
	}
	if len(path) > 1 && path[len(path)-2] == "message" {
		return placeField // the details the parts of a message fill in
	}
	switch last {
	case "default", "name":
		return placeFixed
	case "text":
		return placeFilled
	case "formula":
		return placeFormula
	}
	return placeField
}

// whenPlace is what the value at path in the starts a task suggests is.
func whenPlace(path []string) place {
	if len(path) < 2 {
		return placeField
	}
	last := path[len(path)-1]
	switch path[1] {
	case "name", "description":
		return placeText
	case "if", "input", "systems", "then":
		return placeCode
	case "asks":
		switch last {
		case "label", "help":
			return placeText
		case "default":
			return placeFixed
		}
	}
	return placeField
}

// filePlace is what the value at path in an action's file is.
func filePlace(path []string) place {
	switch {
	case len(path) >= 2 && path[0] == "actions":
		return actionPlace(path[2:])
	case len(path) >= 3 && path[0] == "tests" && path[2] == "responses" && path[len(path)-1] == "path":
		return placeRequest
	case len(path) >= 2 && path[0] == "tests":
		return placeFixed
	}
	return placeField
}

// found is a detail and where in the file it stands.
type found struct {
	Detail
	path  []string
	place place
	// field says it stands in the name of the field.
	field bool
}

// seen is a fixed value a person looks at before the file leaves.
type seen struct {
	path []string
	text string
}

// scan looks at every name and every value in the file.
func (f *Finder) scan(tree *node, placeOf func(path []string) place) (out []found, fixed []seen) {
	tree.walk(nil, func(path []string, n *node) {
		for _, k := range n.keys {
			for _, d := range f.find(k, asPath) {
				out = append(out, found{Detail: d, path: append(slices.Clone(path), k), field: true})
			}
		}
		if n.kind != '"' && n.kind != '0' {
			return
		}
		p := placeOf(path)
		add := func(s string, how as) {
			for _, d := range f.find(s, how) {
				out = append(out, found{Detail: d, path: path, place: p})
			}
			if p == placeSample {
				return
			}
			look := (how == asValue || how == asNumber) && f.worthALook(s)
			switch p {
			case placeCode, placeRequest:
				look = look || how == asPath && f.unknown(s) || how == asWords // a comment
			case placeField:
				look = placeOfName(path) && f.unknown(s)
			}
			if look {
				fixed = append(fixed, seen{path, s})
			}
		}
		if n.kind == '0' {
			add(n.text, asNumber)
			return
		}
		switch p {
		case placeText:
			add(n.text, asWords)
		case placeField:
			add(n.text, asPath)
		case placeCode, placeRequest:
			f.code(n.text, p == placeRequest, add)
		case placeFormula:
			add(n.text, asCode)
			formula, err := values.ParseFormula(n.text)
			if err != nil {
				add(n.text, asValue)
				return
			}
			for _, s := range formula.Texts {
				add(s, asValue)
			}
		case placeFilled:
			parts, err := values.ParseTextUpTo(n.text, contract.MaxMessageHTML)
			if err != nil {
				add(n.text, asValue)
			}
			for _, part := range parts {
				if part.Path != nil {
					add(strings.Join(part.Path, "."), asPath)
				} else {
					add(part.Words, asValue)
				}
			}
			add(n.text, asCode) // a detail with a value inside it
		default:
			if filePath := len(path) > 0 && path[len(path)-1] == "path"; filePath {
				add(n.text, asPath)
				return
			}
			add(n.text, asValue)
		}
	})
	return out, fixed
}

// code looks at an expression: as it is written, for names, and at each fixed value and comment.
func (f *Finder) code(expr string, path bool, add func(string, as)) {
	if path && strings.HasPrefix(expr, "/") {
		add(expr, asPath) // the path of a test's answer
		return
	}
	add(expr, asCode)
	list, err := connector.FixedValues(expr)
	if err != nil {
		add(expr, asValue) // it isn't an expression, so nothing says what its parts are
		return
	}
	for _, v := range list {
		switch {
		case v.Number:
			add(v.Text, asNumber)
		case v.Field || path:
			add(v.Text, asPath)
		default:
			add(v.Text, asValue)
		}
	}
	for _, c := range comments(expr) {
		add(c, asWords)
	}
}

// comments are the comments of an expression: from // outside a text to the end of the line.
func comments(expr string) []string {
	var out []string
	for i := 0; i < len(expr); {
		switch {
		case strings.HasPrefix(expr[i:], "//"):
			line, _, _ := strings.Cut(expr[i:], "\n")
			out = append(out, line)
			i += len(line)
		case expr[i] == '"' || expr[i] == '\'':
			end := expr[i : i+1]
			if long := strings.Repeat(end, 3); strings.HasPrefix(expr[i:], long) {
				end = long
			}
			raw := i > 0 && (expr[i-1] == 'r' || expr[i-1] == 'R')
			for i += len(end); i < len(expr) && !strings.HasPrefix(expr[i:], end); i++ {
				if expr[i] == '\\' && !raw {
					i++
				}
			}
			i += len(end)
		default:
			i++
		}
	}
	return out
}

// worthALook says a person should see the fixed value: a word the integration itself uses, a short
// number and punctuation say nothing about anybody.
func (f *Finder) worthALook(s string) bool {
	parts := wordRE.FindAllString(s, -1)
	switch {
	case len(parts) == 0:
		return false
	case len(parts) == 1 && len(s) < 5 && strings.Trim(s, "0123456789") == "":
		return false
	case len(parts) == 1:
		return !f.words[strings.ToLower(parts[0])]
	}
	return true
}

// unknown says a name or a path has a word in it that the integration itself does not use, such as
// a field somebody added to their system.
func (f *Finder) unknown(s string) bool {
	return slices.ContainsFunc(wordRE.FindAllString(s, -1), func(w string) bool {
		return utf8.RuneCountInString(w) > 2 && !f.words[strings.ToLower(w)]
	})
}

// placeOfName says the value at path in a task names a field of a system.
func placeOfName(path []string) bool {
	if len(path) == 0 || path[0] != "steps" && path[0] != "tables" && path[0] != "result" {
		return false
	}
	return slices.Contains([]string{"field", "item", "by", "list", "value"}, path[len(path)-1])
}

// label names the place of a text for a person.
func label(path []string) i18n.Msg {
	last := path[len(path)-1]
	name := func(after string) string {
		out := ""
		for i, p := range path[:len(path)-1] {
			if p == after {
				out = path[i+1]
			}
		}
		return out
	}
	number := func(after string) i18n.Msg {
		n, _ := strconv.Atoi(name(after))
		return i18n.V(strconv.Itoa(n + 1))
	}
	switch path[0] {
	case "title":
		return i18n.F("Title")
	case "name":
		return i18n.F("Name")
	case "description":
		return i18n.F("Description")
	case "undo_note":
		return i18n.F("How to undo it")
	case "says":
		return i18n.F("The change in a sentence")
	case "inputs":
		return i18n.F("Question %s", number("inputs"))
	case "tables":
		if slices.Contains(path, "columns") {
			return i18n.F("A column of table %s", number("tables"))
		}
		return i18n.F("Name of table %s", number("tables"))
	case "result":
		return i18n.F("A column of the result")
	case "input_schema", "output_schema":
		field := i18n.V(name("properties"))
		switch {
		case slices.Contains(path, contract.WordOptions):
			return i18n.F("Choice %s of %s", i18n.V(last), field)
		case last == contract.WordTitle:
			return i18n.F("Title of %s", field)
		}
		return i18n.F("What %s is", field)
	}
	return i18n.V(strings.Join(path, "."))
}

// longest is the most characters of the text at path, and the most words, 0 for any number.
func longest(path []string) (chars, words int) {
	last := path[len(path)-1]
	switch {
	case path[0] == "title" || path[0] == "name":
		return maxTitle, 0
	case path[0] == "inputs", path[0] == "tables", path[0] == "result", slices.Contains(path, contract.WordOptions):
		return maxOption, 0
	case path[0] == "input_schema" && last == contract.WordTitle:
		return maxInputTitle, maxInputWords
	}
	return maxText, 0
}
