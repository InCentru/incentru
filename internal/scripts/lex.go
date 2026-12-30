// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"regexp"
	"strings"
)

type span struct{ start, end int }

var disabled = regexp.MustCompile(`(?i)(?:[\w$]+\s*=|\w+\s*\(|\w+-\w+\s+|^(?:if|for|select|update|delete|import|set|echo|print)\b|^\w+ +-\w)`)

// regions is only a hint for finding people's names and disabled lines.
// Sign-ins are searched independently, even in comments and broken strings.
func regions(text, lang string) ([]span, []int) {
	comments := map[string][]string{"Python": {"#"}, "Bash": {"#"}, "PowerShell": {"#", "<#"}, "SQL": {"--", "/*"}, "JavaScript": {"//", "/*"}, "Batch": {"rem ", "::"}}[lang]
	if comments == nil {
		comments = []string{"#", "//", "--", "/*"}
	}
	var ranges []span
	var off []int
	line := 1
	for i := 0; i < len(text); {
		if text[i] == '\n' {
			line++
			i++
			continue
		}
		end := ""
		start := i
		comment := false
		for _, c := range comments {
			if len(text)-i >= len(c) && strings.EqualFold(text[i:i+len(c)], c) {
				comment = true
				end = "\n"
				if c == "/*" {
					end = "*/"
				} else if c == "<#" {
					end = "#>"
				}
				i += len(c)
				break
			}
		}
		if !comment {
			if text[i] == '@' && lang == "PowerShell" && i+1 < len(text) && strings.ContainsRune("'\"", rune(text[i+1])) {
				i++
				end = text[i:i+1] + "@"
				i++
			} else if text[i] == '\'' || text[i] == '"' || (text[i] == 96 && lang != "PowerShell") {
				end = text[i : i+1]
				if strings.HasPrefix(text[i:], strings.Repeat(end, 3)) {
					end = strings.Repeat(end, 3)
				}
				i += len(end)
			} else {
				i++
				continue
			}
		}
		body := i
		for i < len(text) && !strings.HasPrefix(text[i:], end) {
			if !comment && (text[i] == '\\' || (lang == "PowerShell" && text[i] == 96)) && i+1 < len(text) {
				i++
			}
			i++
		}
		if comment {
			for n, part := range strings.Split(text[body:i], "\n") {
				if disabled.MatchString(strings.TrimSpace(part)) {
					off = append(off, line+n)
				}
			}
		}
		if i < len(text) {
			i += len(end)
		}
		ranges = append(ranges, span{start, i})
		line += strings.Count(text[start:i], "\n")
	}
	return ranges, off
}
