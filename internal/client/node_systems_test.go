// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"strings"
	"testing"
)

type systemsOps struct {
	fakeOps
	told bool
}

func (o *systemsOps) Join(_ context.Context, _, _ string, tell bool) (JoinResult, error) {
	o.told = tell
	return JoinResult{}, nil
}

func (o *systemsOps) SetNodeSystems(_ context.Context, on bool) (NodeView, error) {
	o.told = on
	return NodeView{SystemsTold: on}, nil
}

func TestJoinAndChangeWhichSystemsAreShared(t *testing.T) {
	h := newHarness(t)
	ops := &systemsOps{told: true}
	h.s.ops = ops
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	if w := h.do("POST", "/api/join", `{"setup_key":"key"}`, auth); w.Code != 200 || ops.told {
		t.Fatal(w.Code, w.Body)
	}
	if w := h.do("POST", "/api/join", `{"setup_key":"key","tell_systems":true}`, auth); w.Code != 200 || !ops.told {
		t.Fatal(w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/node/systems", `{"on":false}`, nil); w.Code != 401 || !ops.told {
		t.Fatal(w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/node/systems", `{"on":false}`, auth); w.Code != 200 || ops.told || !strings.Contains(w.Body.String(), `"systems_told":false`) {
		t.Fatal(w.Code, w.Body)
	}
}
