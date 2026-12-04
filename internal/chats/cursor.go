// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chats

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the database/sql driver "sqlite"
)

// Cursor reads the chats of Cursor's agent and composer. Cursor keeps them in a SQLite database,
// User/globalStorage/state.vscdb in its user data folder: each chat under the key
// composerData:<chat>, and each of its messages under bubbleId:<chat>:<message>. The database
// is opened read-only, and only while a chat is read.
type Cursor struct{}

func (Cursor) Key() string  { return "cursor" }
func (Cursor) Name() string { return "Cursor" }
func (Cursor) For(aiTool string) bool {
	return aiTool == "cursor-vscode" || aiTool == "Cursor" || aiTool == "cursor"
}

func (Cursor) Where(getenv func(string) string) (string, error) {
	dirs, err := userData(getenv, "Cursor")
	if err != nil {
		return "", err
	}
	return filepath.Join(dirs[0], "globalStorage"), nil
}

func (c Cursor) db(getenv func(string) string) (string, error) {
	dir, err := c.Where(getenv)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "state.vscdb"), nil
}

// openReadOnly opens a SQLite database without writing to it.
func openReadOnly(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	// A file URL's path starts with a slash and uses slashes, also for C:\ on Windows
	// (file:///C:/...).
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	// Without a -wal file next to it, nothing writes the database now: immutable keeps SQLite from
	// creating -wal or -shm files beside it. With one, the latest changes are in it, so the
	// database is read as a live one, read-only.
	q := "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(2000)"
	if _, err := os.Stat(path + "-wal"); errors.Is(err, fs.ErrNotExist) {
		q = "mode=ro&immutable=1&_pragma=query_only(1)"
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: q}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// cursorUpdated reads a chat's lastUpdatedAt as the database gives it: a number or text.
func cursorUpdated(v any) time.Time {
	switch u := v.(type) {
	case int64:
		return millis(u)
	case float64:
		return millis(int64(u))
	case string:
		return cursorTime(json.RawMessage(jsonString(u)))
	case []byte:
		return cursorTime(json.RawMessage(jsonString(string(u))))
	}
	return time.Time{}
}

// cursorTime reads a time Cursor keeps as milliseconds or as text.
func cursorTime(raw json.RawMessage) time.Time {
	var ms float64
	if json.Unmarshal(raw, &ms) == nil {
		return millis(int64(ms))
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func (c Cursor) Chats(getenv func(string) string, since time.Time) ([]Ref, error) {
	path, err := c.db(getenv)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, p := range []string{path, path + "-wal"} {
		if st, err := os.Stat(p); err == nil && !st.ModTime().Before(since) {
			changed = true
		}
	}
	if !changed {
		return nil, nil
	}
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT key, json_extract(CAST(value AS TEXT), '$.lastUpdatedAt') FROM cursorDiskKV WHERE key LIKE 'composerData:%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ref
	for rows.Next() {
		var key string
		var updated any
		if rows.Scan(&key, &updated) != nil {
			continue
		}
		if t := cursorUpdated(updated); !t.IsZero() && t.Before(since) {
			continue
		}
		out = append(out, Ref{Path: path, ID: strings.TrimPrefix(key, "composerData:")})
	}
	return out, rows.Err()
}

type cursorBubble struct {
	BubbleID  string          `json:"bubbleId"`
	Type      int             `json:"type"`
	Text      string          `json:"text"`
	CreatedAt json.RawMessage `json:"createdAt"`
	Tool      *struct {
		Name       string `json:"name"`
		ToolCallID string `json:"toolCallId"`
		Status     string `json:"status"`
		RawArgs    string `json:"rawArgs"`
		Params     string `json:"params"`
		Result     string `json:"result"`
	} `json:"toolFormerData"`
}

func (Cursor) Read(ref Ref) (Chat, error) {
	if ref.ID == "" {
		return Chat{Ref: ref}, errors.New("chats: no Cursor chat named")
	}
	db, err := openReadOnly(ref.Path)
	if err != nil {
		return Chat{Ref: ref}, err
	}
	defer db.Close()
	var raw []byte
	if err := db.QueryRow(`SELECT value FROM cursorDiskKV WHERE key = ?`, "composerData:"+ref.ID).Scan(&raw); err != nil {
		return Chat{Ref: ref}, err
	}
	var composer struct {
		CreatedAt json.RawMessage `json:"createdAt"`
		Headers   []struct {
			BubbleID string `json:"bubbleId"`
		} `json:"fullConversationHeadersOnly"`
		Conversation []cursorBubble `json:"conversation"`
	}
	if err := json.Unmarshal(raw, &composer); err != nil {
		return Chat{Ref: ref}, errors.New("chats: not a Cursor chat")
	}
	bubbles := composer.Conversation
	if len(composer.Headers) > 0 {
		rows, err := db.Query(`SELECT key, value FROM cursorDiskKV WHERE key LIKE ?`, "bubbleId:"+ref.ID+":%")
		if err != nil {
			return Chat{Ref: ref}, err
		}
		byID := map[string]cursorBubble{}
		for rows.Next() {
			var key string
			var value []byte
			if rows.Scan(&key, &value) != nil {
				continue
			}
			var bb cursorBubble
			if json.Unmarshal(value, &bb) == nil {
				byID[strings.TrimPrefix(key, "bubbleId:"+ref.ID+":")] = bb
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return Chat{Ref: ref}, err
		}
		bubbles = nil
		for _, h := range composer.Headers {
			if bb, ok := byID[h.BubbleID]; ok {
				bubbles = append(bubbles, bb)
			}
		}
	}
	b := newBuilder(ref)
	last := cursorTime(composer.CreatedAt)
	for _, bb := range bubbles {
		at := cursorTime(bb.CreatedAt)
		if at.IsZero() {
			at = last
		}
		last = at
		switch {
		case bb.Type == 1:
			b.say(KindUser, at, bb.Text)
		case bb.Type == 2 && bb.Tool != nil && bb.Tool.Name != "":
			b.say(KindAssistant, at, bb.Text)
			tool, ok := incentruTool(bb.Tool.Name)
			if !ok {
				b.tool(bb.Tool.ToolCallID, bb.Tool.Name, at)
				continue
			}
			args := bb.Tool.RawArgs
			if args == "" {
				args = bb.Tool.Params
			}
			c := b.call(bb.Tool.ToolCallID, tool, rawArgs(json.RawMessage(jsonString(args))), at)
			text, failed := cursorResult(bb.Tool.Result)
			c.answer(text, failed || bb.Tool.Status == "error", at)
		case bb.Type == 2:
			b.say(KindAssistant, at, bb.Text)
		}
	}
	return b.chat, nil
}

func jsonString(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

// cursorResult is the text of a tool's result as Cursor keeps it, and whether it is an error.
func cursorResult(s string) (string, bool) {
	var r struct {
		Content json.RawMessage `json:"content"`
		IsError bool            `json:"isError"`
	}
	if json.Unmarshal([]byte(s), &r) == nil && len(r.Content) > 0 {
		return partsText(r.Content), r.IsError
	}
	return s, false
}
