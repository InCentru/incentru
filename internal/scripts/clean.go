// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/masking"
)

type Source struct {
	Reviewed     string
	Name         string
	Raw          []byte
	Hide         map[string]string
	Show         []string
	Choose       map[string]string
	KeepOriginal bool
}

type Reader struct {
	NoValues    bool
	Signs       map[string][]marketplace.IndexScriptSign
	Connections []local.Connection
	Scanner     *copies.Scanner
}

type Script struct {
	ID, Name, Language, Text string
	Time                     time.Time
	Off                      []int
	Marks                    []Mark
	Systems                  []System
	Reads                    string
	Original                 []byte `json:",omitempty"`
	Ask                      bool
}

type Mark struct {
	Token, Kind  string
	Value        string `json:",omitempty"`
	Sure, SignIn bool
	Lines        []int
}

// Preview holds the local, short-lived suggestions separately from what can be kept.
type Preview struct {
	Script
	Settings map[string]map[string]string
}

type hit struct {
	span
	kind         string
	sure, signin bool
}
type search struct {
	Reader
	text   string
	hits   []hit
	lines  []int
	vars   map[string][]span
	public map[string]bool
}

func (s *search) mark(a, b int, k string, sure, signin bool) {
	if a < b && len(s.hits) <= MaxBytes*2 {
		s.hits = append(s.hits, hit{span{a, b}, k, sure, signin || k == "password" || k == "key"})
	}
}

func (s *search) line(i int) int { n, _ := slices.BinarySearch(s.lines, i); return n + 1 }

// Clean builds an in-memory preview. It neither runs the script nor saves it.
func (r Reader) Clean(src Source) (Preview, error) {
	text, err := Read(src.Raw)
	if err != nil {
		return Preview{}, err
	}
	name := filepath.Base(strings.ReplaceAll(src.Name, "\\", "/"))
	if name == "." || name == "/" || len(name) > 200 || strings.ContainsAny(name, "\r\n") {
		name = "script"
	}
	p := Preview{Script: Script{Name: name, Language: Language(name, text)}, Settings: map[string]map[string]string{}}
	p.Ask = r.NoValues
	s := search{Reader: r, text: text, vars: map[string][]span{}, public: map[string]bool{}}
	for i, c := range text {
		if c == '\n' {
			s.lines = append(s.lines, i)
		}
	}
	regions, off := regions(text, p.Language)
	p.Off = off
	for _, signs := range r.Signs {
		for _, sign := range signs {
			for _, address := range sign.Addresses {
				s.public[strings.ToLower(address)] = true
			}
		}
	}
	s.assignments()
	s.systems(&p, src.Choose)
	s.find(regions)
	if err := s.replace(&p, src); err != nil {
		return Preview{}, err
	}
	if src.Reviewed != "" && src.Reviewed != p.Text {
		return Preview{}, bad("The copy changed. Check it again before handing it over.")
	}
	if src.KeepOriginal {
		p.Original = slices.Clone(src.Raw)
	}
	return p, nil
}

// Only offer a list when the first use looks like an input file.
var writesFile = regexp.MustCompile(`(?i)\b(?:export-\w+|out-file|set-content|add-content|write\w*|to_csv)\b|>\s*['"]?$`)

func (s *search) readsFile(start int) bool {
	line := strings.LastIndexByte(s.text[:start], '\n') + 1
	return !writesFile.MatchString(s.text[line:start])
}

var kinds = regexp.MustCompile(`^(password|key|server|folder|file|login|person|mail|number)$`)

func (s *search) replace(p *Preview, src Source) error {
	// A value used to sign in stays a sign-in wherever it occurs, even
	// when it is also a person's address or part of a longer path.
	hidden := map[string]hit{}
	for _, h := range s.hits {
		v := s.text[h.start:h.end]
		if h.signin {
			if prev, ok := hidden[v]; !ok || h.sure && !prev.sure {
				hidden[v] = h
			}
		}
	}
	for v, k := range src.Hide {
		if v == "" || !strings.Contains(s.text, v) {
			continue
		}
		if !kinds.MatchString(k) {
			k = "key"
		}
		hidden[v] = hit{kind: k, sure: true, signin: (hidden[v].signin && hidden[v].sure) || k == "key" || k == "password"}
	}
	show := map[string]bool{}
	for _, v := range src.Show {
		show[v] = true
		delete(hidden, v)
	}
	if len(hidden) > 4096 || len(s.hits) > MaxBytes*2 {
		return bad("There are too many values to check. Try a shorter script.")
	}
	for v, h := range hidden {
		for pos := 0; pos < len(s.text); {
			n := strings.Index(s.text[pos:], v)
			if n < 0 {
				break
			}
			pos += n
			s.mark(pos, pos+len(v), h.kind, h.sure, h.signin)
			pos += len(v)
		}
	}
	if len(s.hits) > MaxBytes*2 {
		return bad("There are too many values to check. Try a shorter script.")
	}
	slices.SortStableFunc(s.hits, func(a, b hit) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return b.end - a.end
	})
	var spans []hit
	for _, h := range s.hits {
		v := s.text[h.start:h.end]
		if show[v] {
			continue
		}
		if k := src.Hide[v]; kinds.MatchString(k) {
			h.kind = k
			h.signin = hidden[v].signin
		}
		if n := len(spans); n > 0 && spans[n-1].end > h.start {
			prev := &spans[n-1]
			if h.signin && (!prev.signin || h.sure && !prev.sure) {
				prev.kind, prev.sure, prev.signin = h.kind, h.sure, true
			}
			prev.end = max(prev.end, h.end)
		} else {
			spans = append(spans, h)
		}
	}
	var out, visible strings.Builder
	last := 0
	counts := map[string]int{}
	ids := map[string]int{}
	reserved := map[string]bool{}
	for _, token := range masking.Tokens(s.text) {
		reserved[token] = true
	}
	for _, h := range spans {
		v := s.text[h.start:h.end]
		out.WriteString(s.text[last:h.start])
		visible.WriteString(s.text[last:h.start])
		visible.WriteByte(0)
		last = h.end
		i, ok := ids[v]
		if !ok {
			i = len(p.Marks)
			ids[v] = i
			var token string
			for {
				counts[h.kind]++
				token = fmt.Sprintf("[%s %d]", h.kind, counts[h.kind])
				if !reserved[token] {
					break
				}
			}
			p.Marks = append(p.Marks, Mark{Kind: h.kind, Token: token, Value: v, Sure: h.sure, SignIn: h.signin})
			if h.kind == "file" && p.Reads == "" && !h.signin && s.readsFile(h.start) {
				p.Reads = token
			}
		}
		m := &p.Marks[i]
		m.SignIn = m.SignIn || h.signin
		for l, end := s.line(h.start), s.line(h.end-1); l <= end; l++ {
			if len(m.Lines) == 0 || m.Lines[len(m.Lines)-1] != l {
				m.Lines = append(m.Lines, l)
			}
		}
		out.WriteString(m.Token)
		out.WriteString(strings.Repeat("\n", strings.Count(v, "\n")))
	}
	out.WriteString(s.text[last:])
	p.Text = out.String()
	// Check the final copy independently, including overlaps and repeated secrets.
	visible.WriteString(s.text[last:])
	plain := visible.String()
	for v := range hidden {
		if strings.Contains(p.Name, v) {
			p.Name = "script"
		}
		if strings.Contains(plain, v) {
			return bad("A hidden value is still in the copy. Hide the whole line and try again.")
		}
	}
	for v := range ids {
		if strings.Contains(p.Name, v) {
			p.Name = "script"
		}
	}
	s.Scanner.Places(p.Name, func(_, _ int, _ string) { p.Name = "script" })
	if masking.SecretValue(p.Name) || mailInName.MatchString(p.Name) {
		p.Name = "script"
	}
	return nil
}

var mailInName = regexp.MustCompile(`[@\[\]]`)
