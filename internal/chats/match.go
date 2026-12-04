// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chats

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/reveal"
)

// Near is how far apart a call in a chat and the line incentru kept for it may be in time.
const Near = 2 * time.Minute

// Match statuses.
const (
	// Matched: the chats were found for certain.
	Matched = "matched"
	// None: no chat holds the session's calls.
	None = "none"
	// Ambiguous: more than one chat or session fits, so none is shown.
	Ambiguous = "ambiguous"
)

// Found is a chat that belongs to a session, with the session line each of its calls was kept as:
// Lines[i] is the line number of Chat.Calls[i], or 0 when that call is not one of the session's.
type Found struct {
	Chat  Chat
	Lines []int
	first int
	last  int
}

// encode encodes v the way incentru keeps a call's input: keys sorted, nothing escaped for HTML.
func encode(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

var cutRE = regexp.MustCompile(`\n\(cut: ([0-9]+) more bytes not kept\)$`)

// same reports whether a text the AI sent is the text incentru kept, which may have been cut.
func same(sent, kept string) bool {
	if sent == kept {
		return true
	}
	m := cutRE.FindStringSubmatchIndex(kept)
	if m == nil {
		return false
	}
	more, err := strconv.Atoi(kept[m[2]:m[3]])
	if err != nil {
		return false
	}
	head := kept[:m[0]]
	return strings.HasPrefix(sent, head) && len(sent)-len(head) == more
}

// sameTool reports whether a tool name in a chat is incentru's tool. AI tools that limit the
// length of tool names shorten a long one to its start and end around "...".
func sameTool(inChat, tool string) bool {
	if inChat == tool {
		return true
	}
	head, tail, ok := strings.Cut(inChat, "...")
	return ok && len(tool) >= len(head)+len(tail) && strings.HasPrefix(tool, head) && strings.HasSuffix(tool, tail)
}

// fits reports whether a call in a chat is the line incentru kept in session id.
func fits(c Call, l reveal.Line, id string) bool {
	if !sameTool(c.Tool, l.Tool) || c.Time.IsZero() {
		return false
	}
	if c.LinkSession != "" && (c.LinkSession != id || c.LinkN != l.N) {
		return false
	}
	if d := c.Time.Sub(l.Time); d > Near || d < -Near {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(c.Args))
	dec.UseNumber()
	var args map[string]any
	if dec.Decode(&args) != nil {
		return false
	}
	if args == nil {
		args = map[string]any{}
	}
	if l.Kind == reveal.KindShown {
		text, _ := args["text"].(string)
		return same(text, l.Output)
	}
	if l.Kind != reveal.KindCall {
		return false
	}
	if same(encode(args), l.Input) {
		return true
	}
	if in, ok := args["input"]; ok {
		return same(encode(in), l.Input)
	}
	return l.Input == ""
}

// align finds, in order, the session line each call of the chat was kept as. A call that fits no
// line may be left out only when it is certainly not one of the session's: it failed before
// reaching incentru, it links to another session, or it was made when the session was not
// running. It reports false when any other call fits nothing, or when no call fits.
func align(chat Chat, s reveal.Session) ([]int, bool) {
	out := make([]int, len(chat.Calls))
	next, found := 0, 0
	from, to := s.Started.Add(-Near), s.Last.Add(Near)
	for i, c := range chat.Calls {
		if c.LinkSession != "" && c.LinkSession != s.ID {
			continue
		}
		k := next
		for k < len(s.Lines) && !fits(c, s.Lines[k], s.ID) {
			k++
		}
		if k < len(s.Lines) {
			out[i], next = s.Lines[k].N, k+1
			found++
			continue
		}
		if c.LinkSession == s.ID {
			return nil, false
		}
		if c.IsError || c.Time.Before(from) || c.Time.After(to) {
			continue
		}
		return nil, false
	}
	return out, found > 0
}

// Find returns the chats that belong to the session called id, in order, and Matched; or None or
// Ambiguous and no chat. sessions are all the kept sessions, with their lines. A chat whose calls
// fit another session as well, or two chats that fit the same calls, make the answer Ambiguous:
// Find never picks one.
func Find(chats []Chat, sessions []reveal.Session, id string) ([]Found, string) {
	i := slices.IndexFunc(sessions, func(s reveal.Session) bool { return s.ID == id })
	if i < 0 {
		return nil, None
	}
	target := sessions[i]
	sort.Slice(target.Lines, func(a, b int) bool { return target.Lines[a].N < target.Lines[b].N })
	var found []Found
	for _, chat := range chats {
		lines, ok := align(chat, target)
		if !ok {
			continue
		}
		for _, other := range sessions {
			if other.ID == id {
				continue
			}
			sort.Slice(other.Lines, func(a, b int) bool { return other.Lines[a].N < other.Lines[b].N })
			if theirs, ok := align(chat, other); ok && shared(lines, theirs) {
				return nil, Ambiguous
			}
		}
		f := Found{Chat: chat, Lines: lines}
		for _, n := range lines {
			if n == 0 {
				continue
			}
			if f.first == 0 || n < f.first {
				f.first = n
			}
			f.last = max(f.last, n)
		}
		found = append(found, f)
	}
	if len(found) == 0 {
		return nil, None
	}
	sort.Slice(found, func(a, b int) bool { return found[a].first < found[b].first })
	for k := 1; k < len(found); k++ {
		if found[k].first <= found[k-1].last {
			return nil, Ambiguous
		}
	}
	return found, Matched
}

// shared reports whether a call of the chat fits a line in both alignments.
func shared(a, b []int) bool {
	for i := range a {
		if a[i] != 0 && b[i] != 0 {
			return true
		}
	}
	return false
}

// Item is one entry of a session shown as its chat.
type Item struct {
	Kind string
	Time time.Time
	// Text is the message as the AI tool has it, with placeholders, for KindUser and KindAssistant.
	Text string
	// Values maps the placeholders in Text that the session gave out to their real values.
	Values map[string]any
	// N is the session line a call was kept as; 0 for a call that is not the session's.
	N int
	// Name is the tool, for KindTool and for a call that is not the session's.
	Name string
	// Failed is set on a call that is not the session's and got an error.
	Failed bool
	// Outside is set on a line of the session that is in none of the chats, such as a call
	// made by a subagent.
	Outside bool
	// File indexes the chats, for the entries that come from one.
	File int
}

// Build lays the session out as its chats: the messages in order, each call at its session line,
// and the session's lines that no chat holds by time. A message's values are only those of the
// placeholders the session gave out by the time of that message.
func Build(found []Found, s reveal.Session) []Item {
	lines := map[int]reveal.Line{}
	for _, l := range s.Lines {
		lines[l.N] = l
	}
	inChat := map[int]bool{}
	var items []Item
	for f, fc := range found {
		last := 0
		for _, m := range fc.Chat.Messages {
			it := Item{Kind: m.Kind, Time: m.Time, File: f}
			switch m.Kind {
			case KindUser, KindAssistant:
				it.Text = m.Text
				it.Values = given(m.Text, s.Lines, last, m.Time)
			case KindTool:
				it.Name = m.Name
			case KindCall:
				c := fc.Chat.Calls[m.Call]
				it.N = fc.Lines[m.Call]
				if it.N == 0 {
					it.Name, it.Failed = c.Tool, c.IsError
				} else {
					inChat[it.N] = true
					last = max(last, it.N)
					if l, ok := lines[it.N]; ok {
						it.Time = l.Time
					}
				}
			default:
				continue
			}
			items = append(items, it)
		}
	}
	for _, l := range s.Lines {
		if inChat[l.N] {
			continue
		}
		it := Item{Kind: KindCall, Time: l.Time, N: l.N, Outside: true, File: -1}
		at := sort.Search(len(items), func(k int) bool { return items[k].Time.After(l.Time) })
		items = slices.Insert(items, at, it)
	}
	return items
}

// given returns the values of the placeholders in text that the session gave out by then: in a
// line up to the last call the chat saw, or kept before the message.
func given(text string, lines []reveal.Line, last int, at time.Time) map[string]any {
	tokens := masking.Tokens(text)
	if len(tokens) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, l := range lines {
		if l.N > last && l.Time.After(at) {
			continue
		}
		for _, tok := range tokens {
			if v, ok := l.Values[tok]; ok {
				out[tok] = v
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
