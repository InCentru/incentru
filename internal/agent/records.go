// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/hex"
	"os"
	"time"

	"github.com/InCentru/incentru/internal/chain"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/records"
)

const (
	headSoonest = time.Minute // a record that grew is reported at most this often
	headLatest  = time.Hour   // and every record at least this often
)

// headTracker is what the agent knows of one record's reports; Agent.mu guards it.
type headTracker struct {
	seen   [2]fileStamp // the record's file and its moved file, when last reported
	sentAt time.Time
	// prev is the head the organisation holds: the one this agent last reported, or the one
	// Welcome named.
	prev chain.Head
}

type fileStamp struct {
	size  int64
	mtime time.Time
}

func stamp(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{info.Size(), info.ModTime()}
}

// headTrackerLocked returns the tracker for a record, making it; a.mu is held.
func (a *Agent) headTrackerLocked(name string) *headTracker {
	if a.heads == nil {
		a.heads = map[string]*headTracker{}
	}
	t := a.heads[name]
	if t == nil {
		t = &headTracker{}
		a.heads[name] = t
	}
	return t
}

// takeRecordHeads keeps the heads a Welcome names as the ones the organisation holds. A record
// Welcome names no head for keeps the one this agent last reported.
func (a *Agent) takeRecordHeads(heads []*agentv2.RecordHead) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, h := range heads {
		if h.GetSeq() == 0 {
			continue
		}
		a.headTrackerLocked(h.GetRecord()).prev = chain.Head{Seq: h.GetSeq(), Hash: hex.EncodeToString(h.GetHash())}
	}
}

// maybeSendRecordHeads reports the head of each record: always when force is set (a Welcome),
// when the record grew and headSoonest has passed since the last report, and once headLatest
// has passed in any case.
func (a *Agent) maybeSendRecordHeads(now time.Time, force bool) {
	if a.cfg.StateDir == "" {
		return
	}
	for _, rec := range records.All {
		path := rec.Path(a.cfg.StateDir)
		seen := [2]fileStamp{stamp(path), stamp(path + ".1")}
		a.mu.Lock()
		t := a.headTrackerLocked(rec.Name)
		since := now.Sub(t.sentAt)
		if !force && !(seen != t.seen && since >= headSoonest) && since < headLatest {
			a.mu.Unlock()
			continue
		}
		prev := t.prev
		a.mu.Unlock()

		m, head, ok := a.recordHead(rec, prev, now)
		if !ok {
			continue
		}
		if !a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_RecordHead{RecordHead: m}}) {
			// Not sent: the organisation still holds prev. Try again once headSoonest has passed.
			a.mu.Lock()
			t.seen, t.sentAt = [2]fileStamp{}, now
			a.mu.Unlock()
			continue
		}
		a.mu.Lock()
		t.seen, t.sentAt = seen, now
		if head.Seq > 0 {
			t.prev = head
		}
		a.mu.Unlock()
	}
}

// recordHead checks a record and builds its RecordHead, naming prev, the head the organisation
// holds. It logs a warning, names only, when the record no longer holds that head.
func (a *Agent) recordHead(rec records.Record, prev chain.Head, now time.Time) (*agentv2.RecordHead, chain.Head, bool) {
	rep, err := records.Check(a.cfg.StateDir, rec)
	if err != nil {
		a.log.Warn("the record cannot be checked", "record", rec.Name, "problem", err)
		return nil, chain.Head{}, false
	}
	m := &agentv2.RecordHead{Record: rec.Name, Seq: rep.Head.Seq, Hash: hexBytes(rep.Head.Hash),
		AtUnixMs: uint64(now.UnixMilli()), First: rep.First}
	if b := rep.Break; b != nil {
		m.BrokenAt = b.Seq
		if b.Seq == 0 {
			m.BrokenAt = b.After + 1
		}
		a.log.Warn("an entry of the record does not follow the one before it", "record", rec.Name, "entry", m.BrokenAt)
	}
	if prev.Seq > 0 {
		m.PreviousSeq = prev.Seq
		hash, held, err := chain.HashAt(rec.Path(a.cfg.StateDir), prev.Seq)
		if err != nil {
			a.log.Warn("the record cannot be checked", "record", rec.Name, "problem", err)
			return nil, chain.Head{}, false
		}
		if held {
			m.PreviousHash = hexBytes(hash)
		}
		switch {
		case held && hash != prev.Hash:
			a.log.Warn("the record no longer matches the head the organisation holds", "record", rec.Name, "entry", prev.Seq)
		case !held && rep.Last < prev.Seq:
			a.log.Warn("the record ends before the head the organisation holds", "record", rec.Name, "entry", prev.Seq, "last", rep.Last)
		}
	}
	return m, rep.Head, true
}

func hexBytes(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}
