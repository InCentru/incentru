// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package i18n translates the text the Client shows. English is the source language: its text
// is the key, so English needs no catalog. Each other language has a catalog, <lang>.json, that
// maps an English text to its translation. A text with a number may have one translation per
// plural form, as {"one": "...", "few": "...", "other": "..."}, keyed by the English "other" form.
//
// Go code keys texts by their fmt format ("%d systems are set up"); the page keys them by text
// with {name} placeholders ("{n} systems are set up"). Both share the same catalog file.
package i18n

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
)

// English is the source language.
const English = "en"

//go:embed *.json
var files embed.FS

// Supported are the languages the Client speaks, English first.
func Supported() []string { return []string{English, "ro"} }

// IsSupported reports whether lang is one of Supported.
func IsSupported(lang string) bool {
	for _, l := range Supported() {
		if l == lang {
			return true
		}
	}
	return false
}

// entry is one text's translation: a plain text, or one per plural form.
type entry struct {
	text  string
	forms map[string]string
}

func (e *entry) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &e.text)
	}
	return json.Unmarshal(b, &e.forms)
}

var (
	once     sync.Once
	catalogs map[string]map[string]entry
)

func load() {
	catalogs = map[string]map[string]entry{}
	for _, l := range Supported() {
		if l == English {
			continue
		}
		raw, err := files.ReadFile(l + ".json")
		if err != nil {
			continue
		}
		c := map[string]entry{}
		if err := json.Unmarshal(raw, &c); err == nil {
			catalogs[l] = c
		}
	}
}

func lookup(lang, key string) (entry, bool) {
	once.Do(load)
	e, ok := catalogs[lang][key]
	return e, ok
}

// Catalog returns lang's catalog file as it is, for the page; false for English or a language
// that is not supported.
func Catalog(lang string) ([]byte, bool) {
	if lang == English || !IsSupported(lang) {
		return nil, false
	}
	b, err := files.ReadFile(lang + ".json")
	return b, err == nil
}

// T translates format into lang and fills in args as fmt.Sprintf does. A text without a
// translation stays in English.
func T(lang, format string, args ...any) string {
	if e, ok := lookup(lang, format); ok {
		switch {
		case e.text != "":
			format = e.text
		case e.forms["other"] != "":
			format = e.forms["other"]
		}
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// N translates a text about n things: one is the English text for one thing, other for any
// other number. The text is formatted with args; pass n among them to show it.
func N(lang string, n int, one, other string, args ...any) string {
	format := other
	if n == 1 {
		format = one
	}
	if e, ok := lookup(lang, other); ok {
		switch {
		case e.forms != nil:
			if f := e.forms[Form(lang, n)]; f != "" {
				format = f
			} else if f := e.forms["other"]; f != "" {
				format = f
			}
		case e.text != "":
			format = e.text
		}
	}
	return fmt.Sprintf(format, args...)
}

// Form is the plural form a number takes in lang: "one", "few" or "other".
func Form(lang string, n int) string {
	if n < 0 {
		n = -n
	}
	switch lang {
	case "ro":
		switch {
		case n == 1:
			return "one"
		case n == 0 || (n%100 >= 1 && n%100 <= 19):
			return "few"
		}
		return "other"
	}
	if n == 1 {
		return "one"
	}
	return "other"
}

type langKey struct{}

// WithLang returns ctx carrying lang.
func WithLang(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, langKey{}, lang)
}

// From is the language ctx carries; English when it carries none.
func From(ctx context.Context) string {
	if ctx != nil {
		if l, ok := ctx.Value(langKey{}).(string); ok && l != "" {
			return l
		}
	}
	return English
}

// Tc is T in the language ctx carries.
func Tc(ctx context.Context, format string, args ...any) string {
	return T(From(ctx), format, args...)
}

// Nc is N in the language ctx carries.
func Nc(ctx context.Context, n int, one, other string, args ...any) string {
	return N(From(ctx), n, one, other, args...)
}

// Pick returns the first supported language in an Accept-Language header, or "".
func Pick(header string) string {
	for _, part := range strings.Split(header, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		base, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if IsSupported(base) {
			return base
		}
	}
	return ""
}

// System is the language this computer's user chose, from LC_ALL, LC_MESSAGES or LANG, when the
// Client speaks it; English otherwise.
func System() string {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		s := os.Getenv(v)
		if s == "" {
			continue
		}
		base, _, _ := strings.Cut(strings.ToLower(s), "_")
		base, _, _ = strings.Cut(base, ".")
		if IsSupported(base) {
			return base
		}
		return English
	}
	return English
}
