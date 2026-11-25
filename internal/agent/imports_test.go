// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// stateDir returns an owner-only directory, as a state directory must be.
func stateDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// chosenImport keeps one local connection with a secret field in dir, chosen for org_1.
func chosenImport(t *testing.T, dir string) local.Connection {
	t.Helper()
	store, err := local.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	c := local.Connection{ID: local.NewID(), Name: "mail", Connector: "echo",
		Config: map[string]any{"host": "mail.test"},
		Import: &local.ImportChoice{OrgID: "org_1", Import: true, Personal: true, At: time.Now().UTC()}}
	if err := local.SetSecret(env, &c, "prefix", "hunter2-password"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(local.Data{Connections: []local.Connection{c}}); err != nil {
		t.Fatal(err)
	}
	return c
}

// A chosen connection goes to the control plane with its secret sealed to this agent's own key;
// the Seal task the control plane answers with re-seals it under the org key, and a task then
// resolves it. The answer is recorded and nothing is pending after it.
func TestAChosenConnectionIsImportedAndResealed(t *testing.T) {
	dir := stateDir(t)
	c := chosenImport(t, dir)
	a, out := keyHolder(t, "agt_1", Config{StateDir: dir})
	a.state.OrgID = "org_1"
	a.onCreateOrgKey()
	wrapped(t, out)

	a.maybeSendImports(time.Now(), true)
	var sent *agentv2.ImportConnections
	select {
	case m := <-out:
		sent = m.GetImportConnections()
	default:
	}
	if len(sent.GetConnections()) != 1 {
		t.Fatalf("sent %v", sent)
	}
	got := sent.GetConnections()[0]
	if got.GetLocalId() != c.ID || got.GetName() != "mail" || !got.GetPersonal() {
		t.Fatalf("sent %v", got)
	}
	var config map[string]any
	if err := json.Unmarshal(got.GetConfigJson(), &config); err != nil || config["host"] != "mail.test" {
		t.Fatalf("config %s: %v", got.GetConfigJson(), err)
	}
	blob, _ := config["prefix"].(map[string]any)["sealed"].(string)
	private, _ := a.state.EncryptionPrivateKey()
	if v, err := secrets.Unseal(private, blob, secrets.SealInfo); err != nil || v != "hunter2-password" {
		t.Fatalf("the sealed field opens to %q: %v", v, err)
	}

	a.onAssign(&agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{
		TaskId: "seal", Kind: &agentv2.Task_Seal{Seal: &agentv2.Seal{
			Connector: "echo", ConnectionId: "42",
			Fields: []*agentv2.SealedField{{Field: "prefix", Sealed: []byte(blob)}},
		}}}})
	var sealed struct {
		Refs map[string]string `json:"refs"`
	}
	if err := json.Unmarshal(result(t, a, "seal").GetSucceeded().GetOutputJson(), &sealed); err != nil || sealed.Refs["prefix"] == "" {
		t.Fatalf("seal output: %v", err)
	}
	use, _ := json.Marshal(map[string]any{"prefix": map[string]any{"secret_ref": sealed.Refs["prefix"]}})
	a.onAssign(assign("use", &agentv2.Invoke{
		Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"-ok"}`),
		Connection: &agentv2.Connection{Id: "42", ConfigJson: use},
	}))
	if got := string(result(t, a, "use").GetSucceeded().GetOutputJson()); got != `{"message":"***-ok"}` {
		t.Fatalf("output %s", got)
	}

	a.onImportResult(&agentv2.ImportResult{Outcomes: []*agentv2.ImportOutcome{
		{LocalId: c.ID, ConnectionId: "42", Name: "mail"},
	}})
	answers, err := local.LoadImports(dir)
	if err != nil || answers.OrgID != "org_1" || answers.Done[c.ID].ConnectionID != "42" {
		t.Fatalf("answers %+v: %v", answers, err)
	}
	if pending, err := a.pendingImports(); err != nil || len(pending) != 0 {
		t.Fatalf("still pending: %v %v", pending, err)
	}
}

// A node the control plane does not let hold the org key could not seal an import: it sends none.
func TestImportsWaitWhileTheNodeMayNotHoldTheOrgKey(t *testing.T) {
	dir := stateDir(t)
	chosenImport(t, dir)
	a, out := newAgent(t, "agt_1", Config{StateDir: dir})
	a.state.OrgID = "org_1"
	a.onWelcome(&agentv2.Welcome{MayHoldOrgKey: false})
	a.maybeSendImports(time.Now(), true)
	select {
	case m := <-out:
		t.Fatalf("sent %v", m)
	default:
	}
}
