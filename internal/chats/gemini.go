// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chats

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/aitools"
)

// Gemini reads the chats the Gemini CLI keeps: one file per chat under
// ~/.gemini/tmp/<project>/chats/ ($GEMINI_CLI_HOME/.gemini when that is set), as JSON Lines that
// add, change and remove messages, or as one JSON document in older versions. Chats of
// subagents are not read.
type Gemini struct{}

func (Gemini) Key() string            { return "gemini-cli" }
func (Gemini) Name() string           { return "Gemini CLI" }
func (Gemini) For(aiTool string) bool { return aiTool == "gemini-cli-mcp-client" }

func (Gemini) Where(getenv func(string) string) (string, error) {
	home := getenv("GEMINI_CLI_HOME")
	if home == "" {
		var err error
		if home, err = homeDir(getenv); err != nil {
			return "", err
		}
	}
	return filepath.Join(home, ".gemini", "tmp"), nil
}

func (g Gemini) Chats(getenv func(string) string, since time.Time) ([]Ref, error) {
	dir, err := g.Where(getenv)
	if err != nil {
		return nil, err
	}
	found, err := filepath.Glob(filepath.Join(dir, "*", "chats", "session-*.json*"))
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(p string) bool {
		return !strings.HasSuffix(p, ".json") && !strings.HasSuffix(p, ".jsonl")
	})
	return changedFiles(found, since), nil
}

type geminiMessage struct {
	ID             string           `json:"id"`
	Timestamp      time.Time        `json:"timestamp"`
	Type           string           `json:"type"`
	Content        json.RawMessage  `json:"content"`
	DisplayContent json.RawMessage  `json:"displayContent"`
	ToolCalls      []geminiToolCall `json:"toolCalls"`
}

type geminiToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	Result    json.RawMessage `json:"result"`
	Status    string          `json:"status"`
	Timestamp time.Time       `json:"timestamp"`
}

type geminiPatch struct {
	ID        *string         `json:"id"`
	Content   json.RawMessage `json:"content"`
	ToolCalls []struct {
		ID     string          `json:"id"`
		Result json.RawMessage `json:"result"`
	} `json:"toolCalls"`
}

// geminiLog replays a chat file's records into its messages, in order.
type geminiLog struct {
	ids  []string
	msgs map[string]*geminiMessage
}

func (g *geminiLog) set(m geminiMessage) {
	if _, ok := g.msgs[m.ID]; !ok {
		g.ids = append(g.ids, m.ID)
	}
	g.msgs[m.ID] = &m
}

func (g *geminiLog) patch(p geminiPatch) {
	if p.ID == nil {
		return
	}
	m, ok := g.msgs[*p.ID]
	if !ok {
		return
	}
	if len(p.Content) > 0 {
		m.Content = p.Content
	}
	for _, tp := range p.ToolCalls {
		for i := range m.ToolCalls {
			if m.ToolCalls[i].ID == tp.ID && tp.Result != nil {
				m.ToolCalls[i].Result = tp.Result
			}
		}
	}
}

func (g *geminiLog) remove(id string) {
	delete(g.msgs, id)
	g.ids = slices.DeleteFunc(g.ids, func(x string) bool { return x == id })
}

func (g *geminiLog) record(raw []byte) {
	var r map[string]json.RawMessage
	if json.Unmarshal(raw, &r) != nil {
		return
	}
	if v, ok := r["$rewindTo"]; ok {
		var id string
		_ = json.Unmarshal(v, &id)
		i := slices.Index(g.ids, id)
		if i < 0 {
			i = 0
		}
		for _, x := range g.ids[i:] {
			delete(g.msgs, x)
		}
		g.ids = g.ids[:i]
		return
	}
	if v, ok := r["$patch"]; ok {
		var p struct {
			geminiPatch
			Updates   []geminiPatch `json:"updates"`
			RemoveIDs []string      `json:"removeIds"`
			OrderIDs  []string      `json:"orderIds"`
		}
		if json.Unmarshal(v, &p) != nil {
			return
		}
		g.patch(p.geminiPatch)
		for _, u := range p.Updates {
			g.patch(u)
		}
		for _, id := range p.RemoveIDs {
			g.remove(id)
		}
		if len(p.OrderIDs) > 0 {
			var ordered []string
			for _, id := range p.OrderIDs {
				if _, ok := g.msgs[id]; ok && !slices.Contains(ordered, id) {
					ordered = append(ordered, id)
				}
			}
			rest := slices.DeleteFunc(slices.Clone(g.ids), func(x string) bool { return slices.Contains(ordered, x) })
			g.ids = append(rest, ordered...)
		}
		return
	}
	if v, ok := r["$set"]; ok {
		var s struct {
			Messages []geminiMessage `json:"messages"`
		}
		if json.Unmarshal(v, &s) == nil && s.Messages != nil {
			g.ids, g.msgs = nil, map[string]*geminiMessage{}
			for _, m := range s.Messages {
				g.set(m)
			}
		}
		return
	}
	if _, ok := r["id"]; ok {
		var m geminiMessage
		if json.Unmarshal(raw, &m) == nil && m.ID != "" {
			g.set(m)
		}
	}
}

func (Gemini) Read(ref Ref) (Chat, error) {
	if ok, err := contains(ref.Path, []byte(aitools.Name)); err != nil || !ok {
		return Chat{Ref: ref}, err
	}
	log := &geminiLog{msgs: map[string]*geminiMessage{}}
	if strings.HasSuffix(ref.Path, ".jsonl") {
		f, err := os.Open(ref.Path)
		if err != nil {
			return Chat{Ref: ref}, err
		}
		defer f.Close()
		if err := eachLine(f, log.record); err != nil {
			return Chat{Ref: ref}, err
		}
	} else {
		raw, err := os.ReadFile(ref.Path)
		if err != nil {
			return Chat{Ref: ref}, err
		}
		var doc struct {
			Messages []geminiMessage `json:"messages"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return Chat{Ref: ref}, errors.New("chats: not a Gemini CLI chat")
		}
		for _, m := range doc.Messages {
			log.set(m)
		}
	}
	b := newBuilder(ref)
	for _, id := range log.ids {
		m := log.msgs[id]
		switch m.Type {
		case "user":
			content := m.Content
			if len(m.DisplayContent) > 0 {
				content = m.DisplayContent
			}
			b.say(KindUser, m.Timestamp, partsText(content))
		case "gemini":
			b.say(KindAssistant, m.Timestamp, partsText(m.Content))
			for _, tc := range m.ToolCalls {
				at := tc.Timestamp
				if at.IsZero() {
					at = m.Timestamp
				}
				tool, ok := incentruTool(tc.Name)
				if !ok {
					b.tool(tc.ID, tc.Name, at)
					continue
				}
				c := b.call(tc.ID, tool, tc.Args, at)
				text, failed := geminiResult(tc.Result)
				c.answer(text, failed || tc.Status == "error" || tc.Status == "cancelled", at)
			}
		}
	}
	return b.chat, nil
}

// geminiResult is the text of a tool call's result, and whether it is an error.
func geminiResult(raw json.RawMessage) (string, bool) {
	var parts []struct {
		FunctionResponse *struct {
			Response map[string]json.RawMessage `json:"response"`
		} `json:"functionResponse"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return partsText(raw), false
	}
	var texts []string
	failed := false
	for _, p := range parts {
		if p.Text != "" {
			texts = append(texts, p.Text)
		}
		if p.FunctionResponse == nil {
			continue
		}
		for key, v := range p.FunctionResponse.Response {
			var s string
			if json.Unmarshal(v, &s) != nil {
				s = string(v)
			}
			texts = append(texts, s)
			failed = failed || key == "error"
		}
	}
	return strings.Join(texts, "\n"), failed
}
