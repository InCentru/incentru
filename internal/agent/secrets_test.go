// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// newAgent is an agent with an identity and a stream writer the test reads.
func newAgent(t *testing.T, id string, cfg Config) (*Agent, chan *agentv2.AgentMessage) {
	t.Helper()
	state, err := identity.New("https://cp.test", id)
	if err != nil {
		t.Fatal(err)
	}
	state.AgentID = id
	cfg.State, cfg.Slots = state, 2
	if cfg.Registry == nil {
		cfg.Registry = connector.Builtin()
	}
	if cfg.Store == nil {
		if cfg.Store, err = identity.Open(filepath.Join(t.TempDir(), "state")); err != nil {
			t.Fatal(err)
		}
	}
	a := New(cfg)
	out := make(chan *agentv2.AgentMessage, 8)
	a.out = out
	return a, out
}

// keyHolder is an agent the control plane lets hold the org key.
func keyHolder(t *testing.T, id string, cfg Config) (*Agent, chan *agentv2.AgentMessage) {
	t.Helper()
	a, out := newAgent(t, id, cfg)
	a.onWelcome(&agentv2.Welcome{MayHoldOrgKey: true})
	return a, out
}

func wrapped(t *testing.T, out chan *agentv2.AgentMessage) *agentv2.OrgKeyWrapped {
	t.Helper()
	select {
	case m := <-out:
		if w := m.GetOrgKeyWrapped(); w != nil {
			return w
		}
		t.Fatalf("sent %v", m)
	default:
		t.Fatal("sent nothing")
	}
	return nil
}

// The first agent creates the org key; a second gets it through the first, via the control plane.
func TestTheOrgKeyIsCreatedThenShared(t *testing.T) {
	first, out1 := keyHolder(t, "agt_1", Config{})
	first.onCreateOrgKey()
	own := wrapped(t, out1)
	if own.GetAgentId() != "agt_1" || first.orgKey() == nil {
		t.Fatalf("no key created: %v", own)
	}

	second, _ := keyHolder(t, "agt_2", Config{})
	spki, _ := second.state.EncryptionPublicKey()
	first.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki})
	copyFor2 := wrapped(t, out1)
	second.onOrgKey(&agentv2.OrgKey{AgentId: copyFor2.GetAgentId(), KeyId: copyFor2.GetKeyId(), Wrapped: copyFor2.GetWrapped()})
	if second.orgKey() == nil || second.orgKey().KeyID() != first.orgKey().KeyID() {
		t.Fatal("the second agent does not hold the org key")
	}
}

func TestSharingCanBeLockedOff(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyHold}})
	a.onCreateOrgKey()
	wrapped(t, out)
	a.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: []byte("x")})
	select {
	case m := <-out:
		if r := m.GetLockRefused(); r == nil || r.GetLock() != locks.OrgKey {
			t.Fatalf("sent %v, not a LockRefused", m)
		}
	default:
		t.Fatal("the refusal was not reported")
	}
	select {
	case m := <-out:
		t.Fatalf("shared with sharing locked off: %v", m)
	default:
	}
}

// A console-sealed secret becomes a reference under the org key, which a task then resolves; the
// value never appears in the output.
func TestASealedConnectionSecretIsResolvedAndScrubbed(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{})
	a.onCreateOrgKey()
	wrapped(t, out)
	spki, _ := a.state.EncryptionPublicKey()
	blob, _ := secrets.Seal(spki, "hunter2-password", secrets.SealInfo)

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

	config, _ := json.Marshal(map[string]any{"prefix": map[string]any{"secret_ref": sealed.Refs["prefix"]}})
	a.onAssign(assign("use", &agentv2.Invoke{
		Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"-ok"}`),
		Connection: &agentv2.Connection{Id: "42", ConfigJson: config},
	}))
	if got := string(result(t, a, "use").GetSucceeded().GetOutputJson()); got != `{"message":"***-ok"}` {
		t.Fatalf("output %s", got)
	}

	// The same reference presented as another connection's secret is refused.
	a.onAssign(assign("moved", &agentv2.Invoke{
		Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"x"}`),
		Connection: &agentv2.Connection{Id: "43", ConfigJson: config},
	}))
	if got := result(t, a, "moved").GetReleased().GetReason(); got != agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE {
		t.Fatalf("a secret bound to connection 42 was used for 43: %v", got)
	}
}

func TestANamedSecretComesFromTheEnvironment(t *testing.T) {
	lookup := LocalSecrets(func(k string) string {
		if k == "INCENTRU_SECRET_SMTP_PASSWORD" {
			return "from-env-secret"
		}
		return ""
	}, "")
	a, _ := newAgent(t, "agt_1", Config{Secrets: lookup})
	a.onAssign(assign("named", &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":null}`),
		Secrets: []*agentv2.SecretSlot{{Pointer: "/message", Parts: []*agentv2.SecretPart{{Kind: &agentv2.SecretPart_SecretName{SecretName: "smtp.password"}}}}}}))
	if got := string(result(t, a, "named").GetSucceeded().GetOutputJson()); got != `{"message":"***"}` {
		t.Fatalf("output %s", got)
	}
}

// A test, discovery and search run against the connection with its secrets resolved; a connector
// that cannot search is released.
func TestConnectionOpsRunWithTheConnectionsSecrets(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{})
	a.onCreateOrgKey()
	wrapped(t, out)
	ref, _ := a.orgKey().Put(ConnectionSecretName("7", "prefix"), "secret-prefix:")
	conn := &agentv2.Connection{Id: "7", ConfigJson: []byte(`{"prefix":{"secret_ref":"` + ref + `"}}`)}
	run := func(id string, kind isTaskKind) *agentv2.Result {
		task := &agentv2.Task{TaskId: id}
		kind.set(task)
		a.onAssign(&agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: task})
		return result(t, a, id)
	}

	if got := string(run("test", testKind{&agentv2.TestConnection{Connector: "echo", Connection: conn}}).GetSucceeded().GetOutputJson()); got != `{"ok":true,"prefix":"***"}` {
		t.Fatalf("test output %s", got)
	}
	if run("discover", discoverKind{&agentv2.Discover{Connector: "echo", Connection: conn}}).GetSucceeded() == nil {
		t.Fatal("discovery did not succeed")
	}
	got := string(run("search", searchKind{&agentv2.Search{Connector: "echo", Connection: conn, Query: "ann"}}).GetSucceeded().GetOutputJson())
	if got != `{"has_more":false,"items":[{"text":"***ann"}]}` {
		t.Fatalf("search output %s", got)
	}
	if r := run("nosearch", searchKind{&agentv2.Search{Connector: "noop", Query: "x"}}); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED {
		t.Fatalf("a connector without search: %v", r)
	}
}

type isTaskKind interface{ set(*agentv2.Task) }
type testKind struct{ m *agentv2.TestConnection }
type discoverKind struct{ m *agentv2.Discover }
type searchKind struct{ m *agentv2.Search }

func (k testKind) set(t *agentv2.Task)     { t.Kind = &agentv2.Task_TestConnection{TestConnection: k.m} }
func (k discoverKind) set(t *agentv2.Task) { t.Kind = &agentv2.Task_Discover{Discover: k.m} }
func (k searchKind) set(t *agentv2.Task)   { t.Kind = &agentv2.Task_Search{Search: k.m} }

// A generated password reaches a later task's slot; a connection's secret never does.
func TestAGeneratedPasswordResolvesInASlotAndAConnectionSecretDoesNot(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{})
	a.onCreateOrgKey()
	wrapped(t, out)
	a.onAssign(assign("gen", &agentv2.Invoke{Connector: "secret", Action: "generate", InputJson: []byte(`{"length":12}`)}))
	var gen struct {
		Ref string `json:"secret_ref"`
	}
	if err := json.Unmarshal(result(t, a, "gen").GetSucceeded().GetOutputJson(), &gen); err != nil || gen.Ref == "" {
		t.Fatalf("generate: %v", err)
	}
	use := func(id, ref string) *agentv2.Result {
		a.onAssign(assign(id, &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":null}`),
			Secrets: []*agentv2.SecretSlot{{Pointer: "/message", Parts: []*agentv2.SecretPart{{Kind: &agentv2.SecretPart_Sealed{Sealed: ref}}}}}}))
		return result(t, a, id)
	}
	if got := string(use("use", gen.Ref).GetSucceeded().GetOutputJson()); got != `{"message":"***"}` {
		t.Fatalf("output %s", got)
	}
	connRef, _ := a.orgKey().Put(ConnectionSecretName("42", "bind_password"), "directory-password")
	if r := use("steal", connRef); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE {
		t.Fatalf("a connection secret was put in a slot: %v", r)
	}
}

// A ForEach runs its items in order; a failing item stops it and reports the results before it.
func TestAForEachRunsItsItemsAndReportsThoseBeforeAFailure(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{})
	a.onCreateOrgKey()
	wrapped(t, out)
	echo := func(msg string) *agentv2.Invoke {
		return &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"` + msg + `"}`)}
	}
	forEach := func(id string, items ...*agentv2.Invoke) *agentv2.Result {
		task := &agentv2.Task{TaskId: id, IdempotencyKey: "step-1", Kind: &agentv2.Task_ForEach{ForEach: &agentv2.ForEach{Items: items}}}
		a.onAssign(&agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: task})
		return result(t, a, id)
	}

	if got := string(forEach("ok", echo("a"), echo("b")).GetSucceeded().GetOutputJson()); got != `{"count":2,"results":[{"message":"a"},{"message":"b"}]}` {
		t.Fatalf("output %s", got)
	}
	bad := &agentv2.Invoke{Connector: "secret", Action: "generate", InputJson: []byte(`{"length":2}`)}
	f := forEach("bad", echo("a"), bad, echo("c")).GetFailed()
	if f == nil || string(f.GetOutputJson()) != `{"results":[{"message":"a"}]}` || f.GetNoSideEffects() ||
		!strings.HasPrefix(f.GetError().GetMessage(), "item 1: ") {
		t.Fatalf("failed %v", f)
	}
	if r := forEach("unknown", echo("a"), &agentv2.Invoke{Connector: "nope", Action: "x"}); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED {
		t.Fatalf("an unknown connector: %v", r)
	}
}
