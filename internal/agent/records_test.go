// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/chain"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/records"
)

// recordHeads drains out and returns the RecordHeads sent, by record.
func recordHeads(out chan *agentv2.AgentMessage) map[string]*agentv2.RecordHead {
	got := map[string]*agentv2.RecordHead{}
	for {
		select {
		case m := <-out:
			if h := m.GetRecordHead(); h != nil {
				got[h.GetRecord()] = h
			}
		default:
			return got
		}
	}
}

func TestRecordHeadsNameTheHeadWelcomeHeld(t *testing.T) {
	dir := stateDir(t)
	r := &activity.Recorder{Dir: dir}
	for i := 0; i < 3; i++ {
		if err := r.Record(activity.Entry{Tool: "tool-a", Connection: "hr", Action: "find", OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, activity.File)
	held, _, _ := chain.HashAt(path, 2)
	a, out := newAgent(t, "agt_1", Config{StateDir: dir})
	heldBytes, _ := hex.DecodeString(held)
	a.onWelcome(&agentv2.Welcome{RecordHeads: []*agentv2.RecordHead{{Record: "activity", Seq: 2, Hash: heldBytes}}})

	now := time.Now()
	a.maybeSendRecordHeads(now, true)
	got := recordHeads(out)
	h := got["activity"]
	last, _, _ := chain.HashAt(path, 3)
	if h.GetSeq() != 3 || hex.EncodeToString(h.GetHash()) != last || h.GetFirst() != 1 || h.GetBrokenAt() != 0 {
		t.Fatalf("activity head %v", h)
	}
	if h.GetPreviousSeq() != 2 || !bytes.Equal(h.GetPreviousHash(), heldBytes) {
		t.Fatalf("previous %d %x, want 2 %x", h.GetPreviousSeq(), h.GetPreviousHash(), heldBytes)
	}
	if l := got["lock-refusals"]; l == nil || l.GetSeq() != 0 {
		t.Fatalf("lock-refusals head %v", l)
	}

	// Nothing changed and less than an hour passed: no report.
	a.maybeSendRecordHeads(now.Add(2*time.Minute), false)
	if got := recordHeads(out); len(got) != 0 {
		t.Fatalf("sent %v", got)
	}

	// The record grew: the next report names the head this stream last sent, and a changed
	// entry shows as broken.
	r.Record(activity.Entry{Tool: "tool-a", OK: true})
	raw, _ := os.ReadFile(path)
	os.WriteFile(path, bytes.Replace(raw, []byte(`"hr"`), []byte(`"crm"`), 1), 0o600)
	a.maybeSendRecordHeads(now.Add(4*time.Minute), false)
	h = recordHeads(out)["activity"]
	if h.GetSeq() != 4 || h.GetPreviousSeq() != 3 || h.GetBrokenAt() != 2 {
		t.Fatalf("after a change: %v", h)
	}

	if _, err := records.All[0].StartNew(dir, "alex"); err != nil {
		t.Fatal(err)
	}
	a.maybeSendRecordHeads(now.Add(6*time.Minute), false)
	h = recordHeads(out)["activity"]
	if h.GetSeq() != 5 || h.GetFirst() != 5 || h.GetPreviousSeq() != 4 || h.GetBrokenAt() != 0 {
		t.Fatalf("after setting the log aside: %v", h)
	}
}
