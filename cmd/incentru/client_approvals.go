// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/mcp"
	"github.com/InCentru/incentru/internal/reveal"
)

// approvals opens the changes kept for approval, after deleting (and logging) the ones that
// expired. With no local key no change was ever kept, and the store is nil.
func (o *nodeOps) approvals() (*approval.Store, locks.Locks, error) {
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return nil, inForce, err
	}
	store, _, err := o.open()
	if err != nil {
		return nil, inForce, err
	}
	if !store.HasKey() {
		return nil, inForce, nil
	}
	env, err := store.Key()
	if err != nil {
		return nil, inForce, err
	}
	st, err := approval.New(o.directory, env, o.now)
	if err != nil {
		return nil, inForce, err
	}
	gone, err := st.Sweep()
	if err != nil {
		o.log.Warn("expired approvals could not be cleared", "error", err)
	}
	for _, c := range gone {
		o.recordActivity(mcp.ExpiredEntry(c))
	}
	return st, inForce, nil
}

func (o *nodeOps) recordActivity(e activity.Entry) {
	if err := (&activity.Recorder{Dir: o.directory}).Record(e); err != nil {
		o.log.Warn("the activity log cannot be written", "error", err)
	}
}

func approvalSummary(c approval.Change) client.ApprovalSummary {
	return client.ApprovalSummary{ID: c.ID, AITool: c.AITool, Tool: c.Tool, Connection: c.Connection,
		Action: c.Action, Requested: c.Requested, Expires: c.Expires, Decided: c.Decided, State: c.State,
		AIToolName: aitools.DisplayName(c.AITool)}
}

// approvalDetail is c with its values filled in, unless the owner keeps no values.
func approvalDetail(c approval.Change, inForce locks.Locks) client.ApprovalDetail {
	d := client.ApprovalDetail{ApprovalSummary: approvalSummary(c), Input: c.Input, InputAI: c.Input,
		ValuesKept: !inForce.NoReveal}
	if d.ValuesKept {
		d.Values = c.Values
		d.Input, d.Filled, _ = reveal.Fill(c.Input, c.Values)
	} else {
		d.Input, _, _ = reveal.Fill(c.Input, nil)
	}
	d.Input = masking.ShowInvisible(d.Input)
	d.ReadMore = c.ReadMore
	for _, r := range c.Read {
		d.Read = append(d.Read, client.ApprovalRead{Connection: r.Connection, Tool: r.Tool,
			Input: masking.ShowInvisible(r.Input), Texts: r.Texts, Summaries: r.Summaries, Time: r.Time, N: r.N})
	}
	return d
}

func (o *nodeOps) Approvals(ctx context.Context) (client.ApprovalsView, error) {
	st, inForce, err := o.approvals()
	if err != nil {
		return client.ApprovalsView{}, err
	}
	v := client.ApprovalsView{On: inForce.ApproveChanges, Changes: []client.ApprovalSummary{}}
	if st == nil {
		return v, nil
	}
	list, err := st.List()
	if err != nil {
		return client.ApprovalsView{}, err
	}
	for _, c := range list {
		v.Changes = append(v.Changes, approvalSummary(c))
	}
	return v, nil
}

// maxNames is how many real values ApprovalsNamed shows for one change.
const maxNames = 3

func (o *nodeOps) ApprovalsNamed(ctx context.Context) (client.ApprovalsView, error) {
	st, inForce, err := o.approvals()
	if err != nil || st == nil {
		v, _ := o.Approvals(ctx)
		return v, err
	}
	list, err := st.List()
	if err != nil {
		return client.ApprovalsView{}, err
	}
	v := client.ApprovalsView{On: inForce.ApproveChanges, Changes: []client.ApprovalSummary{}}
	for _, c := range list {
		s := approvalSummary(c)
		if c.State == approval.Pending && !inForce.NoReveal {
			s.Names = changeNames(c)
			if len(s.Names) > 0 {
				o.recordReveal("approval", c.Connection, len(s.Names))
			}
		}
		v.Changes = append(v.Changes, s)
	}
	return v, nil
}

// changeNames are the first distinct real values change c names, in the order its input names
// them. A directory name (uid=ada,ou=people,…) is shortened to its first value.
func changeNames(c approval.Change) []string {
	var out []string
	for _, tok := range masking.Tokens(c.Input) {
		v, ok := c.Values[tok]
		if !ok {
			continue
		}
		name := strings.TrimSpace(fmt.Sprint(v))
		if k, rest, ok := strings.Cut(name, "="); ok && !strings.ContainsAny(k, " ,") && strings.Contains(rest, ",") {
			name, _, _ = strings.Cut(rest, ",")
		}
		// A bare number (a count, an id) says nothing on its own, so it is left out.
		if strings.Trim(name, "0123456789.-") == "" || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
		if len(out) == maxNames {
			break
		}
	}
	return out
}

var errNoChange = client.Problemf(http.StatusNotFound, "there is no such change: it may have expired")

func (o *nodeOps) Approval(ctx context.Context, id string) (client.ApprovalDetail, error) {
	st, inForce, err := o.approvals()
	if err != nil {
		return client.ApprovalDetail{}, err
	}
	if st == nil {
		return client.ApprovalDetail{}, errNoChange
	}
	c, err := st.Find(id)
	if errors.Is(err, approval.ErrNotFound) {
		return client.ApprovalDetail{}, errNoChange
	}
	if err != nil {
		return client.ApprovalDetail{}, err
	}
	d := approvalDetail(c, inForce)
	d.Session, d.N = o.approvalCall(id)
	if d.Filled > 0 {
		o.recordReveal("approval", c.Connection, d.Filled)
	}
	return d, nil
}

// approvalCall finds the kept AI session and call that asked for change id, if any.
func (o *nodeOps) approvalCall(id string) (string, int) {
	keep, _, env, err := o.revealState()
	if err != nil || env == nil || keep <= 0 {
		return "", 0
	}
	list, err := reveal.List(o.directory, env, keep, nil)
	if err != nil {
		return "", 0
	}
	for _, s := range list {
		full, err := reveal.Open(o.directory, s.ID, env, keep, nil)
		if err != nil {
			continue
		}
		for _, l := range full.Lines {
			if l.ApprovalID == id {
				return s.ID, l.N
			}
		}
	}
	return "", 0
}

func (o *nodeOps) DecideApproval(ctx context.Context, id string, approve bool) (client.ApprovalDetail, error) {
	st, inForce, err := o.approvals()
	if err != nil {
		return client.ApprovalDetail{}, err
	}
	if st == nil {
		return client.ApprovalDetail{}, errNoChange
	}
	c, err := st.Decide(id, approve)
	switch {
	case errors.Is(err, approval.ErrNotFound):
		return client.ApprovalDetail{}, errNoChange
	case errors.Is(err, approval.ErrDecided):
		return client.ApprovalDetail{}, client.Problemf(http.StatusConflict, "this change was already decided")
	case errors.Is(err, approval.ErrExpired):
		return client.ApprovalDetail{}, client.Problemf(http.StatusGone,
			"this change expired before it was decided: ask your AI tool to try it again")
	case err != nil:
		return client.ApprovalDetail{}, err
	}
	state := activity.ApprovalRejected
	if approve {
		state = activity.ApprovalApproved
	}
	o.recordActivity(activity.Entry{Time: time.Now(), Tool: activity.ClientTool, Connection: c.Connection, Action: c.Action,
		Change: true, OK: true, Approval: state, ApprovalID: c.ID})
	return approvalDetail(c, inForce), nil
}
