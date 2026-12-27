// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package site

import (
	"html/template"
	"regexp"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/releases"
	"github.com/InCentru/incentru/internal/update"
)

// languageRE matches how a changelog names the incentru a release needs, across line breaks.
var languageRE = regexp.MustCompile(`an\s+incentru\s+release\s+that\s+reads\s+declarative\s+language\s+(\d+)`)

// sayNeeded names the version of incentru where a changelog names a version of the declarative
// language.
func sayNeeded(changelog string, runs releases.Table) string {
	return languageRE.ReplaceAllStringFunc(changelog, func(s string) string {
		n, err := strconv.Atoi(languageRE.FindStringSubmatch(s)[1])
		if err != nil {
			return s
		}
		if v, ok := runs.Reads(n); ok {
			return "incentru " + v + " or newer"
		}
		return "the next version of incentru"
	})
}

// since is the parts of a changelog about the versions newer than version: the sections whose
// heading starts with such a version.
func since(changelog, version string) string {
	var out []string
	keep := false
	for _, line := range strings.Split(changelog, "\n") {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			words := strings.Fields(h)
			keep = len(words) > 0 && update.Newer(strings.Trim(words[0], "[]"), version)
		}
		if keep {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// Markdown renders the small part of Markdown a changelog uses: headings, paragraphs, lists
// whose items start with "- " or "* ", inline code, and links to https addresses. Everything
// else is shown as text. A first heading "Changelog" is left out, since the page has its own,
// and headings start at h3, below the page's sections.
func Markdown(src string) template.HTML {
	var b strings.Builder
	var para, item []string
	inList := false
	flush := func() {
		if len(para) > 0 {
			b.WriteString("<p>" + inline(strings.Join(para, " ")) + "</p>\n")
			para = nil
		}
	}
	closeItem := func() {
		if len(item) > 0 {
			b.WriteString("<li>" + inline(strings.Join(item, " ")) + "</li>\n")
			item = nil
		}
	}
	closeList := func() {
		closeItem()
		if inList {
			b.WriteString("</ul>\n")
			inList = false
		}
	}
	first := true
	for _, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			flush()
			closeList()
		case strings.HasPrefix(t, "#"):
			flush()
			closeList()
			n := len(t) - len(strings.TrimLeft(t, "#"))
			text := strings.TrimSpace(t[n:])
			if n > 6 || (n < len(t) && t[n] != ' ') {
				para = append(para, t)
				break
			}
			if first && n == 1 && strings.EqualFold(text, "changelog") {
				break
			}
			level := min(n+2, 6)
			b.WriteString("<h" + string(rune('0'+level)) + ">" + inline(text) + "</h" + string(rune('0'+level)) + ">\n")
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
			flush()
			if !inList {
				b.WriteString("<ul>\n")
				inList = true
			}
			closeItem()
			item = []string{strings.TrimSpace(t[2:])}
		default:
			if inList && strings.HasPrefix(line, " ") {
				// An indented line continues the list item.
				item = append(item, t)
				break
			}
			closeList()
			para = append(para, t)
		}
		if t != "" {
			first = false
		}
	}
	flush()
	closeList()
	return template.HTML(b.String())
}

// inline renders `code` and [text](https://…) links in s, and escapes everything else.
func inline(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		switch s[0] {
		case '`':
			if end := strings.IndexByte(s[1:], '`'); end >= 0 {
				b.WriteString("<code>" + template.HTMLEscapeString(s[1:1+end]) + "</code>")
				s = s[end+2:]
				continue
			}
		case '[':
			if mid := strings.Index(s, "]("); mid > 0 {
				if end := strings.IndexByte(s[mid+2:], ')'); end >= 0 {
					text, href := s[1:mid], s[mid+2:mid+2+end]
					if strings.HasPrefix(href, "https://") && !strings.ContainsAny(href, " \"'<>`") {
						b.WriteString(`<a href="` + template.HTMLEscapeString(href) + `" rel="nofollow noopener">` +
							template.HTMLEscapeString(text) + "</a>")
						s = s[mid+2+end+1:]
						continue
					}
				}
			}
		}
		n := strings.IndexAny(s[1:], "`[")
		if n < 0 {
			n = len(s) - 1
		}
		b.WriteString(template.HTMLEscapeString(s[:n+1]))
		s = s[n+1:]
	}
	return b.String()
}
