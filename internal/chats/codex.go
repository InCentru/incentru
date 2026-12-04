// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chats

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/aitools"
)

// Codex reads the chats the Codex CLI keeps: one JSON Lines file per chat under
// $CODEX_HOME/sessions/<year>/<month>/<day>/, or ~/.codex when CODEX_HOME is not set, and
// archived ones under archived_sessions/.
type Codex struct{}

func (Codex) Key() string  { return "codex" }
func (Codex) Name() string { return "Codex CLI" }
func (Codex) For(aiTool string) bool {
	return aiTool == "codex-mcp-client" || aiTool == "codex"
}

func (Codex) Where(getenv func(string) string) (string, error) {
	if dir := getenv("CODEX_HOME"); dir != "" {
		return dir, nil
	}
	home, err := homeDir(getenv)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex"), nil
}

func (c Codex) Chats(getenv func(string) string, since time.Time) ([]Ref, error) {
	dir, err := c.Where(getenv)
	if err != nil {
		return nil, err
	}
	found, err := filepath.Glob(filepath.Join(dir, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	if err != nil {
		return nil, err
	}
	archived, _ := filepath.Glob(filepath.Join(dir, "archived_sessions", "rollout-*.jsonl"))
	return changedFiles(append(found, archived...), since), nil
}

type codexLine struct {
	Timestamp time.Time       `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexPayload struct {
	Type       string          `json:"type"`
	Message    string          `json:"message"`
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	Name       string          `json:"name"`
	Namespace  string          `json:"namespace"`
	Arguments  json.RawMessage `json:"arguments"`
	CallID     string          `json:"call_id"`
	Output     json.RawMessage `json:"output"`
	Invocation *struct {
		Server    string          `json:"server"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"invocation"`
	Result map[string]json.RawMessage `json:"result"`
}

// codexContext are the starts of user messages that Codex writes itself.
var codexContext = []string{"<environment_context>", "<user_instructions>", "# AGENTS.md", "<turn_aborted>"}

func (Codex) Read(ref Ref) (Chat, error) {
	if ok, err := contains(ref.Path, []byte(aitools.Name)); err != nil || !ok {
		return Chat{Ref: ref}, err
	}
	f, err := os.Open(ref.Path)
	if err != nil {
		return Chat{Ref: ref}, err
	}
	defer f.Close()
	var lines []codexLine
	events := false // the file has the prompts and replies as events; else they come from items
	err = eachLine(f, func(raw []byte) {
		var l codexLine
		if json.Unmarshal(raw, &l) != nil || l.Type == "" {
			return
		}
		if l.Type == "event_msg" && (strings.Contains(string(l.Payload), `"user_message"`) || strings.Contains(string(l.Payload), `"agent_message"`)) {
			events = true
		}
		lines = append(lines, l)
	})
	if err != nil {
		return Chat{Ref: ref}, err
	}
	if len(lines) == 0 {
		return Chat{Ref: ref}, errors.New("chats: not a Codex chat")
	}
	b := newBuilder(ref)
	other := map[string]bool{} // ids of calls to other MCP servers
	for _, l := range lines {
		var p codexPayload
		if json.Unmarshal(l.Payload, &p) != nil {
			continue
		}
		if p.Invocation != nil && p.Invocation.Server != aitools.Name {
			other[p.CallID] = true
		}
	}
	for _, l := range lines {
		var p codexPayload
		if json.Unmarshal(l.Payload, &p) != nil {
			continue
		}
		at := l.Timestamp
		switch {
		case l.Type == "event_msg" && p.Type == "user_message":
			b.say(KindUser, at, p.Message)
		case l.Type == "event_msg" && p.Type == "agent_message":
			b.say(KindAssistant, at, p.Message)
		case l.Type == "response_item" && p.Type == "message" && !events:
			text := partsText(p.Content)
			if p.Role == "assistant" {
				b.say(KindAssistant, at, text)
			} else if p.Role == "user" && !hasAnyPrefix(strings.TrimSpace(text), codexContext) {
				b.say(KindUser, at, text)
			}
		case l.Type == "event_msg" && (p.Type == "mcp_tool_call_begin" || p.Type == "mcp_tool_call_end") && p.Invocation != nil:
			if p.Invocation.Server != aitools.Name {
				b.tool(p.CallID, p.Invocation.Tool, at)
				continue
			}
			c := b.call(p.CallID, p.Invocation.Tool, p.Invocation.Arguments, at)
			if p.Type == "mcp_tool_call_end" {
				if ok, found := p.Result["Ok"]; found {
					var r struct {
						Content   json.RawMessage `json:"content"`
						IsError   bool            `json:"isError"`
						IsErrorSn bool            `json:"is_error"`
					}
					_ = json.Unmarshal(ok, &r)
					c.answer(partsText(r.Content), r.IsError || r.IsErrorSn, at)
				} else if e, found := p.Result["Err"]; found {
					c.answer(partsText(e), true, at)
				}
			}
		case l.Type == "response_item" && p.Type == "function_call":
			tool, ok := incentruTool(p.Name)
			if !ok && p.Namespace != "" {
				if tool, ok = incentruTool(p.Namespace + p.Name); !ok {
					tool, ok = incentruTool(p.Namespace + "__" + p.Name)
				}
			}
			if ok {
				b.call(p.CallID, tool, rawArgs(p.Arguments), at)
			} else if _, ok := b.calls[p.CallID]; !ok && !other[p.CallID] {
				b.tool(p.CallID, p.Name, at)
			}
		case l.Type == "response_item" && p.Type == "function_call_output":
			if i, ok := b.calls[p.CallID]; ok && b.chat.Calls[i].Result == "" {
				b.chat.Calls[i].answer(partsText(p.Output), false, at)
			}
		}
	}
	return b.chat, nil
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// homeDir is the person's home folder.
func homeDir(getenv func(string) string) (string, error) {
	if home := getenv("HOME"); home != "" {
		return home, nil
	}
	if home := getenv("USERPROFILE"); home != "" {
		return home, nil
	}
	return os.UserHomeDir()
}
