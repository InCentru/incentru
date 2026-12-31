// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/sessions"
)

// approvalKey holds, for record, what the approve_changes gate did with a call: one of the
// activity.Approval values. approvalIDKey holds the held change's id. Both are removed before the
// result is sent.
const (
	approvalKey   = "incentru/approval"
	approvalIDKey = "incentru/approval-id"
)

// maxWhy is the most runes of the AI tool's reason that a held change keeps.
const maxWhy = 300

// whyText is the reason the AI tool gave for a change in the optional "why" argument, cut to
// maxWhy runes. It is never part of the action's input.
func whyText(args map[string]any) string {
	w, _ := args["why"].(string)
	w = strings.TrimSpace(w)
	if r := []rune(w); len(r) > maxWhy {
		w = string(r[:maxWhy])
	}
	return w
}

// alwaysWaits is why a change waits when its integration marks it always_approve.
const alwaysWaits = "the integration marks this change as one that always waits until the user approves it in the app"

// approvalWaits says how long a held change waits, for the answers the AI tool reads.
var approvalWaits = fmt.Sprintf("%d minutes", int(approval.Expiry/time.Minute))

// holds reports whether the owner's approve_changes lock is on: every change waits for a person's
// approval in the Client.
func (s *server) holds() bool { return s.cfg.Locks.ApproveChanges }

// held reports whether m is the answer to a call the gate did not let run.
func held(m map[string]any) bool {
	switch m[approvalKey] {
	case activity.ApprovalRequested, activity.ApprovalRejected:
		return true
	}
	return false
}

// callHash binds an approval to one call: this session, the tool, the connection, the action and
// the input with its placeholders filled in. Encoding the input with encoding/json sorts its keys,
// so the same input gives the same hash.
func (s *server) callHash(tool, conn, action string, filled []byte) string {
	h := sha256.New()
	for _, part := range []string{s.session, tool, conn, action, string(filled)} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// hold is the approve_changes gate for a change: tool on conn running action with input, as the AI
// tool sent it (with placeholders), and filled, the same input encoded with the placeholders
// filled in. It returns the answer to give instead of running the change, or nil and the id of
// the approval the run is to use up (useApproval) once every other gate let it through. The
// answer holds no value and no placeholder.
//
// With the lock off, the gate holds a change because the session read text from a connection
// holding outside content, and the change then lists those reads; or because the integration
// marks the action as one that always waits for approval (always_approve). otherwise is what the
// answer says of a change held for neither the lock nor such reads.
//
// needs are the OKs the rules about who may do what ask for.
//
// fill, when not nil, describes a change the gate is about to keep, for the person who decides
// (its preview, or a task's steps); it runs only then, not for a call already waiting.
func (s *server) hold(tool, conn, action, otherwise string, needs []rules.Need, input any, filled []byte, fill func(*approval.Change)) (map[string]any, string) {
	st := s.cfg.Approvals
	reads, readsMore := s.sessionReads()
	why := "on this machine every change waits until the user approves it in the app"
	switch {
	case s.holds():
	case len(reads) > 0:
		why = "this session read text from " + readConnections(reads) + " that people outside this " +
			"conversation can write, so on this machine every change in it waits until the user approves " +
			"it in the app"
	default:
		why = otherwise
	}
	set, _ := s.rulesNow()
	whose := approvers(set, needs)
	if st == nil {
		r := textResult("Not run: "+why+", but this machine cannot keep changes for approval here, so "+
			"nothing was changed. Tell the user; the log of `incentru mcp` says why.", true)
		r[refusedKey], r[whyKey] = true, sessions.WhyApproval
		return r, ""
	}
	key := s.callHash(tool, conn, action, filled)

	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	s.sweepApprovals()
	if id, ok := s.heldCalls[key]; ok {
		c, err := st.Get(s.session, id)
		if err == nil {
			switch c.State {
			case approval.Pending:
				if !c.Expired(time.Now()) {
					return s.approvalAnswer(activity.ApprovalRequested, id,
						fmt.Sprintf("Still not run: it waits until %s approves it in the app%s. "+
							"Once approved, make the same call again.", whose, s.where(id))), ""
				}
			case approval.Rejected:
				delete(s.heldCalls, key)
				if c.Tell && c.Reason != "" {
					return s.approvalAnswer(activity.ApprovalRejected, id, "Not run: the user answered instead of approving. "+
						"Their answer: "+cut(s.table.HideKnown(c.Reason), maxComment, "…")+
						" You may ask again with a change that follows it."), ""
				}
				text := "Not run: " + rejecter(needs) + " rejected this change in the app. Do not try it again unless the user asks."
				if c.Reason != "" {
					text += " Their reason: " + cut(s.table.HideKnown(c.Reason), maxComment, "…")
				}
				return s.approvalAnswer(activity.ApprovalRejected, id, text), ""
			case approval.Approved:
				if !c.Expired(time.Now()) {
					return nil, id
				}
			}
		}
		delete(s.heldCalls, key)
	}

	text := compactJSON(input)
	c := approval.Change{Session: s.session, AITool: aiTool(s.client), Tool: tool, Connection: conn,
		Action: action, Input: text}
	if !s.holds() {
		c.Read, c.ReadMore = reads, readsMore
	}
	s.asked(&c, needs)
	if fill != nil {
		fill(&c)
	}
	if !s.cfg.Locks.NoReveal {
		shown := text + previewText(c.Preview)
		for i := range c.Steps {
			shown += previewText(&c.Steps[i])
		}
		c.Values = s.table.Subset(masking.Tokens(shown))
	}
	c, err := st.Add(c)
	if err != nil {
		s.cfg.Log.Warn("a change could not be kept for approval", "err", err)
		r := textResult("Not run: "+why+", and this change could not be kept for approval, so nothing "+
			"was changed.", true)
		r[refusedKey], r[whyKey] = true, sessions.WhyApproval
		return r, ""
	}
	s.heldCalls[key] = c.ID
	reason := ""
	if !s.holds() || others(needs) { // with the lock on, every change waits, and the instructions say so
		reason = " It waits because " + why + "."
	}
	r := s.approvalAnswer(activity.ApprovalRequested, c.ID, fmt.Sprintf(
		"Not run yet: %s must approve it in the app within %s%s.%s Give %s the link. Once approved, "+
			"make the same call again in this session; it runs once.",
		whose, waitsFor(needs), s.where(c.ID), reason, themOrUser(needs)))
	r[stepKey] = sessions.Step{Until: c.Expires}
	if len(c.Read) > 0 {
		r[outsideKey] = readLines(c.Read)
	}
	return r, ""
}

// waitsWhy is why a change waits: because the rules say so, or otherwise.
func waitsWhy(asks bool, otherwise string) string {
	if asks {
		return "the rules about who may do what let this change run only after an OK"
	}
	return otherwise
}

func rejecter(needs []rules.Need) string {
	if others(needs) {
		return "somebody who decides on it"
	}
	return "the user"
}

func themOrUser(needs []rules.Need) string {
	if others(needs) {
		return "the user"
	}
	return "them"
}

// useApproval uses up the approval id of the call named key, just before the change runs. The
// context it returns carries whose OK the change has. It reports false when the approval was already
// used or expired. Without an id nothing waited and nothing is used up.
func (s *server) useApproval(ctx context.Context, key, id string) (context.Context, bool) {
	if id == "" {
		return ctx, true
	}
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	delete(s.heldCalls, key)
	c, err := s.cfg.Approvals.Use(s.session, id)
	return rules.WithOK(ctx, c.OKs()...), err == nil
}

// where is the Client's link to change id and where to find it without the link, as the answers
// write it.
func (s *server) where(id string) string {
	if s.cfg.ApprovalLink != nil {
		if link := s.cfg.ApprovalLink(id); link != "" {
			return ": " + link + s.place("approvals")
		}
	}
	return " (the user opens it by running incentru on this machine)"
}

func (s *server) approvalAnswer(state, id, text string) map[string]any {
	r := textResult(text, true)
	r[approvalKey] = state
	r[approvalIDKey] = id
	return r
}

// approved marks r as the result of a change a person approved, for record.
func approved(r map[string]any, id string) map[string]any {
	if id != "" {
		r[approvalKey] = activity.ApprovalApproved
		r[approvalIDKey] = id
	}
	return r
}

// sweepApprovals deletes the changes that expired and logs each one. The caller holds heldMu.
func (s *server) sweepApprovals() {
	gone, err := s.cfg.Approvals.Sweep()
	if err != nil {
		s.cfg.Log.Warn("expired approvals could not be cleared", "err", err)
	}
	if s.cfg.Activity == nil {
		return
	}
	for _, c := range gone {
		s.cfg.Activity(ExpiredEntry(c))
	}
}

// ExpiredEntry is the activity log's entry for a change that expired: names only, never a value.
func ExpiredEntry(c approval.Change) activity.Entry {
	return activity.Entry{Time: time.Now(), Tool: c.AITool, Connection: c.Connection, Action: c.Action,
		Change: true, Approval: activity.ApprovalExpired, ApprovalID: c.ID}
}

// previewText is every text of p that can hold a placeholder, for the values a change keeps.
func previewText(p *approval.Preview) string {
	if p == nil {
		return ""
	}
	parts := []string{p.Summary, p.Does, p.Target, p.UndoHow}
	for _, r := range p.Rows {
		parts = append(parts, r.Field, r.Before, r.After)
	}
	for _, w := range p.Warnings {
		parts = append(parts, w.English())
	}
	return " " + strings.Join(parts, " ")
}
