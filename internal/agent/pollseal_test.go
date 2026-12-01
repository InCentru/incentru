// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/values"
)

// sealedPoll runs a sealed Poll of the HTTP connector against a server that lists body, and
// returns its output decoded.
func sealedPoll(t *testing.T, a *Agent, id, body, cursor string) (map[string]any, *agentv2.Succeeded) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	t.Cleanup(srv.Close)
	a.onAssign(&agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{
		TaskId: id, SlotClass: "default", SealRunData: true,
		Kind: &agentv2.Task_Poll{Poll: &agentv2.Poll{Connector: "http", Trigger: "poll", Cursor: cursor,
			Connection: &agentv2.Connection{ConfigJson: []byte(`{"base_url":"` + srv.URL + `"}`)},
			ConfigJson: []byte(`{"url":"/","list_path":"items","cursor_field":"seq"}`)}}}})
	s := result(t, a, id).GetSucceeded()
	if s == nil {
		t.Fatalf("poll %s did not succeed", id)
	}
	v, err := values.Decode(s.GetOutputJson())
	if err != nil {
		t.Fatal(err)
	}
	return v.(map[string]any), s
}

func TestASealedPollSealsEachEvent(t *testing.T) {
	a, k := sealer(t)
	out, s := sealedPoll(t, a, "p1",
		`{"items":[{"seq":1,"id":"7","name":"Ana"},{"seq":2,"id":8,"name":"Ben"},{"seq":3,"name":"Cy"}]}`, "0")
	if strings.Contains(string(s.GetOutputJson()), "Ana") {
		t.Fatalf("a value in clear: %s", s.GetOutputJson())
	}
	if out["cursor"] != "3" || out["has_more"] != false || len(out) != 3 {
		t.Fatalf("output %v", out)
	}
	events := out["events"].([]any)
	if len(events) != 3 || len(s.GetSealed()) != 3 {
		t.Fatalf("events %v, blobs %d", events, len(s.GetSealed()))
	}
	wantIDs := []any{"7", "8", nil}
	wantPlain := []string{`{"id":"7","name":"Ana","seq":1}`, `{"id":8,"name":"Ben","seq":2}`, `{"name":"Cy","seq":3}`}
	for i, e := range events {
		entry := e.(map[string]any)
		if entry["id"] != wantIDs[i] {
			t.Errorf("event %d id %v", i, entry["id"])
		}
		d := s.GetSealed()[markerIn(t, entry["event"])]
		plain, err := rundata.OpenAs(k, pollEventContext(k.ID()), d)
		if err != nil || string(plain) != wantPlain[i] {
			t.Errorf("event %d opened %s, %v", i, plain, err)
		}
		// An event's blob is not run data: it does not open where run data does.
		if _, err := rundata.Open(k, d); err == nil {
			t.Errorf("event %d opens as run data", i)
		}
	}

	// A Poll leaves nothing in the run history.
	time.Sleep(100 * time.Millisecond)
	if _, ok, err := a.cfg.History.Get("p1", 1); ok || err != nil {
		t.Fatalf("a Poll was recorded: %v", err)
	}
}

func TestASealedFirstPollKeepsItsCountsClear(t *testing.T) {
	a, _ := sealer(t)
	out, s := sealedPoll(t, a, "p1", `{"items":[{"seq":1,"name":"Ana"},{"seq":2,"name":"Ben"}]}`, "")
	if len(s.GetSealed()) != 0 || len(out["events"].([]any)) != 0 {
		t.Fatalf("a first poll sealed events: %v", out)
	}
	if out["cursor"] != "2" || out["list_found"] != true || out["found"] != int64(2) || out["matched"] != int64(2) ||
		!slices.Equal(out["fields"].([]any), []any{"name", "seq"}) {
		t.Fatalf("output %v", out)
	}
}

func TestSealPollDropsUnknownMembers(t *testing.T) {
	_, k := sealer(t)
	skeleton, blobs, err := sealPoll(k, []byte(`{"events":[],"cursor":"c","has_more":true,"extra":"Ana"}`))
	if err != nil || string(skeleton) != `{"cursor":"c","events":[],"has_more":true}` || len(blobs) != 0 {
		t.Fatalf("%s %v %v", skeleton, blobs, err)
	}
	for _, raw := range []string{`[1]`, `{"events":{"a":1}}`} {
		if _, _, err := sealPoll(k, []byte(raw)); err == nil {
			t.Errorf("%s sealed", raw)
		}
	}
}

func TestHelloDeclaresSealedPollEvents(t *testing.T) {
	a, _ := sealer(t)
	if c := a.hello().GetCapabilities(); !slices.Contains(c, "sealed-poll-events") {
		t.Fatalf("capabilities %v", c)
	}
}

func TestIntakeOpensAPollEvent(t *testing.T) {
	a, k := intakeNode(t)
	event, err := rundata.SealAs(k, pollEventContext(k.ID()), []byte(`{"id":"7","user":{"mail":"a@example.test"}}`))
	if err != nil {
		t.Fatal(err)
	}
	a.onAssign(intakeTask("t1", &agentv2.Intake{Mode: "event", Context: pollEventContext(k.ID()),
		Source: &agentv2.Intake_Sealed{Sealed: event}, DeclaredJson: []byte(intakeDeclared),
		InputMapJson: []byte(`{"email":"user.mail"}`)}))
	r := result(t, a, "t1")
	if got := openMarker(t, k, r, outputOf(t, r)["inputs"]); got["email"] != "a@example.test" || len(got) != 1 {
		t.Fatalf("inputs %v", got)
	}
	// With no input map the whole event goes under `payload`.
	a.onAssign(intakeTask("t2", &agentv2.Intake{Mode: "event", Context: pollEventContext(k.ID()),
		Source: &agentv2.Intake_Sealed{Sealed: event}, DeclaredJson: []byte(`[]`)}))
	r = result(t, a, "t2")
	if got := openMarker(t, k, r, outputOf(t, r)["inputs"]); got["payload"].(map[string]any)["id"] != "7" {
		t.Fatalf("inputs %v", got)
	}
}

func TestIntakeOpensAPollEventOnlyInModeEvent(t *testing.T) {
	a, k := intakeNode(t)
	eventCtx := pollEventContext(k.ID())
	event, _ := rundata.SealAs(k, eventCtx, []byte(`{"email":"a@example.test"}`))
	callCtx := chatContext(chatCall, k.ID(), chatOrg, "c1", "u1")
	call, _ := rundata.SealAs(k, callCtx, []byte(`{"email":"a@example.test"}`))
	plain, _ := rundata.Seal(k, []byte(`{"email":"a@example.test"}`))
	cases := map[string]*agentv2.Intake{
		"an event in mode values":   {Mode: "values", Context: eventCtx, Source: &agentv2.Intake_Sealed{Sealed: event}},
		"an event in mode payload":  {Mode: "payload", Context: eventCtx, Source: &agentv2.Intake_Sealed{Sealed: event}},
		"a chat call in mode event": {Mode: "event", Context: callCtx, Source: &agentv2.Intake_Sealed{Sealed: call}},
		"run data in mode event":    {Mode: "event", Context: eventCtx, Source: &agentv2.Intake_Sealed{Sealed: plain}},
		"run data with no context":  {Mode: "event", Source: &agentv2.Intake_Sealed{Sealed: plain}},
		"a node blob in mode event": {Mode: "event",
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, `{"email":"a@example.test"}`, "")}},
	}
	i := 0
	for name, in := range cases {
		i++
		id := "t" + string(rune('0'+i))
		in.DeclaredJson = []byte(intakeDeclared)
		a.onAssign(intakeTask(id, in))
		if f := result(t, a, id).GetFailed(); f == nil || f.GetError().GetMessage() != "inputs did not open" {
			t.Errorf("%s: %v", name, f)
		}
	}
}
