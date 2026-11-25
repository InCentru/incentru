// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/update"
)

func next(t *testing.T, out chan *agentv2.AgentMessage) *agentv2.AgentMessage {
	t.Helper()
	select {
	case m := <-out:
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("nothing was sent")
		return nil
	}
}

func TestUpdateOfferRefusedByLock(t *testing.T) {
	l := locks.Locks{ApproveUpdates: true}
	u := &update.Updater{Store: update.Open(t.TempDir()), Version: "0.0.0-dev", Locks: l}
	a, out := newAgent(t, "agt_update", Config{Updater: u, Locks: l})
	if !slices.Contains(a.hello().GetCapabilities(), "self-update") {
		t.Fatal("Hello does not declare self-update")
	}
	if err := a.handle(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_UpdateOffer{
		UpdateOffer: &agentv2.UpdateOffer{Version: "0.0.0-main.9"}}}); err != nil {
		t.Fatal(err)
	}
	r := next(t, out).GetLockRefused()
	if r.GetLock() != locks.ApproveUpdates || r.GetWhat() != "update to 0.0.0-main.9" {
		t.Fatalf("sent %v", r)
	}
}

func TestPendingUpdateReportSentAsApplied(t *testing.T) {
	store := update.Open(t.TempDir())
	if _, err := store.Update(func(st *update.State) bool {
		st.Current = "0.0.0-main.9"
		st.Report = &update.Report{From: "0.0.0-dev", To: "0.0.0-main.9",
			Outcome: agentv2.UpdateReport_OUTCOME_DOWNLOADED, Sent: true}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	u := &update.Updater{Store: store, Version: "0.0.0-main.9"}
	a, out := newAgent(t, "agt_update", Config{Updater: u})
	a.sendUpdateReport()
	r := next(t, out).GetUpdateReport()
	if r.GetOutcome() != agentv2.UpdateReport_OUTCOME_APPLIED || r.GetToVersion() != "0.0.0-main.9" {
		t.Fatalf("sent %v", r)
	}
	if st, _ := store.Load(); !st.Confirmed || !st.Report.Sent {
		t.Errorf("state = %+v", st)
	}
}
