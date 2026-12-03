// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/orgapi"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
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

// orgHold is the organisation's gate for a change: t with input, as the AI tool sent it, and
// filled, the same input encoded with the placeholders filled in. It returns the answer to give
// instead of running the change, or nil and the id of the request whose approval the run used ("" when
// InCentru Cloud did not require one). Every answer is an error that holds no value and no
// placeholder; on every failure the change is refused.
func (s *server) orgHold(ctx context.Context, t tool, input any, filled []byte) (map[string]any, string) {
	c, err := s.org()
	if err != nil || c == nil {
		return refuse(orgNoAsk), ""
	}
	key := s.callHash(t.name, t.conn.Name, t.action.Key, filled)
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
					"call %s again with exactly the same input, in this session.", orgWhere(known.link), t.name)), ""
		case st.Status == orgApproved:
			rctx, cancel := context.WithTimeout(ctx, orgTimeout)
			state, err := c.ClaimAIChange(rctx, known.id, key)
			cancel()
			if errors.Is(err, orgapi.ErrNotClaimed) {
				s.forgetOrg(key)
				return refuse(fmt.Sprintf("Not run: this approval is %s in InCentru Cloud. Nothing was changed.",
					word(state))), ""
			}
			if err != nil {
				return s.orgUnreachable(err), ""
			}
			s.forgetOrg(key)
			return nil, known.id
		case st.Status == orgRejected:
			s.forgetOrg(key)
			text := "Not run: an approver rejected this change in InCentru Cloud"
			if comment := strings.TrimRight(strings.TrimSpace(st.Comment), ". "); comment != "" {
				text += ": " + cut(s.table.HideKnown(comment), maxComment, "…")
			}
			return s.orgAnswer(activity.ApprovalRejected, known.id,
				text+". Do not try it again unless the user asks."), ""
		case st.Status == orgExpired || st.Status == orgUsed:
			s.forgetOrg(key)
			if st.Status == orgExpired && s.cfg.Activity != nil {
				s.cfg.Activity(activity.Entry{Time: time.Now(), Tool: aiTool(s.client), Connection: t.conn.Name,
					Action: t.action.Key, Change: true, Approval: activity.ApprovalExpired, ApprovalID: known.id,
					ApprovalBy: activity.ApprovalByOrg})
			}
		default:
			return refuse(fmt.Sprintf("Not run: InCentru Cloud gave this change a state this version does not "+
				"know (%s). Nothing was changed.", word(st.Status))), ""
		}
	}

	change, sealed, valuesSealed, refusal := s.sealChange(input, filled)
	if refusal != nil {
		return refusal, ""
	}
	req := orgapi.AIChangeRequest{AgentID: s.cfg.NodeID, AITool: aiTool(s.client), Tool: t.name,
		Connection: orgapi.AIChangeConnection{LocalID: t.conn.ID, Name: t.conn.Name, ConnectorKey: t.conn.Connector},
		Action:     orgapi.AIChangeAction{Key: t.action.Key, Label: t.title},
		CallHash:   key, Change: change, Sealed: sealed, ValuesSealed: valuesSealed}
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
			"Once it is approved, call %s again with exactly the same input and it runs once. A different "+
			"input needs a new approval, and so does a call after the AI tool restarts: the approval holds "+
			"only for this session.", orgWhere(a.Link), t.name)), ""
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
	return refuse(fmt.Sprintf("Not run: this change needs an approver in InCentru Cloud, which could not be "+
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

func refuse(text string) map[string]any {
	r := textResult(text, true)
	r[refusedKey] = true
	return r
}

// sealChange is the change InCentru Cloud receives for an approver. Where the running node holds
// the org key and the owner's no_reveal lock is off, it is the filled-in input with each string
// and number sealed under the org key as run data, so that an approver's device opens it through a
// node that holds the key; keys, booleans and nulls stay clear. Otherwise it is the input as the
// AI tool sent it, with placeholders, and valuesSealed is false. refusal is the answer when the
// change cannot be sent.
func (s *server) sealChange(input any, filled []byte) (change any, sealed map[string]orgapi.SealedBlob, valuesSealed bool, refusal map[string]any) {
	sealed = map[string]orgapi.SealedBlob{}
	if s.cfg.Seal != nil && !s.cfg.Locks.NoReveal {
		v, err := valuespkg.Decode(filled)
		if err != nil {
			return nil, nil, false, refuse(orgNoSeal)
		}
		plain := map[string][]byte{}
		defer func() {
			for _, p := range plain {
				secrets.Wipe(p)
			}
		}()
		marked := markLeaves(v, plain)
		if len(plain) > maxBlobs || size(marked) > maxChange {
			return nil, nil, false, refuse(orgTooLarge)
		}
		blobs := map[string]*agentv2.SealedData{}
		if len(plain) > 0 {
			blobs, err = s.cfg.Seal(plain)
		}
		switch {
		case errors.Is(err, control.ErrNotRunning) || errors.Is(err, control.ErrNoOrgKey):
			s.cfg.Log.Info("a change goes to InCentru Cloud with placeholders: the running node cannot seal its values", "reason", err)
		case err != nil:
			s.cfg.Log.Warn("the values of a change could not be sealed", "error", err)
			return nil, nil, false, refuse(orgNoSeal)
		default:
			for id := range plain {
				b := blobs[id]
				if b == nil || len(b.GetCiphertext()) == 0 {
					return nil, nil, false, refuse(orgNoSeal)
				}
				sealed[id] = orgapi.SealedBlob{KeyID: b.GetKeyId(), Salt: b.GetSalt(), Ciphertext: b.GetCiphertext()}
			}
			if size(sealed) > maxSealed {
				return nil, nil, false, refuse(orgTooLarge)
			}
			return marked, sealed, true, nil
		}
	}
	if input == nil {
		input = map[string]any{}
	}
	if size(input) > maxChange {
		return nil, nil, false, refuse(orgTooLarge)
	}
	return input, sealed, false, nil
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
