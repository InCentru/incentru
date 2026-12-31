// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package activity keeps a local log of what AI tools asked this machine to do: which tool, which
// connection and action, whether it was a change, how many values were hidden, the hosts the
// call's connection reaches and the connections hidden values filled in on the call came from. It
// holds names and counts only, never inputs, outputs or values. `incentru mcp` writes it and the
// Client reads it.
package activity

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/chain"
)

// File is the log's name in the state directory.
const File = "activity.log"

// MaxSize is the size at which the log moves to File+".1" and starts afresh.
const MaxSize = 1 << 20

// RevealOrganisation is the Entry.Reveal of a session whose names somebody of the organisation opened.
const RevealOrganisation = "organisation"

// Entry is one call an AI tool made. Its link ties it to the entry before, so a changed entry
// shows (see package chain).
type Entry struct {
	chain.Link
	// TookMS is absent when the duration was not measured.
	TookMS     *int64         `json:"took_ms,omitempty"`
	Restart    *chain.Restart `json:"restart,omitempty"`
	Time       time.Time      `json:"time"`
	Tool       string         `json:"tool"`
	Connection string         `json:"connection,omitempty"`
	Action     string         `json:"action,omitempty"`
	// File is the name of the file the person gave that the call read.
	File   string `json:"file,omitempty"`
	Change bool   `json:"change,omitempty"`
	DryRun bool   `json:"dry_run,omitempty"`
	OK     bool   `json:"ok"`
	// Refused is set when incentru did not run the call because it would have carried values to
	// a connection they did not come from.
	Refused bool `json:"refused,omitempty"`
	Hidden  int  `json:"hidden,omitempty"`
	// Texts is how many of the hidden values are free texts held back whole.
	Texts int `json:"texts,omitempty"`
	// Summaries is how many of those free texts went with a summary a local model wrote.
	Summaries int `json:"summaries,omitempty"`
	// Reveal is set when the person was shown values for real: "session" for an AI session's
	// calls, "chat" for an AI session shown as its chat, "text" for a pasted text filled in,
	// "approval" for a change waiting for approval, "job" for a job an AI tool wrote. With
	// RevealOrganisation somebody of the organisation opened the names of the session Session: Person
	// is who, and Tool their name.
	Reveal string `json:"reveal,omitempty"`
	// Revealed is how many distinct values were shown, never the values.
	Revealed int `json:"revealed,omitempty"`
	// Reach is set on a connection call by a build that records Hosts and Carried, so an entry
	// with both empty is told apart from one written before they were recorded.
	Reach bool `json:"reach,omitempty"`
	// Hosts are the hosts the call's connection reaches; empty with Reach set when it reaches
	// none.
	Hosts []string `json:"hosts,omitempty"`
	// HostsUnknown is set when the connection's connector cannot tell which hosts it reaches.
	HostsUnknown bool `json:"hosts_unknown,omitempty"`
	// Carried are the placeholders filled in (or stopped) on the call whose values came from
	// another connection. Values filled in on the connection they came from are not listed.
	Carried []Carry `json:"carried,omitempty"`
	// Approval is set on a change that waits for a person's approval (approve_changes):
	// "requested" when incentru held it, "approved" or "rejected" when the person decided in the
	// Client, "expired" when nobody decided in time or the approval was not used, and "approved"
	// again on the call that ran it.
	Approval string `json:"approval,omitempty"`
	// ApprovalID is the held change's id.
	ApprovalID string `json:"approval_id,omitempty"`
	// ApprovalBy says who approves: empty for the person in the Client, ApprovalByOrg for an
	// approver of the organisation in InCentru Cloud.
	ApprovalBy string `json:"approval_by,omitempty"`
	// Person is the id of the person whose call it was, where rules say who may do what. RefusedBy
	// says what refused a call incentru did not run: RefusedByRules, or empty for the reasons
	// Refused gives.
	Person    string `json:"person,omitempty"`
	RefusedBy string `json:"refused_by,omitempty"`
	// Session is the id of the AI session the call was made in, as in the session's record (package
	// sessions).
	Session string `json:"session,omitempty"`
	// App and AppKey are set on an entry made at the request of an app paired with the server:
	// the app's name and its key's fingerprint, which tells two apps paired under the same name
	// apart. Both are empty for what was done on the server itself.
	App    string `json:"app,omitempty"`
	AppKey string `json:"app_key,omitempty"`
	// Task, Run and Step are set on a call made by a task run: the task's id, the run's id and
	// the step's id in the run. Undo is set when the call undid that step.
	Task string `json:"task,omitempty"`
	Run  string `json:"run,omitempty"`
	Step string `json:"step,omitempty"`
	Undo bool   `json:"undo,omitempty"`
	// Routine and RoutineRun are set on an entry a routine made: the routine's name and the
	// run's id.
	Routine    string `json:"routine,omitempty"`
	RoutineRun string `json:"routine_run,omitempty"`
}

// ClientTool is the Tool of the entries the Client itself records.
const ClientTool = "incentru Client"

// RoutineTool is the Tool of the entries a routine makes, and of the calls it makes.
const RoutineTool = "incentru routine"

// PreviewTool is the Tool of the reads incentru makes to show a person the values a change
// replaces, before they approve it.
const PreviewTool = "incentru"

// The values of Entry.Approval.
const (
	ApprovalRequested = "requested"
	ApprovalApproved  = "approved"
	ApprovalRejected  = "rejected"
	ApprovalExpired   = "expired"
)

// RefusedByRules is Entry.RefusedBy for a call the rules about who may do what don't allow.
const RefusedByRules = "rules"

// ApprovalByOrg is Entry.ApprovalBy for an approval in InCentru Cloud.
const ApprovalByOrg = "organisation"

// Carry is a group of placeholders filled in on a call with values from other connections.
type Carry struct {
	// From names the connections the values came from.
	From []string `json:"from"`
	// Kind is the values' kind, such as email.
	Kind string `json:"kind"`
	// N is how many placeholders.
	N int `json:"n"`
	// Stopped is set when incentru refused to fill them in.
	Stopped bool `json:"stopped,omitempty"`
}

// Most hosts and carried groups an entry keeps.
const (
	maxHosts   = 8
	maxCarried = 16
)

// Recorder appends entries to the log in Dir.
type Recorder struct {
	Dir string
	mu  sync.Mutex
}

// Record appends e as one JSON line, linked to the line before it.
func (r *Recorder) Record(e Entry) error {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	e.Tool = ToolName(e.Tool)
	e.Connection, e.Action = clip(e.Connection), clip(e.Action)
	e.Approval, e.ApprovalID, e.ApprovalBy = clip(e.Approval), clip(e.ApprovalID), clip(e.ApprovalBy)
	e.App, e.AppKey = clip(e.App), clip(e.AppKey)
	e.Person, e.RefusedBy, e.Session = clip(e.Person), clip(e.RefusedBy), clip(e.Session)
	if len(e.Hosts) > maxHosts {
		e.Hosts = e.Hosts[:maxHosts]
	}
	for i := range e.Hosts {
		e.Hosts[i] = clip(e.Hosts[i])
	}
	if len(e.Carried) > maxCarried {
		e.Carried = e.Carried[:maxCarried]
	}
	for i := range e.Carried {
		c := &e.Carried[i]
		c.Kind = clip(c.Kind)
		if len(c.From) > maxHosts {
			c.From = c.From[:maxHosts]
		}
		for j := range c.From {
			c.From[j] = clip(c.From[j])
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return chain.Append(filepath.Join(r.Dir, File), MaxSize, &e)
}

// ToolName is an AI tool's self-reported name as the log keeps it: printable ASCII, at most 64
// characters, or "unknown".
func ToolName(name string) string {
	if s := clip(name); s != "" {
		return s
	}
	return "unknown"
}

// clip keeps a name the log records short and on one line: printable ASCII, at most 64
// characters. Connection names come from the AI tool's arguments, so they are clipped too.
func clip(name string) string {
	var b strings.Builder
	for _, c := range name {
		if c >= 0x20 && c < 0x7f {
			b.WriteRune(c)
		}
		if b.Len() == 64 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// Read returns the entries in dir's log from since on, oldest first. A line it cannot read is
// skipped; a missing log is no entries.
func Read(dir string, since time.Time) ([]Entry, error) {
	var out []Entry
	for _, name := range []string{File + ".1", File} {
		f, err := os.Open(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 4096), 64<<10)
		for sc.Scan() {
			var e Entry
			if json.Unmarshal(sc.Bytes(), &e) != nil || e.Time.Before(since) {
				continue
			}
			out = append(out, e)
		}
		f.Close()
	}
	return out, nil
}

// Summary is a count of entries.
type Summary struct {
	Requests int `json:"requests"`
	Changes  int `json:"changes"`
	Hidden   int `json:"hidden"`
	Texts    int `json:"texts"`
	// Summaries counts the free texts that went with a local model's summary.
	Summaries int `json:"summaries"`
	// Reveals counts the entries where values were shown for real, and Revealed the values in them.
	// Those entries are not counted as requests or changes.
	Reveals  int           `json:"reveals"`
	Revealed int           `json:"revealed"`
	Tools    []ToolSummary `json:"tools"`
}

// ToolSummary is one AI tool's share of a Summary.
type ToolSummary struct {
	Tool     string    `json:"tool"`
	Requests int       `json:"requests"`
	Changes  int       `json:"changes"`
	Last     time.Time `json:"last"`
}

// Summarise counts entries, per tool too; tools come most recent first.
func Summarise(entries []Entry) Summary {
	s := Summary{Tools: []ToolSummary{}}
	idx := map[string]int{}
	for _, e := range entries {
		if e.Restart != nil {
			continue
		}
		if e.Reveal != "" {
			s.Reveals++
			s.Revealed += e.Revealed
			continue
		}
		s.Requests++
		s.Hidden += e.Hidden
		s.Texts += e.Texts
		s.Summaries += e.Summaries
		i, ok := idx[e.Tool]
		if !ok {
			i = len(s.Tools)
			idx[e.Tool] = i
			s.Tools = append(s.Tools, ToolSummary{Tool: e.Tool})
		}
		t := &s.Tools[i]
		t.Requests++
		if e.Change && !e.DryRun {
			s.Changes++
			t.Changes++
		}
		if e.Time.After(t.Last) {
			t.Last = e.Time
		}
	}
	sort.SliceStable(s.Tools, func(a, b int) bool { return s.Tools[a].Last.After(s.Tools[b].Last) })
	return s
}

// Describe says what one line of the log records, for a person checking it: its time, tool,
// connection and action. Names and counts only.
func Describe(line []byte) string {
	var e Entry
	if json.Unmarshal(line, &e) != nil {
		return "a line that cannot be read"
	}
	parts := []string{e.Time.UTC().Format("2006-01-02 15:04 UTC"), e.Tool}
	switch {
	case e.Restart != nil:
		parts = append(parts, e.Restart.String())
	case e.Reveal != "":
		parts = append(parts, "reveal")
	default:
		if what := strings.TrimSpace(e.Connection + " " + e.Action); what != "" {
			parts = append(parts, what)
		}
		if e.Approval != "" && e.ApprovalBy != "" {
			parts = append(parts, "approval "+e.Approval+" in InCentru Cloud")
		} else if e.Approval != "" {
			parts = append(parts, "approval "+e.Approval)
		}
	}
	return strings.Join(parts, ", ")
}

// LastTool is the Tool of the most recent entry in dir's log that an AI tool made, or "" when
// there is none. It reads only the end of the log.
func LastTool(dir string) string {
	last := ""
	scanTail(dir, 64<<10, func(e Entry) bool {
		if byAI(e) && e.Tool != "unknown" {
			last = e.Tool
		}
		return true
	})
	return last
}

// UsedByAI says an entry near the end of dir's log was made by an AI tool, named or not, rather
// than by the person in the Client, a routine or a preview. It reads at most the last megabyte.
func UsedByAI(dir string) bool {
	used := false
	scanTail(dir, 1<<20, func(e Entry) bool {
		used = byAI(e)
		return !used
	})
	return used
}

// byAI says e was made by an AI tool.
func byAI(e Entry) bool {
	return e.Tool != "" && e.Tool != ClientTool && e.Tool != PreviewTool && e.Tool != RoutineTool && e.Reveal == ""
}

// scanTail reads the entries in the last tail bytes of dir's log, in order, while each returns true.
func scanTail(dir string, tail int64, each func(Entry) bool) {
	f, err := os.Open(filepath.Join(dir, File))
	if err != nil {
		return
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > tail {
		if _, err := f.Seek(fi.Size()-tail, io.SeekStart); err != nil {
			return
		}
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && !each(e) {
			return
		}
	}
}

// Recent reads just the end of the current log for a live view, newest first.
func Recent(dir string, n int) []Entry {
	var entries []Entry
	scanTail(dir, 64<<10, func(e Entry) bool {
		entries = append(entries, e)
		return true
	})
	slices.Reverse(entries)
	return entries[:min(n, len(entries))]
}
