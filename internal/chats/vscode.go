// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chats

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/aitools"
)

// VSCode reads the chats of Visual Studio Code's chat view (GitHub Copilot Chat and other chat
// agents): one file per chat in the user data folder, under
// User/workspaceStorage/<workspace>/chatSessions/ or User/globalStorage/emptyWindowChatSessions/,
// as one JSON document or as a log of changes to it. VS Code Insiders is read as well.
type VSCode struct{}

func (VSCode) Key() string  { return "vscode" }
func (VSCode) Name() string { return "VS Code" }
func (VSCode) For(aiTool string) bool {
	return aiTool == "Visual Studio Code" || aiTool == "Visual Studio Code - Insiders"
}

// userData are the user data folders of a VS Code build called app ("Code", "Cursor"), where
// they exist on this system's layout.
func userData(getenv func(string) string, apps ...string) ([]string, error) {
	var base string
	switch runtime.GOOS {
	case "windows":
		base = getenv("APPDATA")
	case "darwin":
		home, err := homeDir(getenv)
		if err != nil {
			return nil, err
		}
		base = filepath.Join(home, "Library", "Application Support")
	default:
		base = getenv("XDG_CONFIG_HOME")
		if base == "" {
			home, err := homeDir(getenv)
			if err != nil {
				return nil, err
			}
			base = filepath.Join(home, ".config")
		}
	}
	if base == "" {
		return nil, errors.New("chats: no folder for application data")
	}
	var out []string
	for _, app := range apps {
		out = append(out, filepath.Join(base, app, "User"))
	}
	return out, nil
}

func (VSCode) dirs(getenv func(string) string) ([]string, error) {
	if p := getenv("VSCODE_PORTABLE"); p != "" {
		return []string{filepath.Join(p, "user-data", "User")}, nil
	}
	return userData(getenv, "Code", "Code - Insiders")
}

func (v VSCode) Where(getenv func(string) string) (string, error) {
	dirs, err := v.dirs(getenv)
	if err != nil {
		return "", err
	}
	return dirs[0], nil
}

func (v VSCode) Chats(getenv func(string) string, since time.Time) ([]Ref, error) {
	dirs, err := v.dirs(getenv)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, dir := range dirs {
		for _, pattern := range []string{
			filepath.Join(dir, "workspaceStorage", "*", "chatSessions", "*.json*"),
			filepath.Join(dir, "globalStorage", "emptyWindowChatSessions", "*.json*"),
		} {
			m, _ := filepath.Glob(pattern)
			found = append(found, m...)
		}
	}
	// A chat kept as a log of changes is read from the log; the document next to it may be older.
	found = slices.DeleteFunc(found, func(p string) bool {
		if strings.HasSuffix(p, ".json") {
			_, err := os.Stat(p + "l")
			return err == nil
		}
		return !strings.HasSuffix(p, ".jsonl")
	})
	return changedFiles(found, since), nil
}

type vscodeChat struct {
	Requests []struct {
		Message struct {
			Text string `json:"text"`
		} `json:"message"`
		Timestamp         int64             `json:"timestamp"`
		ResponseTimestamp int64             `json:"responseTimestamp"`
		Response          []json.RawMessage `json:"response"`
	} `json:"requests"`
}

type vscodePart struct {
	Kind          string          `json:"kind"`
	Value         json.RawMessage `json:"value"`
	Content       json.RawMessage `json:"content"`
	ToolID        string          `json:"toolId"`
	ToolCallID    string          `json:"toolCallId"`
	IsComplete    bool            `json:"isComplete"`
	ResultDetails json.RawMessage `json:"resultDetails"`
	ResultError   json.RawMessage `json:"resultError"`
	StartedAt     int64           `json:"startedAt"`
	CompletedAt   int64           `json:"completedAt"`
}

// markdown is the text of a markdown string as VS Code keeps it: a string, or {"value": ...}.
func markdown(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m struct {
		Value json.RawMessage `json:"value"`
	}
	if json.Unmarshal(raw, &m) == nil && len(m.Value) > 0 {
		return markdown(m.Value)
	}
	return ""
}

func millis(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// replay applies a VS Code change log to the document it starts from.
func replay(path string) (json.RawMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var state any
	err = eachLine(f, func(raw []byte) {
		var e struct {
			Kind int             `json:"kind"`
			K    []any           `json:"k"`
			V    json.RawMessage `json:"v"`
			I    *int            `json:"i"`
		}
		if json.Unmarshal(raw, &e) != nil {
			return
		}
		var v any
		if len(e.V) > 0 {
			_ = json.Unmarshal(e.V, &v)
		}
		switch e.Kind {
		case 0:
			state = v
		case 1, 3:
			if e.Kind == 3 {
				v = nil
			}
			state = setPath(state, e.K, v, e.Kind == 3)
		case 2:
			items, _ := v.([]any)
			state = pushPath(state, e.K, items, e.I)
		}
	})
	if err != nil {
		return nil, err
	}
	if state == nil {
		return nil, errors.New("chats: an empty VS Code chat log")
	}
	return json.Marshal(state)
}

// setPath sets, or deletes, the value at path in state and returns state.
func setPath(state any, path []any, v any, del bool) any {
	if len(path) == 0 {
		return state
	}
	key := path[0]
	switch s := state.(type) {
	case map[string]any:
		k, _ := key.(string)
		if len(path) == 1 {
			if del {
				delete(s, k)
			} else {
				s[k] = v
			}
			return s
		}
		s[k] = setPath(s[k], path[1:], v, del)
		return s
	case []any:
		i, ok := index(key)
		// A change log only sets an item that exists or the one after the last.
		if !ok || i < 0 || i > len(s) {
			return s
		}
		for len(s) <= i {
			s = append(s, nil)
		}
		if len(path) == 1 {
			s[i] = v
			return s
		}
		s[i] = setPath(s[i], path[1:], v, del)
		return s
	}
	return state
}

// pushPath cuts the array at path to start, when given, and appends items to it.
func pushPath(state any, path []any, items []any, start *int) any {
	if len(path) == 0 {
		arr, _ := state.([]any)
		if start != nil && *start >= 0 && *start < len(arr) {
			arr = arr[:*start]
		}
		return append(arr, items...)
	}
	key := path[0]
	switch s := state.(type) {
	case map[string]any:
		k, _ := key.(string)
		s[k] = pushPath(s[k], path[1:], items, start)
		return s
	case []any:
		if i, ok := index(key); ok && i >= 0 && i < len(s) {
			s[i] = pushPath(s[i], path[1:], items, start)
		}
		return s
	}
	return state
}

func index(key any) (int, bool) {
	switch k := key.(type) {
	case float64:
		if k < 0 || k > 1<<31 {
			return -1, false
		}
		return int(k), true
	case string:
		i, err := strconv.Atoi(k)
		return i, err == nil
	}
	return 0, false
}

func (VSCode) Read(ref Ref) (Chat, error) {
	if ok, err := contains(ref.Path, []byte("mcp_"+aitools.Name)); err != nil || !ok {
		return Chat{Ref: ref}, err
	}
	var raw json.RawMessage
	var err error
	if strings.HasSuffix(ref.Path, ".jsonl") {
		raw, err = replay(ref.Path)
	} else {
		raw, err = readFile(ref.Path)
	}
	if err != nil {
		return Chat{Ref: ref}, err
	}
	var doc vscodeChat
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Chat{Ref: ref}, errors.New("chats: not a VS Code chat")
	}
	b := newBuilder(ref)
	for _, r := range doc.Requests {
		asked := millis(r.Timestamp)
		b.say(KindUser, asked, r.Message.Text)
		var reply strings.Builder
		replied := asked
		flush := func() {
			b.say(KindAssistant, replied, reply.String())
			reply.Reset()
		}
		for _, part := range r.Response {
			var p vscodePart
			if json.Unmarshal(part, &p) != nil {
				continue
			}
			switch p.Kind {
			case "", "markdownContent":
				text := markdown(p.Content)
				if text == "" {
					text = markdown(p.Value)
				}
				reply.WriteString(text)
			case "toolInvocationSerialized":
				flush()
				at := millis(p.CompletedAt)
				if at.IsZero() {
					at = millis(p.StartedAt)
				}
				if at.IsZero() {
					at = asked
				}
				replied = at
				tool, ok := incentruTool(p.ToolID)
				if !ok {
					b.tool(p.ToolCallID, p.ToolID, at)
					continue
				}
				var details struct {
					Input  string `json:"input"`
					Output []struct {
						IsText bool   `json:"isText"`
						Value  string `json:"value"`
					} `json:"output"`
					IsError bool `json:"isError"`
				}
				_ = json.Unmarshal(p.ResultDetails, &details)
				c := b.call(p.ToolCallID, tool, rawArgs(json.RawMessage(jsonString(details.Input))), at)
				var texts []string
				for _, o := range details.Output {
					if o.IsText {
						texts = append(texts, o.Value)
					}
				}
				failed := details.IsError || (len(p.ResultError) > 0 && string(p.ResultError) != "null")
				c.answer(strings.Join(texts, "\n"), failed, at)
			}
		}
		if t := millis(r.ResponseTimestamp); !t.IsZero() && reply.Len() > 0 {
			replied = t
		}
		flush()
	}
	return b.chat, nil
}
