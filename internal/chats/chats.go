// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package chats reads the chat files an AI tool keeps on this machine, so the Client can show an
// AI session as the chat it was: the person's messages, the AI's replies and its incentru calls,
// with the real values filled in.
//
// Each AI tool that keeps its chats in files is one Source. A source only reads: it never changes
// a chat file, and nothing it reads is sent anywhere. Which chat belongs to which incentru session
// is decided by the incentru calls in it (see Find); when that is not certain, no chat is shown.
package chats

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/aitools"
)

// Message kinds.
const (
	// KindUser is a message the person wrote.
	KindUser = "user"
	// KindAssistant is a reply the AI wrote.
	KindAssistant = "assistant"
	// KindCall is a call to incentru; Message.Call is its index in Chat.Calls.
	KindCall = "call"
	// KindTool is the AI using another tool; only its name is kept.
	KindTool = "tool"
)

// Source reads the chat files of one AI tool.
type Source interface {
	// Key names the source in the settings and the Client's API, such as "claude-code".
	Key() string
	// Name is the AI tool's name as people know it, such as "Claude Code".
	Name() string
	// For reports whether this source reads the chats of an AI session whose MCP client calls
	// itself aiTool.
	For(aiTool string) bool
	// Where is the folder the source reads.
	Where(getenv func(string) string) (string, error)
	// Chats lists the chats changed at or after since.
	Chats(getenv func(string) string, since time.Time) ([]Ref, error)
	// Read reads one chat. A chat that is not one of this tool gives an error.
	Read(ref Ref) (Chat, error)
}

// Ref names one chat: the file that holds it and, for a file that holds several chats such as a
// database, which one.
type Ref struct {
	Path string
	ID   string
}

// String is how the Client names where a chat came from.
func (r Ref) String() string {
	if r.ID == "" {
		return r.Path
	}
	return r.Path + " (chat " + r.ID + ")"
}

// Sources are the AI tools whose chats can be read.
var Sources = []Source{ClaudeCode{}, Codex{}, Gemini{}, VSCode{}, Cursor{}}

// SourceFor returns the source that reads the chats of aiTool, or nil.
func SourceFor(aiTool string) Source {
	for _, s := range Sources {
		if s.For(aiTool) {
			return s
		}
	}
	return nil
}

// SourceByKey returns the source called key, or nil.
func SourceByKey(key string) Source {
	for _, s := range Sources {
		if s.Key() == key {
			return s
		}
	}
	return nil
}

// Chat is one chat: its messages in order, and the incentru calls among them.
type Chat struct {
	Ref      Ref
	Messages []Message
	Calls    []Call
}

// Message is one entry of a chat.
type Message struct {
	Kind string
	Time time.Time
	// Text is the message, for KindUser and KindAssistant.
	Text string
	// Call indexes Chat.Calls, for KindCall.
	Call int
	// Name is the other tool's name, for KindTool.
	Name string
}

// Call is a call the AI made to incentru, as the chat file has it.
type Call struct {
	// Tool is incentru's name for the tool, without the AI tool's prefix.
	Tool string
	// Args is the call's arguments as the AI sent them.
	Args json.RawMessage
	// Result is the text the AI got back.
	Result  string
	IsError bool
	// Time is when the answer came, or when the call was made when there was no answer.
	Time time.Time
	// LinkSession and LinkN are the Client link in the answer, when it has one: the session and
	// line the call was kept as.
	LinkSession string
	LinkN       int
}

var linkRE = regexp.MustCompile(`#sessions/([a-z2-7]{8})/([0-9]+)`)

// link finds the Client's session link in an answer.
func link(text string) (string, int) {
	m := linkRE.FindStringSubmatch(text)
	if m == nil {
		return "", 0
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0
	}
	return m[1], n
}

// maxFile is the largest chat file read whole; a larger one is not read.
const maxFile = 256 << 20

// readFile reads a chat file kept as one document, up to maxFile.
func readFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxFile {
		return nil, errors.New("chats: the chat file is too large to read")
	}
	return os.ReadFile(path)
}

// maxRecord is the longest line of a chat file that is read; longer ones are skipped.
const maxRecord = 16 << 20

// eachLine calls fn with each line of r, skipping lines longer than maxRecord.
func eachLine(r io.Reader, fn func([]byte)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte
	tooLong := false
	for {
		part, err := br.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(part) > maxRecord {
				tooLong, buf = true, buf[:0]
			} else {
				buf = append(buf, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if !tooLong && len(bytes.TrimSpace(buf)) > 0 {
			fn(buf)
		}
		buf, tooLong = buf[:0], false
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// contains reports whether the file at path holds marker, reading it in pieces.
func contains(path string, marker []byte) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, 256<<10)
	keep := len(marker) - 1
	n0 := 0
	for {
		n, err := f.Read(buf[n0:])
		if bytes.Contains(buf[:n0+n], marker) {
			return true, nil
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		end := n0 + n
		if end > keep {
			copy(buf, buf[end-keep:end])
			n0 = keep
		} else {
			n0 = end
		}
	}
}

// Cache keeps the chats read, so a file is read again only when it changed.
type Cache struct {
	mu sync.Mutex
	m  map[string]cached
}

type cached struct {
	stamp string
	chat  Chat
	err   error
}

// stamp tells whether a chat's file changed: its size and time, and those of a database's
// write-ahead log next to it.
func stamp(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	out := strconv.FormatInt(st.Size(), 10) + "/" + strconv.FormatInt(st.ModTime().UnixNano(), 10)
	if wal, err := os.Stat(path + "-wal"); err == nil {
		out += "/" + strconv.FormatInt(wal.Size(), 10) + "/" + strconv.FormatInt(wal.ModTime().UnixNano(), 10)
	}
	return out, nil
}

// maxCached is how many chat files the cache holds.
const maxCached = 64

// Read reads ref with src, or returns what it read before when the file did not change since.
func (c *Cache) Read(src Source, ref Ref) (Chat, error) {
	st, err := stamp(ref.Path)
	if err != nil {
		return Chat{}, err
	}
	key := src.Key() + "\x00" + ref.Path + "\x00" + ref.ID
	c.mu.Lock()
	if e, ok := c.m[key]; ok && e.stamp == st {
		c.mu.Unlock()
		return e.chat, e.err
	}
	c.mu.Unlock()
	chat, err := src.Read(ref)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]cached{}
	}
	if len(c.m) >= maxCached {
		for k := range c.m {
			delete(c.m, k)
			if len(c.m) < maxCached {
				break
			}
		}
	}
	c.m[key] = cached{stamp: st, chat: chat, err: err}
	return chat, err
}

// Len is how many chat files the cache holds.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}

// changedFiles are the regular files among paths changed at or after since, as chats.
func changedFiles(paths []string, since time.Time) []Ref {
	var out []Ref
	for _, path := range paths {
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || st.ModTime().Before(since) {
			continue
		}
		out = append(out, Ref{Path: path})
	}
	return out
}

// incentruTool returns incentru's name for a tool from the name an AI tool gives it, which puts
// the MCP server's name in front: mcp__incentru__search, mcp_incentru_search, mcp-incentru-search
// or incentru__search.
func incentruTool(name string) (string, bool) {
	for _, p := range []string{"mcp__" + aitools.Name + "__", "mcp_" + aitools.Name + "_", "mcp-" + aitools.Name + "-", aitools.Name + "__"} {
		if rest, ok := strings.CutPrefix(name, p); ok && rest != "" {
			return rest, true
		}
	}
	return "", false
}

// rawArgs is a call's arguments as JSON: an object as it is, or a string that holds one.
func rawArgs(raw json.RawMessage) json.RawMessage {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if json.Valid([]byte(s)) {
			return json.RawMessage(s)
		}
		return nil
	}
	return raw
}

// partsText is the text of an MCP result's or a message's content: a string, or the text of a
// list of parts.
func partsText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		var one struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &one) == nil {
			return one.Text
		}
		return ""
	}
	var texts []string
	for _, p := range parts {
		if p.Type == "" || p.Type == "text" || p.Type == "input_text" || p.Type == "output_text" {
			if p.Text != "" {
				texts = append(texts, p.Text)
			}
		}
	}
	return strings.Join(texts, "\n")
}

// builder collects a chat's messages and calls as a reader finds them.
type builder struct {
	chat  Chat
	calls map[string]int // a call's id → its index in chat.Calls
	tools map[string]bool
}

func newBuilder(ref Ref) *builder {
	return &builder{chat: Chat{Ref: ref}, calls: map[string]int{}, tools: map[string]bool{}}
}

func (b *builder) say(kind string, at time.Time, text string) {
	if strings.TrimSpace(text) != "" {
		b.chat.Messages = append(b.chat.Messages, Message{Kind: kind, Time: at, Text: text})
	}
}

// tool notes the AI using another tool, once per call id.
func (b *builder) tool(id, name string, at time.Time) {
	if id != "" {
		if b.tools[id] {
			return
		}
		b.tools[id] = true
	}
	b.chat.Messages = append(b.chat.Messages, Message{Kind: KindTool, Time: at, Name: name})
}

// call notes a call to incentru, once per call id, and returns it.
func (b *builder) call(id, tool string, args json.RawMessage, at time.Time) *Call {
	if i, ok := b.calls[id]; ok && id != "" {
		c := &b.chat.Calls[i]
		if len(c.Args) == 0 {
			c.Args = args
		}
		return c
	}
	i := len(b.chat.Calls)
	if id != "" {
		b.calls[id] = i
	}
	b.chat.Messages = append(b.chat.Messages, Message{Kind: KindCall, Time: at, Call: i})
	b.chat.Calls = append(b.chat.Calls, Call{Tool: tool, Args: args, Time: at})
	return &b.chat.Calls[i]
}

// answer sets a call's answer.
func (c *Call) answer(text string, isError bool, at time.Time) {
	c.Result, c.IsError = text, isError
	if !at.IsZero() {
		c.Time = at
	}
	c.LinkSession, c.LinkN = link(text)
}
