// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/fingerprint"
	"github.com/InCentru/incentru/internal/intake"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

const intakeDeclared = `[{"name":"email","type":"string","required":true,"searchable":true},{"name":"count","type":"integer"}]`

// sealToNode seals text to a's encryption key, as the browser does.
func sealToNode(t *testing.T, a *Agent, text, info string) []byte {
	t.Helper()
	private, err := a.state.EncryptionPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(private.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	blob, err := secrets.Seal(spki, text, info)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(blob)
}

// intakeNode holds a real org key (fingerprints need its 32 bytes) and an encryption key.
func intakeNode(t *testing.T) (*Agent, *rundata.Key) {
	t.Helper()
	a, _ := keyHolder(t, "agt_1", Config{})
	if err := a.setOrgKey(base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))); err != nil {
		t.Fatal(err)
	}
	a.state.OrgID = chatOrg
	return a, a.runDataKey()
}

func intakeTask(id string, in *agentv2.Intake) *agentv2.Assign {
	return &agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{
		TaskId: id, SlotClass: "default", Kind: &agentv2.Task_Intake{Intake: in}}}
}

// openMarker opens the blob a marker in an intake's output names.
func openMarker(t *testing.T, k *rundata.Key, r *agentv2.Result, marker any) map[string]any {
	t.Helper()
	id := marker.(map[string]any)[rundata.Marker].(string)
	d := r.GetSucceeded().GetSealed()[id]
	if d == nil {
		t.Fatalf("no blob %s in %v", id, r.GetSucceeded().GetSealed())
	}
	plain, err := rundata.Open(k, d)
	if err != nil {
		t.Fatal(err)
	}
	v, err := values.Decode(plain)
	if err != nil {
		t.Fatal(err)
	}
	return v.(map[string]any)
}

func TestIntakeOpensPreparesAndSealsValues(t *testing.T) {
	a, k := intakeNode(t)
	a.onAssign(intakeTask("t1", &agentv2.Intake{Mode: "values", Info: secrets.RunInputsSealInfo,
		Source:       &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, `{"email":" Ada@Example.test ","count":"3"}`, secrets.RunInputsSealInfo)},
		DeclaredJson: []byte(intakeDeclared)}))
	r := result(t, a, "t1")
	out := outputOf(t, r)
	if got := openMarker(t, k, r, out["inputs"]); got["email"] != " Ada@Example.test " || got["count"] != int64(3) {
		t.Fatalf("inputs %v", got)
	}
	want, _ := fingerprint.Hashes(a.orgKeys().cur().material, "run-search", "runs", [][]byte{[]byte("ada@example.test")})
	search := out["search"].([]any)
	if len(search) != 1 || search[0].(map[string]any)["field"] != "email" || search[0].(map[string]any)["hash"] != want[0] {
		t.Fatalf("search %v, want %v", search, want)
	}
	if out["key_id"] != secrets.KeyID(a.orgKeys().cur().material) || len(r.GetSucceeded().GetSealed()) != 1 {
		t.Fatalf("output %v", out)
	}
	if strings.Contains(string(r.GetSucceeded().GetOutputJson()), "Ada") {
		t.Fatalf("the output carries a value: %s", r.GetSucceeded().GetOutputJson())
	}
}

const (
	editDeclared = `[{"name":"dn","type":"string","required":true},{"name":"changes","type":"object","required":true}]`
	editAllows   = `{"scopes":["ou=people,dc=example,dc=org"],"attributes":["mail"]}`
	editInputs   = `{"dn":"uid=ana,ou=people,dc=example,dc=org","changes":{"mail":{"op":"replace","values":["ana@example.com"]}}}`
)

func TestIntakeChecksADirectoryEdit(t *testing.T) {
	a, k := intakeNode(t)
	a.onAssign(intakeTask("t1", &agentv2.Intake{Mode: "edit", Info: secrets.DirectoryEditSealInfo,
		Source:       &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, editInputs, secrets.DirectoryEditSealInfo)},
		DeclaredJson: []byte(editDeclared), EditJson: []byte(editAllows)}))
	r := result(t, a, "t1")
	out := outputOf(t, r)
	got := openMarker(t, k, r, out["inputs"])
	if got["dn"] != "uid=ana,ou=people,dc=example,dc=org" || got["changes"].(map[string]any)["mail"] == nil {
		t.Fatalf("inputs %v", got)
	}
	if search, ok := out["search"].([]any); !ok || len(search) != 0 {
		t.Fatalf("search %v", out["search"])
	}
	if o := string(r.GetSucceeded().GetOutputJson()); strings.Contains(o, "ana") || strings.Contains(o, "people") {
		t.Fatalf("the output carries a value: %s", o)
	}
}

func TestIntakeMapsAWebhookPayload(t *testing.T) {
	a, k := intakeNode(t)
	// body_b64 of {"user":{"email":"a@example.test"}}
	env := `{"content_type":"application/json","body_b64":"eyJ1c2VyIjp7ImVtYWlsIjoiYUBleGFtcGxlLnRlc3QifX0="}`
	a.onAssign(intakeTask("t1", &agentv2.Intake{Mode: "payload", Info: secrets.WebhookSealInfo,
		Source:       &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, env, secrets.WebhookSealInfo)},
		DeclaredJson: []byte(intakeDeclared), InputMapJson: []byte(`{"email":"payload.user.email"}`)}))
	r := result(t, a, "t1")
	if got := openMarker(t, k, r, outputOf(t, r)["inputs"]); got["email"] != "a@example.test" {
		t.Fatalf("inputs %v", got)
	}
}

func TestIntakeRowsDedupAndLedger(t *testing.T) {
	a, k := intakeNode(t)
	rows := `[{"email":"a@example.test"},{"email":"b@example.test","count":2},{"email":"a@example.test"}]`
	a.onAssign(intakeTask("t1", &agentv2.Intake{Mode: "rows", Info: secrets.BulkRowsSealInfo, FingerprintScope: "workflow:9",
		Source:       &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, rows, secrets.BulkRowsSealInfo)},
		DeclaredJson: []byte(intakeDeclared)}))
	r := result(t, a, "t1")
	got := outputOf(t, r)["rows"].([]any)
	row := func(i int) map[string]any { return got[i].(map[string]any) }
	if len(got) != 3 || row(2)["duplicate_of"] != float64(0) || row(2)["inputs"] == nil || row(0)["duplicate_of"] != nil {
		t.Fatalf("rows %v", got)
	}
	if len(r.GetSucceeded().GetSealed()) != 3 || openMarker(t, k, r, row(1)["inputs"])["count"] != int64(2) {
		t.Fatalf("blobs %v", r.GetSucceeded().GetSealed())
	}
	want, _ := fingerprint.Hashes(a.orgKeys().cur().material, "bulk-row", "workflow:9", [][]byte{[]byte(`{"email":"a@example.test"}`)})
	if row(0)["ledger"] != want[0] || row(2)["ledger"] != want[0] {
		t.Fatalf("ledger %v, want %s", got, want[0])
	}
}

func TestIntakeRefusalsQuoteNoValue(t *testing.T) {
	a, _ := intakeNode(t)
	cases := []struct {
		want string
		in   *agentv2.Intake
	}{
		// sealed for another purpose
		{"inputs did not open", &agentv2.Intake{Mode: "values", Info: secrets.WebhookSealInfo,
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, `{"email":"secret"}`, secrets.WebhookSealInfo)}}},
		{"inputs did not open", &agentv2.Intake{Mode: "values", Info: secrets.RunInputsSealInfo,
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, `{"email":"secret"}`, secrets.BulkRowsSealInfo)}}},
		{"input 'count' must be an integer", &agentv2.Intake{Mode: "values", Info: secrets.RunInputsSealInfo, DeclaredJson: []byte(intakeDeclared),
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, `{"email":"a","count":"secret"}`, secrets.RunInputsSealInfo)}}},
		{intake.EditScopeMessage, &agentv2.Intake{Mode: "edit", Info: secrets.DirectoryEditSealInfo, DeclaredJson: []byte(editDeclared), EditJson: []byte(editAllows),
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, `{"dn":"uid=ana,ou=admins,dc=example,dc=org","changes":{"mail":{}}}`, secrets.DirectoryEditSealInfo)}}},
		// a directory edit and run inputs never open as each other
		{"inputs did not open", &agentv2.Intake{Mode: "edit", Info: secrets.RunInputsSealInfo, DeclaredJson: []byte(editDeclared), EditJson: []byte(editAllows),
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, editInputs, secrets.RunInputsSealInfo)}}},
		{"inputs did not open", &agentv2.Intake{Mode: "values", Info: secrets.DirectoryEditSealInfo, DeclaredJson: []byte(editDeclared),
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, editInputs, secrets.DirectoryEditSealInfo)}}},
		{"inputs did not open", &agentv2.Intake{Mode: "edit", Info: secrets.DirectoryEditSealInfo, DeclaredJson: []byte(editDeclared), EditJson: []byte(editAllows),
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, editInputs, secrets.RunInputsSealInfo)}}},
		{"edit_json is not a JSON object of scopes and attributes", &agentv2.Intake{Mode: "edit", Info: secrets.DirectoryEditSealInfo, DeclaredJson: []byte(editDeclared), EditJson: []byte(`[1]`),
			Source: &agentv2.Intake_SealedForNode{SealedForNode: sealToNode(t, a, editInputs, secrets.DirectoryEditSealInfo)}}},
	}
	for i, c := range cases {
		want, in := c.want, c.in
		id := "t" + string(rune('1'+i))
		a.onAssign(intakeTask(id, in))
		f := result(t, a, id).GetFailed()
		if f == nil || f.GetError().GetMessage() != want || f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
			t.Errorf("%s: got %v", want, f)
		}
	}
}

func TestIntakeOpensOnlyAChatCallBlob(t *testing.T) {
	a, k := intakeNode(t)
	callCtx := chatContext(chatCall, k.ID(), chatOrg, "c1", "u1")
	d, err := rundata.SealAs(k, callCtx, []byte(`{"email":"a@example.test"}`))
	if err != nil {
		t.Fatal(err)
	}
	a.onAssign(intakeTask("t1", &agentv2.Intake{Mode: "values", Context: callCtx,
		Source: &agentv2.Intake_Sealed{Sealed: d}, DeclaredJson: []byte(intakeDeclared)}))
	r := result(t, a, "t1")
	if got := openMarker(t, k, r, outputOf(t, r)["inputs"]); got["email"] != "a@example.test" {
		t.Fatalf("inputs %v", got)
	}

	stateCtx := chatContext(chatState, k.ID(), chatOrg, "c1", "u1")
	s, _ := rundata.SealAs(k, stateCtx, []byte(`{"email":"a@example.test"}`))
	a.onAssign(intakeTask("t2", &agentv2.Intake{Mode: "values", Context: stateCtx, Source: &agentv2.Intake_Sealed{Sealed: s}}))
	if f := result(t, a, "t2").GetFailed(); f == nil || f.GetError().GetMessage() != "inputs did not open" {
		t.Fatalf("a state blob: %v", f)
	}
	other := &agentv2.Task{Kind: &agentv2.Task_Intake{Intake: &agentv2.Intake{Source: &agentv2.Intake_Sealed{Sealed: &agentv2.SealedData{KeyId: "other"}}}}}
	if got := a.check(other); got != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("another key: %v", got)
	}
}

func TestHelloDeclaresIntake(t *testing.T) {
	a, _ := intakeNode(t)
	caps := a.hello().GetCapabilities()
	if !slices.Contains(caps, "intake") || !slices.Contains(caps, "intake-cohort") || !slices.Contains(caps, "intake-edit") || !slices.Contains(caps, "sealed-message") {
		t.Fatalf("capabilities %v", caps)
	}
}

// TestASealedChatOpensASealedMessageAndSealsRunInputs: the typed message reaches the model in
// clear only inside the node, and a run_workflow call's arguments leave as a marker plus a call
// blob that an Intake then opens as the run's inputs.
func TestASealedChatOpensASealedMessageAndSealsRunInputs(t *testing.T) {
	a, k := intakeNode(t)
	srv, seen := fakeModel(t, 200, `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":[
		{"id":"c1","type":"function","function":{"name":"run_workflow_10","arguments":"{\"email\":\"a@example.test\"}"}},
		{"id":"c2","type":"function","function":{"name":"try_workflow","arguments":"{\"definition\":{},\"inputs\":{\"email\":\"b@example.test\"}}"}},
		{"id":"c3","type":"function","function":{"name":"run_workflow_11","arguments":"not json"}}]}}]}`)
	var parts map[string]any
	_ = json.Unmarshal(smallParts(t), &parts)
	parts["seal_args"] = map[string]any{"run_workflow_10": "", "try_workflow": "/inputs", "run_workflow_11": ""}
	pj, _ := json.Marshal(parts)
	msg, _ := json.Marshal([]any{map[string]any{"role": "user", "sealed": string(sealToNode(t, a, "run it for a@example.test", secrets.ChatMessageSealInfo))}})
	a.onAssign(chatTask("t1", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: pj, AppendJson: msg}))
	out := outputOf(t, result(t, a, "t1"))
	if len(*seen) != 1 || !strings.Contains((*seen)[0], "run it for a@example.test") {
		t.Fatalf("the model was sent %v", *seen)
	}
	if said := out["said"].([]any); len(said) != 1 || openChat(t, k, chatMessage, "c1", "u1", said[0]) != "run it for a@example.test" {
		t.Fatalf("said %v", out["said"])
	}
	calls := out["calls"].([]any)
	callBlob := func(i int) (string, *agentv2.SealedData) {
		c := calls[i].(map[string]any)
		args := c["function"].(map[string]any)["arguments"].(string)
		if strings.Contains(args, "example.test") {
			t.Fatalf("call %d leaves in clear: %s", i, args)
		}
		var marker struct {
			Sealed string `json:"$sealed"`
		}
		if i := strings.Index(args, `{"$sealed":`); i >= 0 {
			_ = json.NewDecoder(strings.NewReader(args[i:])).Decode(&marker)
		}
		blob, ok := out["blobs"].(map[string]any)[marker.Sealed]
		if !ok {
			t.Fatalf("call %d has no blob in blobs", i)
		}
		return args, blobOf(t, blob)
	}
	args, blob := callBlob(0)
	if !strings.HasPrefix(args, `{"$sealed":`) {
		t.Fatalf("whole args %s", args)
	}
	callCtx := chatContext(chatCall, k.ID(), chatOrg, "c1", "u1")
	a.onAssign(intakeTask("t2", &agentv2.Intake{Mode: "values", Context: callCtx,
		Source: &agentv2.Intake_Sealed{Sealed: blob}, DeclaredJson: []byte(intakeDeclared)}))
	r := result(t, a, "t2")
	if got := openMarker(t, k, r, outputOf(t, r)["inputs"]); got["email"] != "a@example.test" {
		t.Fatalf("intake of the call blob: %v", got)
	}
	if args, _ := callBlob(1); !strings.HasPrefix(args, `{"definition":{},"inputs":{"$sealed":`) {
		t.Fatalf("pointer args %s", args)
	}
	if _, blob := callBlob(2); blob == nil {
		t.Fatal("unparsable args were not sealed")
	}
}
