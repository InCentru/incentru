// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func (fakeOps) AIUsage(context.Context) (*AIUsage, error) {
	return &AIUsage{Days: 30, Tasks: 2, Routines: 10, Tokens: 10000, PerJob: 890}, nil
}

func TestAIUsage(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/api/ai-usage", "", map[string]string{"Authorization": "Bearer " + h.session()})
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"days":30,"tasks":2,"routines":10,"tokens":10000,"per_job":890}` {
		t.Fatalf("usage: %d %s", w.Code, w.Body)
	}
}
