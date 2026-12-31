// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// refusals drains what the agent sent and returns the LockRefused messages among it.
func refusals(out chan *agentv2.AgentMessage) []*agentv2.LockRefused {
	var got []*agentv2.LockRefused
	for {
		select {
		case m := <-out:
			if r := m.GetLockRefused(); r != nil {
				got = append(got, r)
			}
		default:
			return got
		}
	}
}

func refusedWith(t *testing.T, r *agentv2.Result) {
	t.Helper()
	if r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY || !r.GetFailed().GetNoSideEffects() {
		t.Fatalf("result %v, not a local-policy failure", r)
	}
}

func TestHelloReportsTheLocks(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever, ReadOnly: true}})
	h := a.hello()
	if !h.GetLocks().GetReadOnly() || h.GetLocks().GetOrgKey() != "never" || slices.Contains(h.GetCapabilities(), "org-key") {
		t.Fatalf("hello %v", h)
	}
	a.onCreateOrgKey()
	if a.orgKey() != nil {
		t.Fatal("created the org key under org_key never")
	}
	if b, _ := newAgent(t, "agt_2", Config{}); b.hello().GetLocks() != nil || !slices.Contains(b.hello().GetCapabilities(), "org-key") {
		t.Fatalf("unlocked hello %v", b.hello())
	}
}

func TestAConnectorOutsideTheLockIsRefused(t *testing.T) {
	keys := []string{"echo"}
	a, out := newAgent(t, "agt_1", Config{Locks: locks.Locks{Connectors: &keys}})
	a.onAssign(assign("t1", &agentv2.Invoke{Connector: "sql", Action: "query"}))
	refusedWith(t, result(t, a, "t1"))
	got := refusals(out)
	if len(got) != 1 || got[0].GetLock() != locks.Connectors || got[0].GetTaskId() != "t1" || got[0].GetAttempt() != 1 {
		t.Fatalf("refusals %v", got)
	}
	a.onAssign(assign("t2", &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"hi"}`)}))
	if r := result(t, a, "t2"); r.GetSucceeded() == nil {
		t.Fatalf("echo %v", r)
	}
}

func TestReadOnlyRefusesWrites(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	conn := &agentv2.Connection{ConfigJson: []byte(`{"base_url":"` + srv.URL + `"}`)}
	a, out := newAgent(t, "agt_1", Config{Locks: locks.Locks{ReadOnly: true}})

	a.onAssign(assign("add", &agentv2.Invoke{Connector: "ldap", Action: "add"}))
	refusedWith(t, result(t, a, "add"))
	a.onAssign(assign("post", &agentv2.Invoke{Connector: "http", Action: "request", Connection: conn,
		InputJson: []byte(`{"method":"POST","path":"/"}`)}))
	refusedWith(t, result(t, a, "post"))
	if got := refusals(out); len(got) != 2 || got[1].GetLock() != locks.ReadOnly || got[1].GetTaskId() != "post" {
		t.Fatalf("refusals %v", got)
	}

	a.onAssign(assign("get", &agentv2.Invoke{Connector: "http", Action: "request", Connection: conn,
		InputJson: []byte(`{"path":"/"}`)}))
	if r := result(t, a, "get"); r.GetSucceeded() == nil {
		t.Fatalf("GET %v", r)
	}
	a.onAssign(assign("echo", &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"hi"}`)}))
	if r := result(t, a, "echo"); r.GetSucceeded() == nil {
		t.Fatalf("echo %v", r)
	}
	dry := assign("dry", &agentv2.Invoke{Connector: "ldap", Action: "add", InputJson: []byte(`{"dn":"cn=x"}`)})
	dry.Task.DryRun = true
	a.onAssign(dry)
	if r := result(t, a, "dry"); r.GetSucceeded() == nil {
		t.Fatalf("dry run %v", r)
	}
	if got := refusals(out); len(got) != 0 {
		t.Fatalf("refused reads: %v", got)
	}
}

func TestNoSecretExposureMasksASurface(t *testing.T) {
	a, out := newAgent(t, "agt_1", Config{Locks: locks.Locks{NoSecretExposure: true}})
	as := &agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{TaskId: "s1", SlotClass: "default",
		Egress: &agentv2.Egress{AllowSurface: true},
		Kind:   &agentv2.Task_Surface{Surface: &agentv2.Surface{ValueJson: []byte(`"plain"`)}}}}
	a.onAssign(as)
	r := result(t, a, "s1")
	if string(r.GetSucceeded().GetOutputJson()) != `{"masked":true,"value":"plain"}` {
		t.Fatalf("surface %v", r)
	}
	if got := refusals(out); len(got) != 1 || got[0].GetLock() != locks.NoSecretExposure {
		t.Fatalf("refusals %v", got)
	}
}

func TestALooserMaskingConfigIsRecordedOnce(t *testing.T) {
	a, out := newAgent(t, "agt_1", Config{Locks: locks.Locks{MaskingFloor: "masked"}})
	cfg := &agentv2.AgentConfig{Masking: &agentv2.Masking{Level: "real"}}
	a.applyConfig(cfg)
	a.applyConfig(cfg) // re-applied on every Welcome
	if got := refusals(out); len(got) != 1 || got[0].GetLock() != locks.MaskingFloor {
		t.Fatalf("refusals %v", got)
	}
}

func TestSealedOnlyRefusesClearRunData(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{Locks: locks.Locks{RunData: locks.RunDataSealedOnly}})
	if err := a.setOrgKey("test-org-key-material"); err != nil {
		t.Fatal(err)
	}
	if got := a.hello().GetLocks().GetRunData(); got != locks.RunDataSealedOnly {
		t.Fatalf("hello reports run_data %q", got)
	}
	echo := func() *agentv2.Invoke {
		return &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"hi"}`)}
	}

	a.onAssign(assign("clear", echo()))
	refusedWith(t, result(t, a, "clear"))
	poll := &agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{TaskId: "poll", SlotClass: "default",
		Kind: &agentv2.Task_Poll{Poll: &agentv2.Poll{Connector: "echo", Trigger: "poll"}}}}
	a.onAssign(poll)
	refusedWith(t, result(t, a, "poll"))
	got := refusals(out)
	if len(got) != 2 || got[0].GetLock() != locks.RunData || got[0].GetTaskId() != "clear" || got[1].GetTaskId() != "poll" {
		t.Fatalf("refusals %v", got)
	}

	sealedRun := assign("sealed", echo())
	sealedRun.Task.SealRunData = true
	a.onAssign(sealedRun)
	if r := result(t, a, "sealed"); r.GetSucceeded() == nil || len(r.GetSucceeded().GetSealed()) != 1 {
		t.Fatalf("sealed run step %v", r)
	}
	// A local run's result stays on the machine.
	if r := a.RunLocal(t.Context(), &agentv2.Task{TaskId: "local", Kind: &agentv2.Task_Invoke{Invoke: echo()}}); r.GetSucceeded() == nil {
		t.Fatalf("local run %v", r)
	}
	if got := refusals(out); len(got) != 0 {
		t.Fatalf("refused a sealed or local run: %v", got)
	}
}

// One process has one hook for refused connections and can run several agents. A refusal goes to
// the agent whose task it was.
func TestRefusalGoesToTheAgentOfTheTask(t *testing.T) {
	record := func(dir string) *Agent {
		return &Agent{cfg: Config{Recorder: locks.NewRecorder(dir, nil)}}
	}
	mine, other := t.TempDir(), t.TempDir()
	ctx, _ := withRunning(t.Context(), key{"task_1", 1}, record(mine).cfg.Recorder)
	record(other).RecordRefusal(ctx, locks.EgressAllow, "example.org")
	if b, err := os.ReadFile(filepath.Join(mine, locks.RefusalsFile)); err != nil || !strings.Contains(string(b), "task_1") {
		t.Fatalf("not recorded by the task's agent: %s %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(other, locks.RefusalsFile)); !os.IsNotExist(err) {
		t.Fatal("recorded by the other agent")
	}
}
