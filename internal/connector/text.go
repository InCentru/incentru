// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"errors"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// htmlText turns an HTML page body into plain text: scripts and styles are dropped,
// paragraphs, headings and tables become blank-line separated blocks, list items
// start with "- ", runs of spaces become one space and text in <pre> keeps its lines.
func htmlText(src string) string {
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return strings.TrimSpace(src)
	}
	w := &textWriter{}
	w.node(root, 0, false)
	return strings.TrimSpace(w.b.String())
}

type textWriter struct {
	b      strings.Builder
	breaks int    // line breaks owed before the next text, at most 2
	space  bool   // a space owed before the next text
	prefix string // a list marker owed before the next text
}

// brk owes n line breaks (1: new line, 2: blank line) before the next text.
func (w *textWriter) brk(n int) {
	if w.prefix != "" {
		return
	}
	w.breaks = max(w.breaks, n)
}

func (w *textWriter) word(s string) {
	if w.b.Len() > 0 && w.breaks > 0 {
		w.b.WriteString(strings.Repeat("\n", w.breaks))
	} else if w.b.Len() > 0 && w.space && w.prefix == "" {
		w.b.WriteByte(' ')
	}
	w.breaks, w.space = 0, false
	w.b.WriteString(w.prefix)
	w.prefix = ""
	w.b.WriteString(s)
}

func (w *textWriter) text(s string, pre bool) {
	if pre {
		for i, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			if i > 0 {
				w.breaks = min(w.breaks+1, 2)
			}
			if line = strings.TrimRightFunc(line, unicode.IsSpace); line != "" {
				w.word(line)
			}
		}
		return
	}
	if s != "" && unicode.IsSpace(rune(s[0])) {
		w.space = true
	}
	words := strings.Fields(s)
	for i, f := range words {
		if i > 0 {
			w.space = true
		}
		w.word(f)
	}
	if len(words) > 0 && unicode.IsSpace([]rune(s)[len([]rune(s))-1]) {
		w.space = true
	}
}

// blocks maps an element to the line breaks around it: 2 for a paragraph, 1 for a line.
var blocks = map[atom.Atom]int{
	atom.P: 2, atom.H1: 2, atom.H2: 2, atom.H3: 2, atom.H4: 2, atom.H5: 2, atom.H6: 2,
	atom.Pre: 2, atom.Blockquote: 2, atom.Table: 2, atom.Ul: 2, atom.Ol: 2, atom.Dl: 2, atom.Hr: 2,
	atom.Div: 1, atom.Section: 1, atom.Article: 1, atom.Header: 1, atom.Footer: 1, atom.Aside: 1,
	atom.Nav: 1, atom.Main: 1, atom.Figure: 1, atom.Figcaption: 1, atom.Tr: 1, atom.Li: 1,
	atom.Dt: 1, atom.Dd: 1, atom.Caption: 1, atom.Details: 1, atom.Summary: 1,
}

func (w *textWriter) node(n *html.Node, lists int, pre bool) {
	switch n.Type {
	case html.TextNode:
		w.text(n.Data, pre)
		return
	case html.ElementNode:
		switch n.DataAtom {
		case atom.Script, atom.Style, atom.Head, atom.Noscript, atom.Template, atom.Svg:
			return
		case atom.Br:
			w.breaks = min(w.breaks+1, 2)
			return
		case atom.Ul, atom.Ol:
			lists++
		case atom.Pre:
			pre = true
		case atom.Td, atom.Th:
			for s := n.PrevSibling; s != nil; s = s.PrevSibling {
				if s.Type == html.ElementNode && (s.DataAtom == atom.Td || s.DataAtom == atom.Th) {
					w.space = true
					w.word("|")
					w.space = true
					break
				}
			}
		}
	}
	gap := 0
	if n.Type == html.ElementNode {
		gap = blocks[n.DataAtom]
		if lists > 1 && (n.DataAtom == atom.Ul || n.DataAtom == atom.Ol) {
			gap = 1 // a nested list continues its item
		}
	}
	if gap > 0 {
		w.brk(gap)
	}
	if n.Type == html.ElementNode && n.DataAtom == atom.Li {
		w.prefix = strings.Repeat("  ", max(lists-1, 0)) + "- "
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c, lists, pre)
	}
	if gap > 0 {
		w.prefix = ""
		w.brk(gap)
	}
}

// textPart cuts text into parts of at most size characters and returns part number
// part (from 1): its text and whether more parts follow. Each cut falls on the last
// blank line, else the last line end, else the last space of the part; a part with
// none of them is cut at size. A part past the end has no text.
func textPart(text string, part, size int) (string, bool, error) {
	if part < 1 || size < 1 {
		return "", false, errors.New("textPart: the part and the size are at least 1")
	}
	rs := []rune(strings.TrimSpace(text))
	start := 0
	for n := 1; ; n++ {
		for start < len(rs) && unicode.IsSpace(rs[start]) {
			start++
		}
		if start >= len(rs) {
			return "", false, nil
		}
		end := len(rs)
		if end-start > size {
			end = cutAt(rs[start:start+size]) + start
		}
		if n == part {
			rest := strings.TrimSpace(string(rs[end:]))
			return strings.TrimSpace(string(rs[start:end])), rest != "", nil
		}
		start = end
	}
}

// cutAt returns where to end a window: after its last blank line, line end or space.
func cutAt(win []rune) int {
	s := string(win)
	for _, sep := range []string{"\n\n", "\n", " "} {
		if i := strings.LastIndex(s, sep); i > 0 {
			return len([]rune(s[:i])) + len(sep)
		}
	}
	return len(win)
}
