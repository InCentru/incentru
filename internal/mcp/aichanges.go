// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/orgapi"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
	valuespkg "github.com/InCentru/incentru/internal/values"
)

// The organisation's rule for changes made by AI tools (Config.AIChanges): with require_approval
// on, a change on a connection the rule does not exempt runs only once an approver of the
// organisation approves it in InCentru Cloud. The node sends InCentru Cloud the call with its
// values sealed under the org key, or with placeholders where it cannot seal them, and runs the
// change when the AI tool calls again with the same input after the approval. It never runs a held
// change without that approval: when the rule cannot be read or InCentru Cloud cannot be asked,
// the change is refused.

// approvalByKey holds, for record, who approves a held change (activity.ApprovalByOrg); it is
// removed before the result is sent.
const approvalByKey = "incentru/approval-by"

const (
	// What InCentru Cloud takes in one request: the change, its sealed values, and how many.
	maxChange = 32 << 10
	maxSealed = 256 << 10
	maxBlobs  = 200

	// What it takes of a change's preview: rows, sealed values and their size, the length of a
	// clear value and of the sentence on undoing the change.
	maxPreviewRows   = 40
	maxPreviewBlobs  = 128
	maxPreviewSealed = 128 << 10
	maxPreviewText   = 200
	maxPreviewUndo   = 300

	// orgTimeout bounds each request to InCentru Cloud about a change, and outcomeTimeout the
	// report of how it ran.
	orgTimeout     = 20 * time.Second
	outcomeTimeout = 10 * time.Second

	// maxComment is how much of an approver's comment the AI tool reads.
	maxComment = 500
)

// The states of a change request in InCentru Cloud.
const (
	orgPending  = "pending"
	orgApproved = "approved"
	orgRejected = "rejected"
	orgExpired  = "expired"
	orgUsed     = "used"
)

const (
	orgNoRule = "Not run: this machine cannot read the organisation's rule for changes made by AI tools, " +
		"so it runs none. Nothing was changed."
	orgNoAsk = "This organisation needs an approver for changes made by AI tools, and this machine is not " +
		"signed in to InCentru Cloud, so it cannot ask for one. Nothing was changed."
	orgTooLarge = "Not run: this change is too large to send to InCentru Cloud for approval. Nothing was changed."
	orgNoSeal   = "Not run: the values of this change could not be encrypted for the approver, so nothing was " +
		"sent and nothing was changed."
)

// orgCall is a change waiting in InCentru Cloud: its request id and the approver's link.
type orgCall struct{ id, link string }

// orgRule returns the organisation's rule in force, nil when none applies.
func (s *server) orgRule() (*agentv2.AiChanges, error) {
	if s.cfg.AIChanges == nil {
		return nil, nil
	}
	return s.cfg.AIChanges()
}

// orgOn reports whether the organisation's rule holds changes for an approver.
func (s *server) orgOn() bool {
	r, err := s.orgRule()
	return err == nil && r.GetRequireApproval()
}

// orgGate reads the organisation's rule once and returns, for a connection, whether its changes
// wait for an approver in InCentru Cloud (held) or cannot run at all (blocked, the answer to give).
func (s *server) orgGate() func(conn *local.Connection) (held bool, blocked string) {
	rule, err := s.orgRule()
	if err != nil {
		s.cfg.Log.Warn("the organisation's rule for changes made by AI tools cannot be read; changes are refused", "error", err)
		return func(*local.Connection) (bool, string) { return false, orgNoRule }
	}
	if !rule.GetRequireApproval() {
		return func(*local.Connection) (bool, string) { return false, "" }
	}
	blocked := ""
	if c, err := s.org(); err != nil || c == nil {
		blocked = orgNoAsk
		if s.cfg.Caller != nil {
			blocked = "This change requires approval in InCentru Cloud. A remote AI tool cannot request it."
		}
	}
	exempt := rule.GetExemptConnections()
	return func(conn *local.Connection) (bool, string) {
		if slices.Contains(exempt, conn.ID) {
			return false, ""
		}
		if blocked != "" {
			return false, blocked
		}
		return true, ""
	}
}

// orgHold is the organisation's gate for a change: t with input, as the AI tool sent it, filled,
// the same input with the placeholders filled in, and raw, filled encoded. It returns the answer to give
// instead of running the change, or nil and the id of the request whose approval the run used ("" when
// InCentru Cloud did not require one). Every answer is an error that holds no value and no
// placeholder; on every failure the change is refused.
func (s *server) orgHold(ctx context.Context, t tool, input any, filled map[string]any, raw []byte) (map[string]any, string) {
	c, err := s.org()
	if err != nil || c == nil {
		return refuse(sessions.WhyOrganisation, orgNoAsk), ""
	}
	key := s.callHash(t.name, t.conn.Name, t.action.Key, raw)
	s.orgMu.Lock()
	known, ok := s.orgCalls[key]
	s.orgMu.Unlock()
	if ok {
		rctx, cancel := context.WithTimeout(ctx, orgTimeout)
		st, err := c.AIChange(rctx, known.id)
		cancel()
		switch {
		case orgapi.Status(err) == http.StatusNotFound:
			s.forgetOrg(key)
		case err != nil:
			return s.orgUnreachable(err), ""
		case st.Status == orgPending:
			return s.orgAnswer(activity.ApprovalRequested, known.id, fmt.Sprintf(
				"Still not run: this change waits for an approver in InCentru Cloud%s. Once it is approved, "+
					"make the same call again.", orgWhere(known.link))), ""
		case st.Status == orgApproved:
			rctx, cancel := context.WithTimeout(ctx, orgTimeout)
			state, err := c.ClaimAIChange(rctx, known.id, key)
			cancel()
			if errors.Is(err, orgapi.ErrNotClaimed) {
				s.forgetOrg(key)
				return refuse(sessions.WhyOrganisation, fmt.Sprintf("Not run: this approval is %s in InCentru Cloud. Nothing was changed.",
					word(state))), ""
			}
			if err != nil {
				return s.orgUnreachable(err), ""
			}
			s.forgetOrg(key)
			s.decided(known.id, sessions.Approved)
			return nil, known.id
		case st.Status == orgRejected:
			s.forgetOrg(key)
			s.decided(known.id, sessions.Rejected)
			text := "Not run: an approver rejected this change in InCentru Cloud"
			if comment := strings.TrimRight(strings.TrimSpace(st.Comment), ". "); comment != "" {
				text += ": " + cut(s.table.HideKnown(comment), maxComment, "…")
			}
			return s.orgAnswer(activity.ApprovalRejected, known.id,
				text+". Do not try it again unless the user asks."), ""
		case st.Status == orgExpired || st.Status == orgUsed:
			s.forgetOrg(key)
			if st.Status == orgExpired {
				s.decided(known.id, sessions.Expired)
			}
			if st.Status == orgExpired && s.cfg.Activity != nil {
				s.cfg.Activity(activity.Entry{Time: time.Now(), Tool: aiTool(s.client), Connection: t.conn.Name,
					Action: t.action.Key, Change: true, Approval: activity.ApprovalExpired, ApprovalID: known.id,
					ApprovalBy: activity.ApprovalByOrg})
			}
		default:
			return refuse(sessions.WhyOrganisation, fmt.Sprintf("Not run: InCentru Cloud gave this change a state this version does not "+
				"know (%s). Nothing was changed.", word(st.Status))), ""
		}
	}

	req := orgapi.AIChangeRequest{AgentID: s.cfg.NodeID, AITool: aiTool(s.client), Tool: t.name,
		Connection: orgapi.AIChangeConnection{LocalID: t.conn.ID, Name: t.conn.Name, ConnectorKey: t.conn.Connector},
		Action:     orgapi.AIChangeAction{Key: t.action.Key, Label: t.title},
		CallHash:   key}
	if refusal := s.sealChange(ctx, t, &req, input, filled, raw); refusal != nil {
		return refusal, ""
	}
	rctx, cancel := context.WithTimeout(ctx, orgTimeout)
	a, err := c.RequestAIChange(rctx, req)
	cancel()
	if err != nil {
		return s.orgUnreachable(err), ""
	}
	if !a.Required {
		return nil, ""
	}
	if a.ID == "" {
		return s.orgUnreachable(errors.New("its answer named no request")), ""
	}
	s.orgMu.Lock()
	s.orgCalls[key] = orgCall{id: a.ID, link: a.Link}
	s.orgMu.Unlock()
	return s.orgAnswer(activity.ApprovalRequested, a.ID, fmt.Sprintf(
		"Not run yet: this organisation needs an approver for this change. Give the user this link%s. "+
			"Once it is approved, make the same call again in this session; it runs once.", orgWhere(a.Link))), ""
}

// orgOutcome tells InCentru Cloud whether the approved change of request id ran. Only whether it
// worked is sent, never a value.
func (s *server) orgOutcome(ctx context.Context, id string, ok bool, code string) {
	c, err := s.org()
	if err != nil || c == nil {
		return
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), outcomeTimeout)
	defer cancel()
	if err := c.AIChangeOutcome(rctx, id, ok, code); err != nil {
		s.cfg.Log.Warn("InCentru Cloud could not be told how an approved change ran", "error", err)
	}
}

func (s *server) forgetOrg(key string) {
	s.orgMu.Lock()
	delete(s.orgCalls, key)
	s.orgMu.Unlock()
}

// orgUnreachable is the answer when InCentru Cloud could not be asked about a change.
func (s *server) orgUnreachable(err error) map[string]any {
	s.cfg.Log.Warn("InCentru Cloud could not be asked about a change", "error", err)
	why := cut(err.Error(), 300, "…")
	if orgapi.Status(err) == http.StatusTooManyRequests {
		why = "too many changes already wait for an approver in InCentru Cloud"
	}
	return refuse(sessions.WhyOrganisation, fmt.Sprintf("Not run: this change needs an approver in InCentru Cloud, which could not be "+
		"asked (%s). Nothing was changed. Try again later.", why))
}

func (s *server) orgAnswer(state, id, text string) map[string]any {
	r := s.approvalAnswer(state, id, text)
	r[approvalByKey] = activity.ApprovalByOrg
	return r
}

// orgWhere is the approver's link as the answers write it.
func orgWhere(link string) string {
	if link == "" {
		return " (it is in InCentru Cloud's approvals)"
	}
	return ": " + link
}

// word keeps a state InCentru Cloud named to a short word for the answers.
func word(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r == '_' {
			return r
		}
		return -1
	}, s)
	if s == "" {
		return "unknown"
	}
	return cut(s, 32, "")
}

// refuse answers a call that does not run, why being the reason the session's record gives
// (sessions.Why).
func refuse(why, text string) map[string]any {
	r := textResult(text, true)
	r[refusedKey], r[whyKey] = true, why
	return r
}

// sealChange puts in req the change InCentru Cloud receives for an approver, with its preview.
// Where the running node holds the org key and the owner's no_reveal lock is off, the change is
// raw, the filled-in input, with each string and number sealed under the org key as run data, so
// that an approver's device opens it through a node that holds the key; keys, booleans and nulls
// stay clear. Its preview is made from filled, with the values the change replaces read from the
// connection, and each of its texts sealed the same way. Otherwise the change is input as the AI
// tool sent it, with placeholders, and so is its preview, made without a read. It returns the
// answer to give when the change cannot be sent. A preview that cannot be sent is left out: the
// change is never refused because of it.
func (s *server) sealChange(ctx context.Context, t tool, req *orgapi.AIChangeRequest, input any, filled map[string]any, raw []byte) (refusal map[string]any) {
	req.Sealed = map[string]orgapi.SealedBlob{}
	if s.cfg.Seal != nil && !s.cfg.Locks.NoReveal {
		v, err := valuespkg.Decode(raw)
		if err != nil {
			return refuse(sessions.WhyOrganisation, orgNoSeal)
		}
		plain, pplain := map[string][]byte{}, map[string][]byte{}
		defer func() {
			for _, m := range []map[string][]byte{plain, pplain} {
				for _, p := range m {
					secrets.Wipe(p)
				}
			}
		}()
		marked := markLeaves(v, plain)
		if len(plain) > maxBlobs || size(marked) > maxChange {
			return refuse(sessions.WhyOrganisation, orgTooLarge)
		}
		preview := orgPreview(s.preview(ctx, t, filled, true, nil), func(text string) any {
			if text == "" {
				return ""
			}
			id := rundata.NewID()
			pplain[id], _ = json.Marshal(text)
			return rundata.MarkerOf(id)
		})
		if preview != nil && (len(pplain) > maxPreviewBlobs || size(preview) > maxPreviewSealed) {
			preview = nil
		}
		all := plain
		if preview != nil && len(pplain) > 0 {
			all = maps.Clone(plain)
			maps.Copy(all, pplain)
		}
		blobs, err := s.sealValues(all)
		if err != nil && preview != nil && !errors.Is(err, control.ErrNotRunning) && !errors.Is(err, control.ErrNoOrgKey) {
			s.cfg.Log.Warn("the preview of a change could not be sealed; the change goes without it", "error", err)
			preview = nil
			blobs, err = s.sealValues(plain)
		}
		switch {
		case errors.Is(err, control.ErrNotRunning) || errors.Is(err, control.ErrNoOrgKey):
			s.cfg.Log.Info("a change goes to InCentru Cloud with placeholders: the running node cannot seal its values", "reason", err)
		case err != nil:
			s.cfg.Log.Warn("the values of a change could not be sealed", "error", err)
			return refuse(sessions.WhyOrganisation, orgNoSeal)
		default:
			for id := range plain {
				b := blobs[id]
				if b == nil || len(b.GetCiphertext()) == 0 {
					return refuse(sessions.WhyOrganisation, orgNoSeal)
				}
				req.Sealed[id] = orgapi.SealedBlob{KeyID: b.GetKeyId(), Salt: b.GetSalt(), Ciphertext: b.GetCiphertext()}
			}
			if size(req.Sealed) > maxSealed {
				return refuse(sessions.WhyOrganisation, orgTooLarge)
			}
			req.Change, req.ValuesSealed = marked, true
			if preview != nil {
				req.Preview, req.PreviewSealed = preview, sealedPreview(pplain, blobs)
				if req.PreviewSealed == nil {
					req.Preview = nil
				}
			}
			return nil
		}
	}
	if input == nil {
		input = map[string]any{}
	}
	if size(input) > maxChange {
		return refuse(sessions.WhyOrganisation, orgTooLarge)
	}
	req.Change = input
	in, _ := input.(map[string]any)
	req.Preview = orgPreview(s.preview(ctx, t, in, false, nil), func(text string) any {
		return cut(text, maxPreviewText-len("…"), "…")
	})
	if req.Preview != nil && size(req.Preview) > maxPreviewSealed {
		req.Preview = nil
	}
	return nil
}

// sealValues seals plain under the org key; with nothing to seal it asks the running node nothing.
func (s *server) sealValues(plain map[string][]byte) (map[string]*agentv2.SealedData, error) {
	if len(plain) == 0 {
		return map[string]*agentv2.SealedData{}, nil
	}
	return s.cfg.Seal(plain)
}

// sealedPreview is the blobs of a preview's sealed texts, plain, as InCentru Cloud takes them; nil
// when one is missing or they are too large.
func sealedPreview(plain map[string][]byte, blobs map[string]*agentv2.SealedData) map[string]orgapi.SealedBlob {
	out := make(map[string]orgapi.SealedBlob, len(plain))
	for id := range plain {
		b := blobs[id]
		if b == nil || len(b.GetCiphertext()) == 0 {
			return nil
		}
		out[id] = orgapi.SealedBlob{KeyID: b.GetKeyId(), Salt: b.GetSalt(), Ciphertext: b.GetCiphertext()}
	}
	if size(out) > maxPreviewSealed {
		return nil
	}
	return out
}

// orgPreview is p as InCentru Cloud receives it, with each text of what the change touches and
// sets as text makes it; nil when p is nil or has more rows than InCentru Cloud takes.
func orgPreview(p *approval.Preview, text func(string) any) *orgapi.AIChangePreview {
	if p == nil || len(p.Rows) > maxPreviewRows {
		return nil
	}
	out := &orgapi.AIChangePreview{Summary: text(p.Summary), Target: text(p.Target),
		Rows: make([]orgapi.AIChangePreviewRow, 0, len(p.Rows)), ReadFailed: p.ReadFailed,
		Undo: p.Undo, UndoHow: cut(p.UndoHow, maxPreviewUndo-len("…"), "…")}
	if !p.ReadAt.IsZero() {
		at := p.ReadAt.UTC().Format(time.RFC3339)
		out.ReadAt = &at
	}
	for _, r := range p.Rows {
		row := orgapi.AIChangePreviewRow{Field: text(r.Field), After: text(r.After), HasBefore: r.HasBefore}
		if r.HasBefore {
			row.Before = text(r.Before)
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// markLeaves returns v with each string and number replaced by a run-data marker, and puts the
// value it replaced, encoded as run data, in plain under the marker's id.
func markLeaves(v any, plain map[string][]byte) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = markLeaves(x, plain)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = markLeaves(x, plain)
		}
		return out
	case string, int64, float64:
		id := rundata.NewID()
		plain[id] = valuespkg.MustEncode(t)
		return rundata.MarkerOf(id)
	}
	return v
}

// size is v's length as JSON; a value that does not encode counts as too large.
func size(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return maxSealed + 1
	}
	return len(b)
}
