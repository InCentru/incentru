// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chats

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/reveal"
)

var t0 = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func at(sec int) string { return t0.Add(time.Duration(sec) * time.Second).Format(time.RFC3339Nano) }

func rec(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func user(t *testing.T, uuid string, sec int, content any) string {
	return rec(t, map[string]any{"type": "user", "uuid": uuid, "timestamp": at(sec), "message": map[string]any{"role": "user", "content": content}})
}

func assistant(t *testing.T, uuid string, sec int, block map[string]any) string {
	return rec(t, map[string]any{"type": "assistant", "uuid": uuid, "timestamp": at(sec), "message": map[string]any{"role": "assistant", "content": []any{block}}})
}

// transcript is a Claude Code chat in which the AI lists the connections and searches the
// directory, with the Client link in the search answer.
func transcript(t *testing.T, session string) string {
	lines := []string{
		rec(t, map[string]any{"type": "queue-operation", "timestamp": at(0)}),
		user(t, "u0", 0, "<command-name>/mcp</command-name>"),
		user(t, "u1", 1, "Who in Example Org has no manager?"),
		assistant(t, "a1", 2, map[string]any{"type": "thinking", "thinking": "hmm"}),
		assistant(t, "a2", 3, map[string]any{"type": "tool_use", "id": "t1", "name": "mcp__incentru__connections", "input": map[string]any{}}),
		user(t, "u2", 4, []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": `{"connections":[]}`}}),
		assistant(t, "a3", 5, map[string]any{"type": "tool_use", "id": "t2", "name": "Bash", "input": map[string]any{"command": "ls"}}),
		user(t, "u3", 6, []any{map[string]any{"type": "tool_result", "tool_use_id": "t2", "content": "x"}}),
		assistant(t, "a4", 7, map[string]any{"type": "tool_use", "id": "t3", "name": "mcp__incentru__staff-directory__search", "input": map[string]any{"input": map[string]any{"filter": "(!(manager=*))", "size": 10}}}),
		user(t, "u4", 8, []any{map[string]any{"type": "tool_result", "tool_use_id": "t3", "content": []any{
			map[string]any{"type": "text", "text": `{"rows":[{"cn":"[name 1]"}]}`},
			map[string]any{"type": "text", "text": "The user can see this in the incentru Client: http://127.0.0.1:7373/#sessions/" + session + "/2. Offer them the link."}}}}),
		rec(t, map[string]any{"type": "assistant", "uuid": "side", "isSidechain": true, "timestamp": at(8), "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "side"}}}}),
		assistant(t, "a5", 9, map[string]any{"type": "text", "text": "[name 1] has no manager."}),
		assistant(t, "a5", 9, map[string]any{"type": "text", "text": "[name 1] has no manager."}),
	}
	path := filepath.Join(t.TempDir(), "projects", "p", "chat.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// session is the incentru session the transcript's calls were kept in.
func session(id string, shift time.Duration) reveal.Session {
	return reveal.Session{ID: id, AITool: "claude-code", Started: t0.Add(shift), Last: t0.Add(9*time.Second + shift),
		Lines: []reveal.Line{
			{N: 1, Time: t0.Add(4*time.Second + shift), Kind: reveal.KindCall, Tool: "connections", Input: "{}", Output: `{"connections":[]}`},
			{N: 2, Time: t0.Add(8*time.Second + shift), Kind: reveal.KindCall, Tool: "staff-directory__search",
				Input: `{"filter":"(!(manager=*))","size":10}`, Output: `{"rows":[{"cn":"[name 1]"}]}`,
				Values: map[string]any{"[name 1]": "Ana Pop"}},
		}}
}

func TestClaudeCodeRead(t *testing.T) {
	chat, err := ClaudeCode{}.Read(Ref{Path: transcript(t, "abcdefgh")})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, m := range chat.Messages {
		kinds = append(kinds, m.Kind)
	}
	if got := strings.Join(kinds, ","); got != "user,call,tool,call,assistant" {
		t.Fatalf("messages = %s", got)
	}
	if len(chat.Calls) != 2 || chat.Calls[1].Tool != "staff-directory__search" || chat.Calls[1].LinkSession != "abcdefgh" ||
		chat.Calls[1].LinkN != 2 || !strings.Contains(chat.Calls[1].Result, "[name 1]") || chat.Calls[0].Result != `{"connections":[]}` {
		t.Fatalf("calls = %+v", chat.Calls)
	}
	if chat.Messages[0].Text != "Who in Example Org has no manager?" || chat.Messages[2].Name != "Bash" {
		t.Fatalf("messages = %+v", chat.Messages)
	}
}

func TestClaudeCodeSkipsOverLongLinesAndOtherFiles(t *testing.T) {
	dir := t.TempDir()
	long := filepath.Join(dir, "long.jsonl")
	body := `{"type":"user","message":{"content":"` + strings.Repeat("x", maxRecord) + `"}}` + "\n" +
		user(t, "u1", 1, "mcp__incentru__ hello") + "\n"
	if err := os.WriteFile(long, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	chat, err := ClaudeCode{}.Read(Ref{Path: long})
	if err != nil || len(chat.Messages) != 1 {
		t.Fatalf("chat = %+v, %v", chat, err)
	}
	other := filepath.Join(dir, "other.jsonl")
	if err := os.WriteFile(other, []byte(user(t, "u1", 1, "no incentru here")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if chat, err := (ClaudeCode{}).Read(Ref{Path: other}); err != nil || len(chat.Messages) != 0 {
		t.Fatalf("chat = %+v, %v", chat, err)
	}
}

func TestClaudeCodeFiles(t *testing.T) {
	path := transcript(t, "abcdefgh")
	root := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	env := func(k string) string {
		if k == "CLAUDE_CONFIG_DIR" {
			return root
		}
		return ""
	}
	files, err := ClaudeCode{}.Chats(env, time.Now().Add(-time.Hour))
	if err != nil || len(files) != 1 || files[0].Path != path {
		t.Fatalf("files = %v, %v", files, err)
	}
	if files, _ := (ClaudeCode{}).Chats(env, time.Now().Add(time.Hour)); len(files) != 0 {
		t.Fatalf("files changed later = %v", files)
	}
}

func read(t *testing.T, id string) Chat {
	chat, err := ClaudeCode{}.Read(Ref{Path: transcript(t, id)})
	if err != nil {
		t.Fatal(err)
	}
	return chat
}

func TestFindAndBuild(t *testing.T) {
	s := session("abcdefgh", 0)
	s.Lines = append(s.Lines, reveal.Line{N: 3, Time: t0.Add(20 * time.Second), Kind: reveal.KindCall, Tool: "search", Input: "{}",
		Output: "[name 9]", Values: map[string]any{"[name 9]": "Ion Rus"}})
	found, status := Find([]Chat{read(t, "abcdefgh")}, []reveal.Session{s}, "abcdefgh")
	if status != Matched || len(found) != 1 || found[0].Lines[0] != 1 || found[0].Lines[1] != 2 {
		t.Fatalf("found = %+v, %s", found, status)
	}
	items := Build(found, s)
	last := items[len(items)-2]
	if last.Kind != KindAssistant || last.Values["[name 1]"] != "Ana Pop" || len(last.Values) != 1 {
		t.Fatalf("reply = %+v", last)
	}
	if out := items[len(items)-1]; !out.Outside || out.N != 3 {
		t.Fatalf("outside = %+v", out)
	}
}

func TestFindFallsBack(t *testing.T) {
	cases := map[string]func(*reveal.Session, *Chat){
		"changed input": func(s *reveal.Session, _ *Chat) { s.Lines[1].Input = `{"filter":"(cn=*)"}` },
		"wrong order":   func(s *reveal.Session, _ *Chat) { s.Lines[0].N, s.Lines[1].N = 2, 1 },
		"far in time":   func(s *reveal.Session, _ *Chat) { s.Lines[0].Time = s.Lines[0].Time.Add(3 * Near) },
		"other link": func(_ *reveal.Session, c *Chat) {
			c.Calls[0].LinkSession = "zzzzzzzz"
			c.Calls[1].LinkSession = "zzzzzzzz"
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s, chat := session("abcdefgh", 0), read(t, "abcdefgh")
			chat.Calls[1].LinkSession = ""
			change(&s, &chat)
			if found, status := Find([]Chat{chat}, []reveal.Session{s}, "abcdefgh"); status != None || found != nil {
				t.Fatalf("found = %+v, %s", found, status)
			}
		})
	}
}

func TestFindTwoSessionsWithTheSameCallsIsAmbiguous(t *testing.T) {
	chat := read(t, "abcdefgh")
	chat.Calls[1].LinkSession = ""
	a, b := session("aaaaaaaa", 0), session("bbbbbbbb", time.Second)
	if _, status := Find([]Chat{chat}, []reveal.Session{a, b}, "aaaaaaaa"); status != Ambiguous {
		t.Fatalf("status = %s", status)
	}
	chat2 := chat
	if _, status := Find([]Chat{chat, chat2}, []reveal.Session{a}, "aaaaaaaa"); status != Ambiguous {
		t.Fatalf("two chats: status = %s", status)
	}
	// A link in one answer does not settle the calls without one, which fit both sessions.
	if _, status := Find([]Chat{read(t, "aaaaaaaa")}, []reveal.Session{a, b}, "aaaaaaaa"); status != Ambiguous {
		t.Fatalf("linked: status = %s", status)
	}
}

func TestFindSkipsFailedCallsAndJoinsChatsInOrder(t *testing.T) {
	s := session("abcdefgh", 0)
	first := read(t, "abcdefgh")
	first.Calls = first.Calls[:1:1]
	first.Messages = first.Messages[:2]
	second := read(t, "abcdefgh")
	second.Calls[0].Tool = "test" // not kept in the session: an error is needed to skip it
	second.Calls[0].IsError = true
	found, status := Find([]Chat{second, first}, []reveal.Session{s}, "abcdefgh")
	if status != Matched || len(found) != 2 || found[0].Chat.Calls[0].Tool != "connections" || found[1].Lines[0] != 0 {
		t.Fatalf("found = %+v, %s", found, status)
	}
	items := Build(found, s)
	if items[len(items)-1].Values["[name 1]"] != "Ana Pop" {
		t.Fatalf("items = %+v", items)
	}
}

func TestPlaceholdersOnlyOnceGivenAndOnlyThisSessions(t *testing.T) {
	s := session("abcdefgh", 0)
	chat := read(t, "abcdefgh")
	// The person writes a placeholder before the session gave it out, and one it never gave out.
	chat.Messages[0].Text = "Is [name 1] or [name 5] a manager?"
	found, status := Find([]Chat{chat}, []reveal.Session{s}, "abcdefgh")
	if status != Matched {
		t.Fatal(status)
	}
	items := Build(found, s)
	if items[0].Values != nil {
		t.Fatalf("first message values = %v", items[0].Values)
	}
	if v := items[len(items)-1].Values; v["[name 1]"] != "Ana Pop" || v["[name 5]"] != nil {
		t.Fatalf("reply values = %v", v)
	}
}

func TestCutInputStillFits(t *testing.T) {
	if !same(`{"a":"`+strings.Repeat("x", 20)+`"}`, `{"a":"xxxxx`+"\n(cut: 17 more bytes not kept)") {
		t.Fatal("cut input does not fit")
	}
	if same(`{"a":"y"}`, `{"a":"x`+"\n(cut: 2 more bytes not kept)") {
		t.Fatal("other input fits")
	}
}
