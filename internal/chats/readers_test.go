// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chats

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/reveal"
)

// Each reader's sample chat: the person asks, the AI uses another tool, then searches the
// directory through incentru (answer at t0+5s, with the Client link) and replies at t0+6s.

func ms(sec int) string {
	return strconv.FormatInt(t0.Add(time.Duration(sec)*time.Second).UnixMilli(), 10)
}

func write(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func lines(s ...string) string { return strings.Join(s, "\n") + "\n" }

// wantSample checks a chat read from a sample: its entries, and that it matches the session and
// fills the reply.
func wantSample(t *testing.T, chat Chat, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, m := range chat.Messages {
		kinds = append(kinds, m.Kind)
	}
	if got := strings.Join(kinds, ","); got != "user,tool,call,assistant" {
		t.Fatalf("entries = %s (%+v)", got, chat.Messages)
	}
	if chat.Messages[0].Text != "Who has no manager?" || len(chat.Calls) != 1 || chat.Calls[0].Tool != "directory__search" ||
		chat.Calls[0].LinkSession != "abcdefgh" || chat.Calls[0].LinkN != 1 {
		t.Fatalf("chat = %+v", chat)
	}
	s := reveal.Session{ID: "abcdefgh", Started: t0, Last: t0.Add(5 * time.Second), Lines: []reveal.Line{{N: 1, Time: t0.Add(5 * time.Second),
		Kind: reveal.KindCall, Tool: "directory__search", Input: `{"filter":"(cn=*)"}`, Output: "[name 1]",
		Values: map[string]any{"[name 1]": "Ada Example"}}}}
	found, status := Find([]Chat{chat}, []reveal.Session{s}, "abcdefgh")
	if status != Matched {
		t.Fatalf("status = %s", status)
	}
	items := Build(found, s)
	if reply := items[len(items)-1]; reply.Kind != KindAssistant || reply.Values["[name 1]"] != "Ada Example" {
		t.Fatalf("reply = %+v", reply)
	}
}

func TestCodexRead(t *testing.T) {
	home := t.TempDir()
	path := write(t, filepath.Join(home, "sessions", "2026", "03", "02", "rollout-2026-03-02T09-00-00-x.jsonl"), lines(
		`{"timestamp":"`+at(0)+`","type":"session_meta","payload":{"id":"x"}}`,
		`{"timestamp":"`+at(0)+`","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>cwd</environment_context>"}]}}`,
		`{"timestamp":"`+at(1)+`","type":"event_msg","payload":{"type":"user_message","message":"Who has no manager?"}}`,
		`{"timestamp":"`+at(2)+`","type":"response_item","payload":{"type":"function_call","name":"shell","arguments":"{\"command\":[\"ls\"]}","call_id":"c0"}}`,
		`{"timestamp":"`+at(3)+`","type":"response_item","payload":{"type":"function_call","name":"mcp__incentru__directory__search","arguments":"{\"input\":{\"filter\":\"(cn=*)\"}}","call_id":"c1"}}`,
		`{"timestamp":"`+at(3)+`","type":"event_msg","payload":{"type":"mcp_tool_call_begin","call_id":"c1","invocation":{"server":"incentru","tool":"directory__search","arguments":{"input":{"filter":"(cn=*)"}}}}}`,
		`{"timestamp":"`+at(5)+`","type":"event_msg","payload":{"type":"mcp_tool_call_end","call_id":"c1","invocation":{"server":"incentru","tool":"directory__search","arguments":{"input":{"filter":"(cn=*)"}}},"duration":{"secs":1,"nanos":0},"result":{"Ok":{"content":[{"type":"text","text":"[name 1]"},{"type":"text","text":"See http://127.0.0.1:1/#sessions/abcdefgh/1"}],"isError":false}}}}`,
		`{"timestamp":"`+at(5)+`","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"[name 1]"}}`,
		`{"timestamp":"`+at(6)+`","type":"event_msg","payload":{"type":"agent_message","message":"[name 1] has no manager."}}`,
		`{"timestamp":"`+at(6)+`","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"[name 1] has no manager."}]}}`))
	refs, err := Codex{}.Chats(func(k string) string { return map[string]string{"CODEX_HOME": home}[k] }, time.Now().Add(-time.Hour))
	if err != nil || len(refs) != 1 || refs[0].Path != path {
		t.Fatalf("chats = %v, %v", refs, err)
	}
	chat, err := Codex{}.Read(refs[0])
	wantSample(t, chat, err)
}

func TestGeminiRead(t *testing.T) {
	home := t.TempDir()
	path := write(t, filepath.Join(home, ".gemini", "tmp", "0a1b", "chats", "session-2026-03-02T09-00-x.jsonl"), lines(
		`{"sessionId":"s","projectHash":"0a1b","startTime":"`+at(0)+`"}`,
		`{"id":"m1","timestamp":"`+at(1)+`","type":"user","content":[{"text":"Who has no manager?"}]}`,
		`{"id":"m2","timestamp":"`+at(2)+`","type":"gemini","content":"","toolCalls":[{"id":"t0","name":"read_file","args":{},"status":"success","timestamp":"`+at(2)+`"},{"id":"t1","name":"mcp_incentru_directory__search","args":{"input":{"filter":"(cn=*)"}},"status":"success","timestamp":"`+at(5)+`"}]}`,
		`{"$patch":{"id":"m2","toolCalls":[{"id":"t1","result":[{"functionResponse":{"id":"t1","name":"mcp_incentru_directory__search","response":{"output":"[name 1]\nSee http://127.0.0.1:1/#sessions/abcdefgh/1"}}}]}]}}`,
		`{"id":"m3","timestamp":"`+at(6)+`","type":"gemini","content":"[name 1] has no manager."}`,
		`{"id":"m4","timestamp":"`+at(7)+`","type":"user","content":"Never mind."}`,
		`{"$rewindTo":"m4"}`))
	refs, err := Gemini{}.Chats(func(k string) string { return map[string]string{"GEMINI_CLI_HOME": home}[k] }, time.Now().Add(-time.Hour))
	if err != nil || len(refs) != 1 || refs[0].Path != path {
		t.Fatalf("chats = %v, %v", refs, err)
	}
	chat, err := Gemini{}.Read(refs[0])
	wantSample(t, chat, err)
}

func TestVSCodeRead(t *testing.T) {
	portable := t.TempDir()
	dir := filepath.Join(portable, "user-data", "User", "workspaceStorage", "f00", "chatSessions")
	write(t, filepath.Join(dir, "s1.json"), `{"requests":[]}`)
	path := write(t, filepath.Join(dir, "s1.jsonl"), lines(
		`{"kind":0,"v":{"version":3,"sessionId":"s1","requests":[]}}`,
		`{"kind":2,"k":["requests"],"v":[{"requestId":"r1","message":{"text":"Who has no manager?","parts":[]},"timestamp":`+ms(1)+`,"response":[]}]}`,
		`{"kind":2,"k":["requests",0,"response"],"v":[{"kind":"toolInvocationSerialized","toolId":"copilot_readFile","toolCallId":"x0","isComplete":true,"completedAt":`+ms(2)+`},`+
			`{"kind":"toolInvocationSerialized","toolId":"mcp_incentru_directory__search","toolCallId":"x1","isComplete":true,"startedAt":`+ms(4)+`,"completedAt":`+ms(5)+`,`+
			`"source":{"type":"mcp","label":"incentru"},"resultDetails":{"input":"{\"input\":{\"filter\":\"(cn=*)\"}}","output":[{"type":"embed","isText":true,"value":"[name 1]\nSee http://127.0.0.1:1/#sessions/abcdefgh/1"}],"isError":false}}]}`,
		`{"kind":2,"k":["requests",0,"response"],"v":[{"kind":"markdownContent","content":{"value":"[name 1] has no manager."}}]}`,
		`{"kind":1,"k":["requests",0,"responseTimestamp"],"v":`+ms(6)+`}`))
	refs, err := VSCode{}.Chats(func(k string) string { return map[string]string{"VSCODE_PORTABLE": portable}[k] }, time.Now().Add(-time.Hour))
	if err != nil || len(refs) != 1 || refs[0].Path != path {
		t.Fatalf("chats = %v, %v", refs, err)
	}
	chat, err := VSCode{}.Read(refs[0])
	wantSample(t, chat, err)
}

func TestCursorRead(t *testing.T) {
	config := t.TempDir()
	path := filepath.Join(config, "Cursor", "User", "globalStorage", "state.vscdb")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	rows := map[string]string{
		"composerData:c1":  `{"composerId":"c1","createdAt":` + ms(0) + `,"lastUpdatedAt":` + now + `,"fullConversationHeadersOnly":[{"bubbleId":"b1","type":1},{"bubbleId":"b2","type":2},{"bubbleId":"b3","type":2},{"bubbleId":"b4","type":2}]}`,
		"composerData:old": `{"composerId":"old","lastUpdatedAt":1000,"conversation":[]}`,
		"bubbleId:c1:b1":   `{"bubbleId":"b1","type":1,"text":"Who has no manager?","createdAt":"` + at(1) + `"}`,
		"bubbleId:c1:b2":   `{"bubbleId":"b2","type":2,"text":"","createdAt":"` + at(2) + `","toolFormerData":{"name":"run_terminal_cmd","toolCallId":"k0","status":"completed"}}`,
		"bubbleId:c1:b3": `{"bubbleId":"b3","type":2,"text":"","createdAt":"` + at(5) + `","toolFormerData":{"name":"mcp_incentru_directory__search","toolCallId":"k1","status":"completed",` +
			`"rawArgs":"{\"input\":{\"filter\":\"(cn=*)\"}}","result":"{\"content\":[{\"type\":\"text\",\"text\":\"[name 1]\\nSee http://127.0.0.1:1/#sessions/abcdefgh/1\"}]}"}}`,
		"bubbleId:c1:b4": `{"bubbleId":"b4","type":2,"text":"[name 1] has no manager.","createdAt":"` + at(6) + `"}`,
	}
	if _, err := db.Exec(`CREATE TABLE cursorDiskKV (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`); err != nil {
		t.Fatal(err)
	}
	for k, v := range rows {
		if _, err := db.Exec(`INSERT INTO cursorDiskKV VALUES (?, ?)`, k, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	if runtime.GOOS == "linux" {
		refs, err := Cursor{}.Chats(func(k string) string { return map[string]string{"XDG_CONFIG_HOME": config}[k] }, time.Now().Add(-time.Hour))
		if err != nil || len(refs) != 1 || refs[0] != (Ref{Path: path, ID: "c1"}) {
			t.Fatalf("chats = %v, %v", refs, err)
		}
	}
	before, _ := os.ReadFile(path)
	chat, err := Cursor{}.Read(Ref{Path: path, ID: "c1"})
	wantSample(t, chat, err)
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("reading changed Cursor's database")
	}
	for _, extra := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(path + extra); err == nil {
			t.Fatalf("reading left %s next to Cursor's database", filepath.Base(path+extra))
		}
	}
}

func TestVSCodeLogIndexOutOfRange(t *testing.T) {
	state := setPath(map[string]any{"requests": []any{}}, []any{"requests", float64(1 << 40)}, "x", false)
	if got := state.(map[string]any)["requests"].([]any); len(got) != 0 {
		t.Fatalf("requests = %d items", len(got))
	}
	state = setPath(map[string]any{"requests": []any{}}, []any{"requests", "0"}, "x", false)
	if got := state.(map[string]any)["requests"].([]any); len(got) != 1 {
		t.Fatalf("requests = %d items", len(got))
	}
}

func TestToolNames(t *testing.T) {
	for name, want := range map[string]string{"mcp__incentru__search": "search", "mcp_incentru_helpdesk__request": "helpdesk__request",
		"mcp-incentru-search": "search", "incentru__search": "search", "mcp__other__search": "", "search": ""} {
		if got, _ := incentruTool(name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if !sameTool("staff-directory__se...nager_lookup", "staff-directory__search_by_manager_lookup") || sameTool("x...y", "abc") {
		t.Fatal("shortened names")
	}
}
