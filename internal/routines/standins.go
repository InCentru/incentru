// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/InCentru/incentru/internal/index"
)

var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// StandIns replaces people's details in v with stand-ins, such as "[person 1]": the names,
// email addresses and logins of the people the index knows, and every email address. The same
// person gets the same stand-in everywhere in v. Everything else stays as it is.
func StandIns(st *index.Store) func(v any) any {
	return func(v any) any {
		people := map[string]int{}
		var words []string
		n := 0
		if st != nil {
			for conn := range st.Stamps() {
				snap, err := st.Load(conn)
				if err != nil || snap == nil {
					continue
				}
				for _, a := range snap.Accounts {
					n++
					for _, w := range append([]string{a.Name, a.Login}, a.AllEmails()...) {
						if w = strings.TrimSpace(w); len(w) >= 3 {
							if _, ok := people[strings.ToLower(w)]; !ok {
								people[strings.ToLower(w)] = n
								words = append(words, w)
							}
						}
					}
				}
			}
		}
		// Longer words first, so a full name goes before a part of it.
		sort.Slice(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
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
		given := map[int]int{}
		emails := map[string]int{}
		standIn := func(person int) string {
			if _, ok := given[person]; !ok {
				given[person] = len(given) + 1
			}
			return fmt.Sprintf("[person %d]", given[person])
		}
		replace := func(s string) string {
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
