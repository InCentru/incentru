// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func (fakeOps) JobOffer(context.Context) (*JobOffer, error) {
	return &JobOffer{Key: "recipe:report", Times: 4, Title: "Monthly report", Systems: []string{"Shop"}, Task: "recipe:report",
		Routine: &contract.Routine{Name: "Monthly report"}}, nil
}

func (fakeOps) AnswerJobOffer(_ context.Context, key, answer string) error {
	if answer != "no" || key != "recipe:report" {
		return Problemf(http.StatusBadRequest, "The answer to an offer is shown, opened or no.")
	}
	return nil
}

func TestJobOfferAndItsAnswer(t *testing.T) {
	h := newHarness(t)
	header := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	w := h.do("GET", "/api/ai-job-offer", "", header)
	var o JobOffer
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &o) != nil || o.Times != 4 || o.Routine == nil {
		t.Fatalf("offer: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/ai-job-offer", `{"key":"recipe:report","answer":"no"}`, header); w.Code != http.StatusOK {
		t.Fatalf("no: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/ai-job-offer", `{"key":"recipe:report","answer":"later"}`, header); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "opened") {
		t.Fatalf("unknown answer: %d %s", w.Code, w.Body)
	}
}
