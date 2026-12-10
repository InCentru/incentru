// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package orgapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// AIChangeRequest asks InCentru Cloud whether a change an AI tool wants to make through this node
// needs an approver, and asks for one when it does.
type AIChangeRequest struct {
	AgentID    string             `json:"agent_id"`
	AITool     string             `json:"ai_tool"`
	Tool       string             `json:"tool"`
	Connection AIChangeConnection `json:"connection"`
	Action     AIChangeAction     `json:"action"`
	// CallHash is the SHA-256, in lowercase hex, that names the exact call; the approval holds for
	// that call only.
	CallHash string `json:"call_hash"`
	// Change is the tool's input. With ValuesSealed, each value is a {"$sealed": "<id>"} marker
	// whose blob is in Sealed; without, values are placeholders.
	Change       any                   `json:"change"`
	Sealed       map[string]SealedBlob `json:"sealed"`
	ValuesSealed bool                  `json:"values_sealed"`
	// Preview shows the approver what the change does. With ValuesSealed, its summary, target and
	// row values are markers whose blobs are in PreviewSealed, or empty.
	Preview       *AIChangePreview      `json:"preview,omitempty"`
	PreviewSealed map[string]SealedBlob `json:"preview_sealed,omitempty"`
}

// AIChangePreview is a change's preview as InCentru Cloud receives it. Each value is a string, a
// {"$sealed": "<id>"} marker, or nil.
type AIChangePreview struct {
	Summary any                  `json:"summary"`
	Target  any                  `json:"target"`
	Rows    []AIChangePreviewRow `json:"rows"`
	// ReadAt is when the values before were read, in RFC 3339; nil when they were not.
	ReadAt     *string `json:"read_at"`
	ReadFailed bool    `json:"read_failed"`
	// Undo is "yes", "no" or "" (unknown); UndoHow says how, or why not, in a sentence.
	Undo    string `json:"undo"`
	UndoHow string `json:"undo_how"`
}

// AIChangePreviewRow is one field a change sets, with its value before (when read) and after.
type AIChangePreviewRow struct {
	Field     any  `json:"field"`
	Before    any  `json:"before"`
	After     any  `json:"after"`
	HasBefore bool `json:"has_before"`
}

// AIChangeConnection is the connection a change goes to.
type AIChangeConnection struct {
	LocalID      string `json:"local_id"`
	Name         string `json:"name"`
	ConnectorKey string `json:"connector_key"`
}

// AIChangeAction is the connector action a change runs.
type AIChangeAction struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// SealedBlob is a value sealed under the org key as run data. Salt and Ciphertext travel as
// standard base64.
type SealedBlob struct {
	KeyID      string `json:"key_id"`
	Salt       []byte `json:"salt"`
	Ciphertext []byte `json:"ciphertext"`
}

// AIChangeAnswer is InCentru Cloud's answer to an AIChangeRequest. Without Required the change
// runs now; with it, the change waits for an approver at Link.
type AIChangeAnswer struct {
	Required  bool   `json:"required"`
	ID        string `json:"id"`
	Status    string `json:"status"`
	ExpiresAt string `json:"expires_at"`
	Link      string `json:"link"`
}

// AIChange is the state of a change waiting for, or given, an approval.
type AIChange struct {
	ID            string `json:"id"`
	Status        string `json:"status"` // pending, approved, rejected, expired or used
	ExpiresAt     string `json:"expires_at"`
	Comment       string `json:"comment"`
	DecidedByName string `json:"decided_by_name"`
}

// ErrNotClaimed is returned by ClaimAIChange when the approval cannot be used.
var ErrNotClaimed = errors.New("the approval cannot be used")

// RequestAIChange sends r. Asking again for the same call while it waits returns the same request.
func (c *Client) RequestAIChange(ctx context.Context, r AIChangeRequest) (AIChangeAnswer, error) {
	var a AIChangeAnswer
	err := c.do(ctx, http.MethodPost, "/ai-changes", r, &a)
	return a, err
}

// AIChange returns the state of the change request id.
func (c *Client) AIChange(ctx context.Context, id string) (AIChange, error) {
	var a AIChange
	err := c.do(ctx, http.MethodGet, "/ai-changes/"+url.PathEscape(id), nil, &a)
	return a, err
}

// ClaimAIChange uses the approval of request id for the call named callHash; it succeeds once. When
// the approval cannot be used it returns ErrNotClaimed and the request's current status.
func (c *Client) ClaimAIChange(ctx context.Context, id, callHash string) (string, error) {
	err := c.do(ctx, http.MethodPost, "/ai-changes/"+url.PathEscape(id)+"/claim",
		map[string]string{"call_hash": callHash}, nil)
	var e *APIError
	if errors.As(err, &e) && e.Status == http.StatusConflict {
		return e.State, ErrNotClaimed
	}
	if err != nil {
		return "", err
	}
	return "used", nil
}

// AIChangeOutcome reports whether the approved change of request id ran. code names the failure
// in a few words, without values.
func (c *Client) AIChangeOutcome(ctx context.Context, id string, ok bool, code string) error {
	body := map[string]any{"ok": ok}
	if code != "" {
		body["error_code"] = code
	}
	return c.do(ctx, http.MethodPost, "/ai-changes/"+url.PathEscape(id)+"/outcome", body, nil)
}
