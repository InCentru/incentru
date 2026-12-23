// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package reveal keeps what an AI session worked on, so the person at this machine can read it in
// the Client with the real values filled in, while the AI tool only ever sees placeholders.
//
// Each `incentru mcp` process is one session with a random id. Every call whose input or answer
// holds a placeholder is kept as one line: the call as the AI tool sent it and the answer it got
// (both with placeholders), plus the values behind exactly the placeholders in that line. Each
// line is sealed under the machine's local key and bound to its session, so a line cannot be read
// without the key or moved into another session. Lines are kept in segment files under
// <state>/reveal/<id>/ and expire after the keep time: clearing is deleting files.
package reveal

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the directory under the state directory that holds the sessions.
const Dir = "reveal"

// The kinds of line.
const (
	// KindCall is a tool call and its answer.
	KindCall = "call"
	// KindShown is a text the AI tool asked to show the user.
	KindShown = "shown"
)

// Caps on what one line keeps; longer parts are cut, with a note.
const (
	MaxInput  = 16 << 10
	MaxOutput = 32 << 10
	maxLine   = 256 << 10
)

// segmentSpan is the longest a segment file is written to; a shorter keep time shortens it, so
// expired lines leave with their file soon after they expire.
const segmentSpan = time.Hour

var validID = regexp.MustCompile(`^[a-z2-7]{8}$`)

// ValidID reports whether id has the shape of a session id. Check it before using an id from
// outside in a path.
func ValidID(id string) bool { return validID.MatchString(id) }

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func newID() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return strings.ToLower(idEncoding.EncodeToString(b))
}

// Line is one kept call, or one text the AI tool asked to show the user.
type Line struct {
	N          int       `json:"n"`
	Time       time.Time `json:"time"`
	AITool     string    `json:"ai_tool,omitempty"`
	Kind       string    `json:"kind"`
	Tool       string    `json:"tool"`
	Connection string    `json:"connection,omitempty"`
	Action     string    `json:"action,omitempty"`
	Change     bool      `json:"change,omitempty"`
	DryRun     bool      `json:"dry_run,omitempty"`
	OK         bool      `json:"ok"`
	Title      string    `json:"title,omitempty"`
	// Input is the call's input as the AI tool sent it, with placeholders.
	Input string `json:"input,omitempty"`
	// Output is the answer the AI tool got, or the text it asked to show, with placeholders.
	Output string `json:"output,omitempty"`
	// Detail is the target system's own text about a failure, held back from the AI tool, with
	// placeholders.
	Detail string `json:"detail,omitempty"`
	// Refused is set when incentru refused the call (a lock, a policy, an unknown connection).
	Refused bool `json:"refused,omitempty"`
	// Approval is how the call met an approval: requested (held until someone decides), or approved
	// (it ran under one).
	Approval   string `json:"approval,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	// ReadOutside lists the lines of the session's calls that read text from a connection holding
	// outside content, on a change that waits for approval because of them.
	ReadOutside []int `json:"read_outside,omitempty"`
	// Values holds the real values behind the placeholders in Input, Output and Detail, and no
	// others.
	Values map[string]any `json:"values,omitempty"`
	// Fields counts, by field name, what the AI tool got of the values the call read: names and
	// counts only, at most MaxFields of them.
	Fields []FieldCount `json:"fields,omitempty"`
	// The sizes of the session's texts since the line before, in characters: what its calls read
	// from the systems, what the AI tool got as answers, and what it got of incentru's instructions
	// and tool list.
	ReadChars  int `json:"read_chars,omitempty"`
	SentChars  int `json:"sent_chars,omitempty"`
	StartChars int `json:"start_chars,omitempty"`
}

// MaxFields is the most fields a line counts.
const MaxFields = 200

// FieldCount is what the AI tool got of one field's values in one call.
type FieldCount struct {
	Field       string `json:"field"`
	Shown       int    `json:"shown,omitempty"`
	Hidden      int    `json:"hidden,omitempty"`
	LeftOut     int    `json:"left_out,omitempty"`
	NamesHidden int    `json:"names_hidden,omitempty"`
	Summarised  int    `json:"summarised,omitempty"`
	HeldWhole   int    `json:"held_whole,omitempty"`
	// Looks counts the values shown as read that look personal, by kind (email, phone, iban,
	// national_id).
	Looks map[string]int `json:"looks,omitempty"`
}

// Session is one AI session: an `incentru mcp` process.
type Session struct {
	ID      string    `json:"id"`
	AITool  string    `json:"ai_tool"`
	Started time.Time `json:"started"`
	Last    time.Time `json:"last"`
	Calls   int       `json:"calls"`
	// Connections are the connections the session used, in the order it first used them.
	Connections []string `json:"connections,omitempty"`
	// Lines is filled in by Open, oldest first.
	Lines []Line `json:"lines,omitempty"`
}

// Writer adds lines to one session.
type Writer struct {
	root string
	id   string
	env  *secrets.Envelope
	keep time.Duration
	now  func() time.Time

	mu       sync.Mutex
	n        int
	segStart time.Time
	segPath  string
}

// New starts a session under stateDir. Lines are sealed with env and kept for keep.
func New(stateDir string, env *secrets.Envelope, keep time.Duration, now func() time.Time) (*Writer, error) {
	if env == nil {
		return nil, errors.New("reveal: no key to encrypt with")
	}
	if keep <= 0 {
		return nil, errors.New("reveal: nothing is kept")
	}
	if now == nil {
		now = time.Now
	}
	root := filepath.Join(stateDir, Dir)
	for range 10 {
		id := newID()
		if _, err := os.Stat(filepath.Join(root, id)); errors.Is(err, fs.ErrNotExist) {
			return &Writer{root: root, id: id, env: env, keep: keep, now: now}, nil
		}
	}
	return nil, errors.New("reveal: could not pick a session id")
}

// ID is the session's id.
func (w *Writer) ID() string { return w.id }

func binding(id string) string { return "incentru-reveal:" + id }

// Add seals l into the session and returns its number. Input and Output are cut to their caps,
// and Values is narrowed to the placeholders left in them.
func (w *Writer) Add(l Line) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	l.N, l.Time = w.n+1, now.UTC()
	l.Input = cutText(l.Input, MaxInput)
	l.Output = cutText(l.Output, MaxOutput)
	l.Detail = cutText(l.Detail, MaxOutput)
	l.Values = narrow(l.Values, l.Input+"\n"+l.Output+"\n"+l.Detail)
	raw, err := marshal(l)
	if err != nil {
		return 0, err
	}
	if len(raw) > maxLine {
		l.Output = "(this answer was too long to keep)"
		l.Values = narrow(l.Values, l.Input+"\n"+l.Detail)
		if raw, err = marshal(l); err != nil {
			return 0, err
		}
	}
	if len(raw) > maxLine {
		return 0, errors.New("reveal: the call is too long to keep")
	}
	ref, err := w.env.Put(binding(w.id), string(raw))
	if err != nil {
		return 0, err
	}
	span := min(segmentSpan, w.keep/2)
	if w.segPath == "" || now.Sub(w.segStart) > span {
		w.segStart = now
		w.segPath = filepath.Join(w.root, w.id, strconv.FormatInt(now.UnixNano(), 10)+".log")
	}
	if err := os.MkdirAll(filepath.Dir(w.segPath), 0o700); err != nil {
		return 0, err
	}
	// Opened and closed for each line, so a clear from the Client can delete the file at once.
	f, err := os.OpenFile(w.segPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return 0, err
	}
	_, werr := f.WriteString(ref + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return 0, werr
	}
	w.n = l.N
	return l.N, nil
}

func marshal(l Line) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(l); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := s[:n]
	for len(cut) > 0 && !utf8Start(cut[len(cut)-1]) {
		cut = cut[:len(cut)-1]
	}
	if len(cut) > 0 && cut[len(cut)-1] >= 0x80 {
		cut = cut[:len(cut)-1]
	}
	return cut + fmt.Sprintf("\n(cut: %d more bytes not kept)", len(s)-len(cut))
}

func utf8Start(b byte) bool { return b < 0x80 || b >= 0xC0 }

func narrow(values map[string]any, text string) map[string]any {
	out := map[string]any{}
	for _, tok := range masking.Tokens(text) {
		if v, ok := values[tok]; ok {
			out[tok] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Fill returns text with the placeholders that values knows filled in, how many distinct ones it
// filled, and the ones it does not know. A text that is JSON comes back indented.
func Fill(text string, values map[string]any) (out string, filled int, unknown []string) {
	tokens := masking.Tokens(text)
	for _, tok := range tokens {
		if _, ok := values[tok]; ok {
			filled++
		} else {
			unknown = append(unknown, tok)
		}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return text, 0, tokens
	}
	t, err := masking.ParseTable(raw)
	if err != nil {
		return text, 0, tokens
	}
	trimmed := strings.TrimSpace(text)
	if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		var v any
		if dec.Decode(&v) == nil {
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if enc.Encode(t.Reveal(v)) == nil {
				return strings.TrimSuffix(b.String(), "\n"), filled, unknown
			}
		}
	}
	return fmt.Sprint(t.Reveal(text)), filled, unknown
}

// List returns the sessions under stateDir, the most recently active first, without their lines.
// It deletes what has expired on the way.
func List(stateDir string, env *secrets.Envelope, keep time.Duration, now func() time.Time) ([]Session, error) {
	if now == nil {
		now = time.Now
	}
	if err := Sweep(stateDir, keep, now); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(stateDir, Dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		s, err := Open(stateDir, e.Name(), env, keep, now)
		if err != nil || s.Calls == 0 {
			continue
		}
		s.Lines = nil
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out, nil
}

// ErrNoSession is returned by Open for a session that is not kept.
var ErrNoSession = errors.New("no such AI session")

// Open returns a session with its lines. Lines older than keep, and lines that do not open under
// env as this session's, are left out.
func Open(stateDir, id string, env *secrets.Envelope, keep time.Duration, now func() time.Time) (Session, error) {
	if !ValidID(id) {
		return Session{}, ErrNoSession
	}
	if now == nil {
		now = time.Now
	}
	dir := filepath.Join(stateDir, Dir, id)
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, err
	}
	oldest := now().Add(-keep)
	s := Session{ID: id}
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".log") {
			continue
		}
		lines, err := readSegment(filepath.Join(dir, f.Name()), id, env)
		if err != nil {
			continue
		}
		for _, l := range lines {
			if l.Time.Before(oldest) {
				continue
			}
			s.Lines = append(s.Lines, l)
		}
	}
	if len(s.Lines) == 0 {
		return Session{}, ErrNoSession
	}
	sort.SliceStable(s.Lines, func(i, j int) bool { return s.Lines[i].N < s.Lines[j].N })
	s.Calls = len(s.Lines)
	s.Started, s.Last = s.Lines[0].Time, s.Lines[len(s.Lines)-1].Time
	seen := map[string]bool{}
	for _, l := range s.Lines {
		if s.AITool == "" && l.AITool != "" {
			s.AITool = l.AITool
		}
		if l.Connection != "" && !seen[l.Connection] {
			seen[l.Connection] = true
			s.Connections = append(s.Connections, l.Connection)
		}
	}
	return s, nil
}

func readSegment(path, id string, env *secrets.Envelope) ([]Line, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	var out []Line
	for sc.Scan() {
		ref := strings.TrimSpace(sc.Text())
		if ref == "" {
			continue
		}
		name, value, err := env.Get(ref)
		if err != nil || name != binding(id) {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(value))
		dec.UseNumber()
		var l Line
		if dec.Decode(&l) != nil {
			continue
		}
		out = append(out, l)
	}
	return out, sc.Err()
}

// Clear deletes one session, or every session when id is "".
func Clear(stateDir, id string) error {
	if id == "" {
		return os.RemoveAll(filepath.Join(stateDir, Dir))
	}
	if !ValidID(id) {
		return ErrNoSession
	}
	return os.RemoveAll(filepath.Join(stateDir, Dir, id))
}

// Sweep deletes the segment files last written more than keep ago, and the sessions left empty.
// A keep of zero or less deletes everything.
func Sweep(stateDir string, keep time.Duration, now func() time.Time) error {
	if keep <= 0 {
		return Clear(stateDir, "")
	}
	if now == nil {
		now = time.Now
	}
	root := filepath.Join(stateDir, Dir)
	sessions, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	oldest := now().Add(-keep)
	for _, s := range sessions {
		if !s.IsDir() {
			continue
		}
		dir := filepath.Join(root, s.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		left := 0
		for _, f := range files {
			info, err := f.Info()
			if err == nil && !f.IsDir() && info.ModTime().Before(oldest) {
				if os.Remove(filepath.Join(dir, f.Name())) == nil {
					continue
				}
			}
			left++
		}
		if left == 0 {
			_ = os.Remove(dir)
		}
	}
	return nil
}
