// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package siem turns activity log lines into events a SIEM reads, and sends them to a file, a
// stream or a syslog server. The events hold what the log holds: names and counts, never values.
package siem

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/version"
)

// Format is how an event is written.
type Format string

// The formats.
const (
	// JSONL is the log line itself, byte for byte, so the chain can be checked again from the
	// exported lines. Alerts are JSON objects with an "alert" field.
	JSONL Format = "jsonl"
	// CEF is ArcSight Common Event Format, one event per line.
	CEF Format = "cef"
)

// ParseFormat reads a --format value.
func ParseFormat(s string) (Format, error) {
	switch f := Format(strings.ToLower(s)); f {
	case JSONL, CEF:
		return f, nil
	}
	return "", fmt.Errorf("unknown format %q: use jsonl or cef", s)
}

// Event is one event ready to send.
type Event struct {
	// Data is the event as the format writes it, without a newline.
	Data []byte
	// Severity is the event's CEF severity, 0 (lowest) to 10, whatever the format.
	Severity int
	// Time is when the logged call happened, or when an alert was raised.
	Time time.Time
	// MsgID is the syslog MSGID: "activity" for an entry, "chain" for an alert.
	MsgID string
}

// Kind is a class of entry, with the CEF Signature ID, name and severity it gets.
type Kind struct {
	ID       string
	Name     string
	Severity int
}

// Kinds are the classes of entry, in the order an entry is matched against them: the first that
// fits is used. Approval entries get the ID "approval-" followed by the approval's state.
var Kinds = []Kind{
	{"refused", "Call refused", 7},
	{"reveal", "Values shown to a person", 6},
	{"approval", "Change approval", 4},
	{"change", "Change", 5},
	{"call", "Call", 2},
}

// Unreadable is the kind of a line that is not a readable entry.
var Unreadable = Kind{"unreadable", "Line cannot be read", 5}

// ChainAlert is the kind of an alert raised when the log does not follow on.
var ChainAlert = Kind{"chain-broken", "Activity log does not follow on", 9}

// kindOf classifies an entry.
func kindOf(e *activity.Entry) Kind {
	var k Kind
	switch {
	case e.Restart != nil:
		return Kind{"log-start", "New activity log", 4}
	case e.Refused:
		k = Kinds[0]
	case e.Reveal != "":
		k = Kinds[1]
	case e.Approval != "":
		k = Kinds[2]
		state := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r == '-' {
				return r
			}
			return -1
		}, strings.ToLower(e.Approval))
		k.ID += "-" + state
		k.Name += " " + state
	case e.Change && !e.DryRun:
		k = Kinds[3]
	default:
		k = Kinds[4]
	}
	return k
}

// Entry turns one log line into an event. host names this machine in CEF; JSON lines are left as
// they are.
func (f Format) Entry(line []byte, host string) Event {
	var e activity.Entry
	if json.Unmarshal(line, &e) != nil {
		var l chain.Link
		_ = json.Unmarshal(line, &l) // the seq, when that much can be read
		ev := Event{Data: line, Severity: Unreadable.Severity, Time: time.Now(), MsgID: "activity"}
		if f == CEF {
			ext := &extension{}
			ext.add("rt", strconv.FormatInt(ev.Time.UnixMilli(), 10))
			ext.add("dvchost", host)
			if l.Seq > 0 {
				ext.label("cn1", "seq", strconv.FormatUint(l.Seq, 10))
			}
			ext.label("cs4", "hash", chain.Hash(line))
			ev.Data = cef(Unreadable, ext)
		}
		return ev
	}
	k := kindOf(&e)
	t := e.Time
	if t.IsZero() {
		t = time.Now()
	}
	ev := Event{Data: line, Severity: k.Severity, Time: t, MsgID: "activity"}
	if f != CEF {
		return ev
	}
	ext := &extension{}
	ext.add("rt", strconv.FormatInt(t.UnixMilli(), 10))
	ext.add("dvchost", host)
	ext.label("cs1", "tool", e.Tool)
	ext.label("cs2", "connection", e.Connection)
	if e.Restart != nil {
		ext.add("act", e.Restart.String())
	} else {
		ext.add("act", e.Action)
	}
	outcome := "success"
	if e.Refused {
		outcome = "refused"
	} else if !e.OK {
		outcome = "failure"
	}
	ext.add("outcome", outcome)
	if e.DryRun {
		ext.add("cat", "dry-run")
	}
	if e.Seq > 0 {
		ext.label("cn1", "seq", strconv.FormatUint(e.Seq, 10))
	}
	ext.label("cs3", "prev", e.Prev)
	ext.label("cs4", "hash", chain.Hash(line))
	if e.Hidden > 0 {
		ext.label("cn2", "hidden", strconv.Itoa(e.Hidden))
	}
	if e.Revealed > 0 {
		ext.label("cn3", "revealed", strconv.Itoa(e.Revealed))
	}
	ext.label("cs5", "hosts", strings.Join(e.Hosts, ","))
	ext.label("cs6", "approval", e.Approval)
	ext.add("externalId", e.ApprovalID)
	// The app paired with the server that asked for the entry's call or decision.
	ext.add("suser", e.App)
	ext.add("suid", e.AppKey)
	ext.add("requestContext", e.Session)
	var from []string
	seen := map[string]bool{}
	for _, c := range e.Carried {
		for _, name := range c.From {
			if !seen[name] {
				seen[name] = true
				from = append(from, name)
			}
		}
	}
	sort.Strings(from)
	ext.label("flexString1", "carried_from", strings.Join(from, ","))
	ext.label("flexString2", "reveal", e.Reveal)
	ev.Data = cef(k, ext)
	return ev
}

// Alert is raised when the log does not follow on from what was read or sent before.
type Alert struct {
	// Seq is the entry the alert is about, 0 when it is about a line without a number or the
	// log as a whole.
	Seq uint64
	// After is the last entry that was read or sent before it, 0 when there is none.
	After uint64
	// Problem says what does not fit, as a sentence that follows "entry N".
	Problem string
}

// String says in words what does not fit.
func (a Alert) String() string {
	if a.Seq == 0 {
		return a.Problem
	}
	return fmt.Sprintf("entry %d %s", a.Seq, a.Problem)
}

// Alert turns an alert into an event.
func (f Format) Alert(a Alert, host string) Event {
	now := time.Now()
	ev := Event{Severity: ChainAlert.Severity, Time: now, MsgID: "chain"}
	if f == CEF {
		ext := &extension{}
		ext.add("rt", strconv.FormatInt(now.UnixMilli(), 10))
		ext.add("dvchost", host)
		ext.add("msg", a.String())
		if a.Seq > 0 {
			ext.label("cn1", "seq", strconv.FormatUint(a.Seq, 10))
		}
		if a.After > 0 {
			ext.label("cn2", "after", strconv.FormatUint(a.After, 10))
		}
		ev.Data = cef(ChainAlert, ext)
		return ev
	}
	ev.Data, _ = json.Marshal(struct {
		Alert   string    `json:"alert"`
		Time    time.Time `json:"time"`
		Host    string    `json:"host,omitempty"`
		Seq     uint64    `json:"seq,omitempty"`
		After   uint64    `json:"after,omitempty"`
		Problem string    `json:"problem"`
	}{"chain", now.UTC(), host, a.Seq, a.After, a.String()})
	return ev
}

// cef writes a CEF line.
func cef(k Kind, ext *extension) []byte {
	var b strings.Builder
	b.WriteString("CEF:0")
	for _, f := range []string{"InCentru", "incentru", version.Version, k.ID, k.Name, strconv.Itoa(k.Severity)} {
		b.WriteByte('|')
		b.WriteString(cefHeader.Replace(f))
	}
	b.WriteByte('|')
	b.WriteString(ext.String())
	return []byte(b.String())
}

var (
	cefHeader = strings.NewReplacer(`\`, `\\`, `|`, `\|`, "\r", " ", "\n", " ")
	cefValue  = strings.NewReplacer(`\`, `\\`, `=`, `\=`, "\r", `\r`, "\n", `\n`)
)

// extension collects CEF extension pairs; empty values are left out.
type extension struct{ pairs []string }

func (x *extension) add(key, value string) {
	if value != "" {
		x.pairs = append(x.pairs, key+"="+cefValue.Replace(value))
	}
}

// label adds a custom field with its label.
func (x *extension) label(key, label, value string) {
	if value != "" {
		x.add(key+"Label", label)
		x.add(key, value)
	}
}

func (x *extension) String() string { return strings.Join(x.pairs, " ") }
