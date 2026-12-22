// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func (fakeOps) Routines(context.Context) ([]RoutineSummary, error) {
	return []RoutineSummary{{ID: "morning-check", Name: "Morning check", On: true, Starts: "schedule", When: "Every day at 08:00"}}, nil
}

func (fakeOps) SetRoutineOn(_ context.Context, id string, on bool) (RoutineSummary, error) {
	if id != "morning-check" {
		return RoutineSummary{}, Problemf(http.StatusNotFound, "There is no such routine, or it is no longer there.")
	}
	return RoutineSummary{ID: id, Name: "Morning check", On: on}, nil
}

func (fakeOps) RunRoutine(_ context.Context, id string) (RoutineRun, error) {
	return RoutineRun{ID: "0123456789abcdef", Routine: id, State: "nothing", Headline: "All fine"}, nil
}

func TestRoutinesListTurnOffAndRun(t *testing.T) {
	h := newHarness(t)
	header := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	w := h.do("GET", "/api/routines", "", header)
	var list []RoutineSummary
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 1 || list[0].When != "Every day at 08:00" {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	w = h.do("PUT", "/api/routines/morning-check/on", `{"on":false}`, header)
	var s RoutineSummary
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.On {
		t.Fatalf("off: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/routines/nope/on", `{"on":true}`, header); w.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d", w.Code)
	}
	w = h.do("POST", "/api/routines/morning-check/run", "", header)
	var run RoutineRun
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &run) != nil || run.Headline != "All fine" {
		t.Fatalf("run: %d %s", w.Code, w.Body)
	}
}

func (fakeOps) UnseenRoutineRuns(context.Context) ([]RoutineRun, error) { return nil, nil }

func (fakeOps) SeeRoutineRun(_ context.Context, id string) error {
	if id != "0123456789abcdef" {
		return Problemf(http.StatusNotFound, "There is no such run, or it is no longer kept.")
	}
	return nil
}

func TestRoutineFindingsAndMarkingThemSeen(t *testing.T) {
	h := newHarness(t)
	header := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	if w := h.do("GET", "/api/routine-findings", "", header); w.Code != http.StatusOK || w.Body.String() != "[]\n" && w.Body.String() != "[]" {
		t.Fatalf("findings: %d %q", w.Code, w.Body)
	}
	if w := h.do("POST", "/api/routine-runs/0123456789abcdef/seen", "", header); w.Code != http.StatusOK {
		t.Fatalf("seen: %d %s", w.Code, w.Body)
	}
	if w := h.do("POST", "/api/routine-runs/nope/seen", "", header); w.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d", w.Code)
	}
}
