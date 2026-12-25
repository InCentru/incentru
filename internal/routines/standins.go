// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/index"
)

var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// StandIns replaces people's details in v with stand-ins, such as "[person 1]": the names,
// email addresses and logins of the people the index knows, and every email address. The same
// person gets the same stand-in everywhere in v. The words own gives, which may be nil, become
// "[name 1]" and so on. Everything else stays as it is.
func StandIns(st *index.Store, own func() []copies.Word) func(v any) any {
	return func(v any) any {
		people := map[string]int{}
		var words []string
		for _, w := range copies.KnownPeople(st) {
			people[strings.ToLower(w.Text)] = w.Person
			words = append(words, w.Text)
		}
		// Longer words first (KnownPeople's order), so a full name goes before a part of it.
		var parts []string
		for _, w := range words {
			parts = append(parts, regexp.QuoteMeta(w))
		}
		var known *regexp.Regexp
		if len(parts) > 0 {
			var err error
			if known, err = regexp.Compile(`(?i)\b(?:` + strings.Join(parts, "|") + `)\b`); err != nil {
				// Too many people to match at once: hide every text rather than show a name.
				return hideAll(v)
			}
		}
		var mine *copies.OwnMatcher
		if own != nil {
			mine = copies.NewOwnMatcher(own())
		}
		// An own word inside a person's full name is left to that person's stand-in.
		var full func(string) [][]int
		if known != nil {
			full = func(s string) [][]int { return known.FindAllStringIndex(s, -1) }
		}
		names := map[int]int{}
		given := map[int]int{}
		emails := map[string]int{}
		standIn := func(person int) string {
			if _, ok := given[person]; !ok {
				given[person] = len(given) + 1
			}
			return fmt.Sprintf("[person %d]", given[person])
		}
		replace := func(s string) string {
			s = mine.Replace(s, full, func(w copies.Word) string {
				if _, ok := names[w.Person]; !ok {
					names[w.Person] = len(names) + 1
				}
				return fmt.Sprintf("[name %d]", names[w.Person])
			})
			if known != nil {
				s = known.ReplaceAllStringFunc(s, func(m string) string { return standIn(people[strings.ToLower(m)]) })
			}
			return emailPattern.ReplaceAllStringFunc(s, func(m string) string {
				if _, ok := emails[strings.ToLower(m)]; !ok {
					emails[strings.ToLower(m)] = -1 - len(emails)
				}
				return standIn(emails[strings.ToLower(m)])
			})
		}
		var walk func(any) any
		walk = func(x any) any {
			switch t := x.(type) {
			case string:
				return replace(t)
			case []any:
				out := make([]any, len(t))
				for i, e := range t {
					out[i] = walk(e)
				}
				return out
			case map[string]any:
				out := make(map[string]any, len(t))
				for k, e := range t {
					out[k] = walk(e)
				}
				return out
			}
			return x
		}
		return walk(v)
	}
}

// hideAll replaces every text in v with a stand-in.
func hideAll(v any) any {
	switch t := v.(type) {
	case string:
		if t == "" {
			return t
		}
		return "[hidden]"
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = hideAll(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = hideAll(e)
		}
		return out
	}
	return v
}
