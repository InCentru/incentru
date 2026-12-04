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

// ClaudeCode reads the chats Claude Code keeps: one JSON Lines file per chat under
// $CLAUDE_CONFIG_DIR/projects/<folder>/, or ~/.claude/projects/<folder>/ when that is not set.
// incentru's tools show in them as mcp__incentru__<tool>, so a chat is found only when the MCP
// server is set up under the name incentru. Chats of subagents are not read.
type ClaudeCode struct{}

func (ClaudeCode) Key() string            { return "claude-code" }
func (ClaudeCode) Name() string           { return "Claude Code" }
func (ClaudeCode) For(aiTool string) bool { return aiTool == "claude-code" }

func (ClaudeCode) Where(getenv func(string) string) (string, error) {
	if dir := getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "projects"), nil
	}
	home := getenv("HOME")
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

func (c ClaudeCode) Files(getenv func(string) string, since time.Time) ([]string, error) {
	dir, err := c.Where(getenv)
	if err != nil {
		return nil, err
	}
	found, err := filepath.Glob(filepath.Join(dir, "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, path := range found {
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || st.ModTime().Before(since) {
			continue
		}
		out = append(out, path)
	}
	return out, nil
}

// claudePrefix is how Claude Code names incentru's tools.
const claudePrefix = "mcp__" + aitools.Name + "__"

type claudeRecord struct {
	Type             string    `json:"type"`
	UUID             string    `json:"uuid"`
	Timestamp        time.Time `json:"timestamp"`
	IsSidechain      bool      `json:"isSidechain"`
	IsMeta           bool      `json:"isMeta"`
	IsCompactSummary bool      `json:"isCompactSummary"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// notTyped are the starts of user records that Claude Code writes itself.
var notTyped = []string{"<command-", "<local-command-", "<system-reminder>", "<task-notification>",
	"Caveat:", "[Request interrupted"}

func typed(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	for _, p := range notTyped {
		if strings.HasPrefix(t, p) {
			return false
		}
	}
	return true
}

func (ClaudeCode) Read(path string) (Chat, error) {
	chat := Chat{Path: path}
	if ok, err := contains(path, []byte(claudePrefix)); err != nil || !ok {
		return chat, err
	}
	f, err := os.Open(path)
	if err != nil {
		return chat, err
	}
	defer f.Close()
	seen := map[string]bool{}
	calls := map[string]int{} // tool_use id → index in chat.Calls
	records := 0
	err = eachLine(f, func(line []byte) {
		var r claudeRecord
		if json.Unmarshal(line, &r) != nil || (r.Type != "user" && r.Type != "assistant") {
			return
		}
		records++
		if r.IsSidechain || r.IsMeta || r.IsCompactSummary || len(r.Message.Content) == 0 {
			return
		}
		if r.UUID != "" {
			if seen[r.UUID] {
				return
			}
			seen[r.UUID] = true
		}
		var blocks []claudeBlock
		var text string
		if json.Unmarshal(r.Message.Content, &text) == nil {
			blocks = []claudeBlock{{Type: "text", Text: text}}
		} else if json.Unmarshal(r.Message.Content, &blocks) != nil {
			return
		}
		for _, b := range blocks {
			switch {
			case b.Type == "text" && r.Type == "user":
				if typed(b.Text) {
					chat.Messages = append(chat.Messages, Message{Kind: KindUser, Time: r.Timestamp, Text: b.Text})
				}
			case b.Type == "text" && r.Type == "assistant":
				if strings.TrimSpace(b.Text) != "" {
					chat.Messages = append(chat.Messages, Message{Kind: KindAssistant, Time: r.Timestamp, Text: b.Text})
				}
			case b.Type == "tool_use" && r.Type == "assistant":
				if b.ID != "" {
					if seen["tool:"+b.ID] {
						continue
					}
					seen["tool:"+b.ID] = true
				}
				name, ok := strings.CutPrefix(b.Name, claudePrefix)
				if !ok {
					chat.Messages = append(chat.Messages, Message{Kind: KindTool, Time: r.Timestamp, Name: b.Name})
					continue
				}
				calls[b.ID] = len(chat.Calls)
				chat.Messages = append(chat.Messages, Message{Kind: KindCall, Time: r.Timestamp, Call: len(chat.Calls)})
				chat.Calls = append(chat.Calls, Call{Tool: name, Args: b.Input, Time: r.Timestamp})
			case b.Type == "tool_result" && r.Type == "user":
				i, ok := calls[b.ToolUseID]
				if !ok {
					continue
				}
				c := &chat.Calls[i]
				c.Result, c.IsError, c.Time = resultText(b.Content), b.IsError, r.Timestamp
				c.LinkSession, c.LinkN = link(c.Result)
			}
		}
	})
	if err != nil {
		return Chat{Path: path}, err
	}
	if records == 0 {
		return Chat{Path: path}, errors.New("chats: not a Claude Code chat")
	}
	return chat, nil
}

// resultText is a tool result's text: a string, or the text parts of a list joined.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var texts []string
	for _, p := range parts {
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}
