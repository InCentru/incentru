// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// DecideApproval decides the change "aaaaaaaa" and finds no other.
func (fakeOps) DecideApproval(_ context.Context, id string, approve bool, reason string) (ApprovalDetail, error) {
	if id != "aaaaaaaa" {
		return ApprovalDetail{}, Problemf(http.StatusNotFound, "there is no such change: it may have expired")
	}
	state := "approved"
	if !approve {
		state = "rejected"
	}
	return ApprovalDetail{ApprovalSummary: ApprovalSummary{ID: id, State: state}, Reason: reason}, nil
}

func TestDecideSeveralChangesAtOnce(t *testing.T) {
	h := newHarness(t)
	header := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	w := h.do("POST", "/api/approvals/decide", `{"ids":["aaaaaaaa","bbbbbbbb","../x"],"decision":"reject","reason":"not now"}`, header)
	if w.Code != http.StatusOK {
		t.Fatalf("decide: %d %s", w.Code, w.Body)
	}
	var out struct {
		Results []ApprovalDecision `json:"results"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Results) != 3 {
		t.Fatalf("results: %v %s", err, w.Body)
	}
	if r := out.Results[0]; r.State != "rejected" || r.Error != "" {
		t.Fatalf("first: %+v", r)
	}
	if r := out.Results[1]; r.State != "" || r.Error != "there is no such change: it may have expired" {
		t.Fatalf("second: %+v", r)
	}
	if r := out.Results[2]; r.Error == "" {
		t.Fatalf("third: %+v", r)
	}
	if w := h.do("POST", "/api/approvals/decide", `{"ids":[],"decision":"approve"}`, header); w.Code != http.StatusBadRequest {
		t.Fatalf("no ids: %d", w.Code)
	}
}

// TellApproval is DecideApproval with words for the AI tool.
func (f fakeOps) TellApproval(ctx context.Context, id, words string) (ApprovalDetail, error) {
	d, err := f.DecideApproval(ctx, id, false, words)
	d.Tell = true
	return d, err
}

func TestTellingAnAIToolNeedsWordsAndIsNoApproval(t *testing.T) {
	h := newHarness(t)
	header := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	for _, body := range []string{`{"decision":"reject","tell":true,"reason":" "}`, `{"decision":"approve","tell":true,"reason":"only Bo"}`} {
		if w := h.do("POST", "/api/approvals/aaaaaaaa", body, header); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	w := h.do("POST", "/api/approvals/aaaaaaaa", `{"decision":"reject","tell":true,"reason":"only Bo"}`, header)
	var d ApprovalDetail
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || !d.Tell || d.State != "rejected" || d.Reason != "only Bo" {
		t.Fatalf("%d %v %s", w.Code, err, w.Body)
	}
}
