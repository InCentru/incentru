// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/history"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/values"
)

// sealer is an agent holding the org key, with a run history.
func sealer(t *testing.T) (*Agent, *rundata.Key) {
	t.Helper()
	return sealerWith(t, "test-org-key-material")
}

// sealerWith is sealer holding the given org key material.
func sealerWith(t *testing.T, material string) (*Agent, *rundata.Key) {
	t.Helper()
	h, err := history.Open(filepath.Join(t.TempDir(), "history"), history.DefaultKeepDays, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := keyHolder(t, "agt_1", Config{History: h})
	if err := a.setOrgKey(material); err != nil {
		t.Fatal(err)
	}
	return a, a.runDataKey()
}

func sealed(t *testing.T, k *rundata.Key, v string) *agentv2.SealedData {
	t.Helper()
	d, err := rundata.Seal(k, []byte(v))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// opened decodes a skeleton and returns its marker ids opened: id → plaintext.
func opened(t *testing.T, k *rundata.Key, blobs map[string]*agentv2.SealedData) map[string]string {
	t.Helper()
	out := map[string]string{}
	for id, d := range blobs {
		plain, err := rundata.Open(k, d)
		if err != nil {
			t.Fatalf("blob %s: %v", id, err)
		}
		out[id] = string(plain)
	}
	return out
}

// recorded waits for a task's first attempt to reach the run history. The agent writes the record
// after it holds the Result, so a test that has the Result may still be ahead of the record.
func recorded(t *testing.T, a *Agent, taskID string) history.Record {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec, ok, err := a.cfg.History.Get(taskID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return rec
		}
		if time.Now().After(deadline) {
			t.Fatalf("no history record for %s", taskID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func markerIn(t *testing.T, v any) string {
	t.Helper()
	m, ok := v.(map[string]any)
	id, _ := m[rundata.Marker].(string)
	if !ok || len(m) != 1 || id == "" {
		t.Fatalf("not a marker: %v", v)
	}
	return id
}

func TestASealedTaskOpensItsScopeAndSealsItsOutput(t *testing.T) {
	a, k := sealer(t)
	scope := &agentv2.Scope{
		InputsJson: []byte(`{"$sealed":"a"}`),
		Sealed:     map[string]*agentv2.SealedData{"a": sealed(t, k, `{"x":1}`)},
	}
	a.onAssign(scoped("inv", scope, func(t *agentv2.Task) {
		t.SealRunData, t.RunId, t.StepId = true, "run_1", "send"
		t.Kind = &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{Connector: "echo", Action: "echo",
			ConfigJson: []byte(`{"message":{"ref":"input","name":"x"}}`)}}
	}))
	s := result(t, a, "inv").GetSucceeded()
	v, err := values.Decode(s.GetOutputJson())
	if err != nil {
		t.Fatal(err)
	}
	id := markerIn(t, v)
	if got := opened(t, k, s.GetSealed()); len(got) != 1 || got[id] != `{"message":1}` {
		t.Fatalf("blobs %v", got)
	}

	// The run history keeps the same ciphertext, with the run and step.
	recorded(t, a, "inv")
	recs, err := a.cfg.History.Find("run_1")
	if err != nil || len(recs) != 1 || recs[0].StepID != "send" || recs[0].Kind != "invoke" || recs[0].Outcome != "succeeded" {
		t.Fatalf("history %+v, %v", recs, err)
	}
	var d agentv2.SealedData
	if err := proto.Unmarshal(recs[0].Sealed[id], &d); err != nil || !proto.Equal(&d, s.GetSealed()[id]) {
		t.Fatalf("history blob %v", err)
	}
	if string(recs[0].Output) != string(s.GetOutputJson()) {
		t.Fatalf("history output %s", recs[0].Output)
	}
}

func TestSealedComputeKeepsItsShape(t *testing.T) {
	a, k := sealer(t)
	compute := func(id string, c *agentv2.Compute) *agentv2.Succeeded {
		a.onAssign(scoped(id, testScope, func(t *agentv2.Task) {
			t.SealRunData = true
			t.Kind = &agentv2.Task_Compute{Compute: c}
		}))
		return result(t, a, id).GetSucceeded()
	}
	s := compute("set", &agentv2.Compute{Kind: &agentv2.Compute_OutputRefJson{OutputRefJson: []byte(`{"ref":"input","name":"price"}`)}})
	v, _ := values.Decode(s.GetOutputJson())
	id := markerIn(t, v.(map[string]any)["value"])
	if got := opened(t, k, s.GetSealed()); got[id] != `2.0` {
		t.Fatalf("value blobs %v", got)
	}

	outputs := `[{"name":"who","value":{"ref":"input","name":"user"}},{"name":"n","value":{"ref":"step","node":"search","path":"output.entries[0].mail"}}]`
	s = compute("outs", &agentv2.Compute{Kind: &agentv2.Compute_RunOutputsJson{RunOutputsJson: []byte(outputs)}})
	v, _ = values.Decode(s.GetOutputJson())
	outs := v.(map[string]any)["outputs"].(map[string]any)
	got := opened(t, k, s.GetSealed())
	if len(outs) != 2 || len(got) != 2 || got[markerIn(t, outs["who"])] != `"ana"` || got[markerIn(t, outs["n"])] != `"a@x"` {
		t.Fatalf("outputs %s, blobs %v", s.GetOutputJson(), got)
	}
}

func TestASealedFailureSealsItsMessage(t *testing.T) {
	a, k := sealer(t)
	task := &agentv2.Task{TaskId: "bad", SealRunData: true, RunId: "run_2", Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
		Connector: "secret", Action: "generate", InputJson: []byte(`{"length":2}`)}}}
	a.onAssign(&agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: task})
	e := result(t, a, "bad").GetFailed().GetError()
	if e.GetMessage() != "" || e.GetMessageSealed() == nil {
		t.Fatalf("error %v", e)
	}
	plain, err := rundata.Open(k, e.GetMessageSealed())
	if err != nil || len(plain) == 0 {
		t.Fatalf("message %q, %v", plain, err)
	}
	rec := recorded(t, a, "bad")
	if rec.Outcome != "failed" || rec.ErrorCode == "" || len(rec.MessageSealed) == 0 {
		t.Fatalf("history %+v", rec)
	}
}

func TestASealedTaskWithoutTheKeyIsReleased(t *testing.T) {
	invoke := func(t *agentv2.Task) {
		t.Kind = &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"hi"}`)}}
	}
	want := agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE

	noKey, _ := newAgent(t, "agt_1", Config{})
	noKey.onAssign(scoped("seal", nil, func(t *agentv2.Task) { t.SealRunData = true; invoke(t) }))
	if r := result(t, noKey, "seal"); r.GetReleased().GetReason() != want {
		t.Fatalf("no key: %v", r)
	}

	a, _ := sealer(t)
	other, _ := rundata.NewKey("another-org-key")
	scope := &agentv2.Scope{Sealed: map[string]*agentv2.SealedData{"a": sealed(t, other, `1`)}}
	a.onAssign(scoped("other", scope, invoke)) // a non-empty Scope.sealed seals without the flag
	if r := result(t, a, "other"); r.GetReleased().GetReason() != want {
		t.Fatalf("another key: %v", r)
	}
}

func TestHelloDeclaresSealedRunData(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	if c := a.hello().GetCapabilities(); !slices.Contains(c, "org-key") || !slices.Contains(c, "sealed-run-data") {
		t.Fatalf("capabilities %v", c)
	}
}
