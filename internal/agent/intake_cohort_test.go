// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/fingerprint"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
)

// runOutputs seals each output under k as plain run data, as a sealed cohort query leaves them.
func runOutputs(t *testing.T, k *rundata.Key, outputs map[string]string) *agentv2.Intake_RunOutputs {
	t.Helper()
	sealed := map[string]*agentv2.SealedData{}
	for name, text := range outputs {
		d, err := rundata.Seal(k, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		sealed[name] = d
	}
	return &agentv2.Intake_RunOutputs{RunOutputs: &agentv2.RunOutputs{Outputs: sealed}}
}

func cohortIntake(src *agentv2.Intake_RunOutputs) *agentv2.Intake {
	return &agentv2.Intake{Mode: "cohort", FingerprintScope: "workflow:9", Source: src, DeclaredJson: []byte(intakeDeclared)}
}

func TestIntakeCohortPreparesRows(t *testing.T) {
	a, k := intakeNode(t)
	rows := `[{"email":"a@example.test"},{"count":"x"},{"email":"a@example.test"}]`
	a.onAssign(intakeTask("t1", cohortIntake(runOutputs(t, k, map[string]string{"rows": rows, "total": "3"}))))
	r := result(t, a, "t1")
	got := outputOf(t, r)["rows"].([]any)
	row := func(i int) map[string]any { return got[i].(map[string]any) }
	if len(got) != 3 || len(r.GetSucceeded().GetSealed()) != 2 {
		t.Fatalf("rows %v, blobs %d", got, len(r.GetSucceeded().GetSealed()))
	}
	if openMarker(t, k, r, row(0)["inputs"])["email"] != "a@example.test" || row(0)["duplicate_of"] != nil {
		t.Fatalf("row 0 %v", row(0))
	}
	failed := row(1)
	if failed["error"] != "missing required input 'email'" || failed["inputs"] != nil || failed["ledger"] != nil ||
		failed["duplicate_of"] != nil || len(failed["search"].([]any)) != 0 {
		t.Fatalf("row 1 %v", failed)
	}
	if row(2)["duplicate_of"] != float64(0) || openMarker(t, k, r, row(2)["inputs"])["email"] != "a@example.test" {
		t.Fatalf("row 2 %v", row(2))
	}
	want, _ := fingerprint.Hashes(a.orgKeys().cur().material, "bulk-row", "workflow:9", [][]byte{[]byte(`{"email":"a@example.test"}`)})
	if row(0)["ledger"] != want[0] || row(2)["ledger"] != want[0] {
		t.Fatalf("ledger %v, want %s", got, want[0])
	}
	if _, ok := row(0)["error"]; ok {
		t.Fatalf("a prepared row has an error key: %v", row(0))
	}
}

func TestIntakeCohortColumnMapAndNoRows(t *testing.T) {
	a, k := intakeNode(t)
	in := cohortIntake(runOutputs(t, k, map[string]string{"people": `[{"mail":"a@example.test","id":1}]`}))
	in.ColumnMapJson = []byte(`{"email":"mail"}`)
	a.onAssign(intakeTask("t1", in))
	r := result(t, a, "t1")
	if got := openMarker(t, k, r, outputOf(t, r)["rows"].([]any)[0].(map[string]any)["inputs"]); got["email"] != "a@example.test" || len(got) != 1 {
		t.Fatalf("inputs %v", got)
	}

	a.onAssign(intakeTask("t2", cohortIntake(runOutputs(t, k, map[string]string{"rows": `[]`}))))
	r = result(t, a, "t2")
	if !strings.Contains(string(r.GetSucceeded().GetOutputJson()), `"rows":[]`) || len(r.GetSucceeded().GetSealed()) != 0 {
		t.Fatalf("no rows: %s", r.GetSucceeded().GetOutputJson())
	}
}

func TestIntakeCohortRefusals(t *testing.T) {
	a, k := intakeNode(t)
	rowsMode := cohortIntake(runOutputs(t, k, map[string]string{"rows": `[{"email":"secret"}]`}))
	rowsMode.Mode = "rows"
	fromNode := cohortIntake(nil)
	fromNode.Source = &agentv2.Intake_SealedForNode{SealedForNode: []byte("incentru-seal:v1:x")}
	cases := []struct {
		want string
		in   *agentv2.Intake
	}{
		{"inputs did not open", rowsMode},
		{"inputs did not open", fromNode},
		{"inputs did not open", cohortIntake(runOutputs(t, k, map[string]string{"rows": `secret`}))},
		{"the cohort query exposed total — expose exactly one list of rows (name it `rows` if it exposes more than one list)",
			cohortIntake(runOutputs(t, k, map[string]string{"total": `"secret"`}))},
	}
	for i, c := range cases {
		id := "t" + string(rune('1'+i))
		a.onAssign(intakeTask(id, c.in))
		f := result(t, a, id).GetFailed()
		if f == nil || f.GetError().GetMessage() != c.want || f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
			t.Errorf("%s: got %v", c.want, f)
		}
	}

	other, err := rundata.NewKey(base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	task := &agentv2.Task{Kind: &agentv2.Task_Intake{Intake: cohortIntake(runOutputs(t, other, map[string]string{"rows": `[]`}))}}
	if got := a.check(task); got != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("another key: %v", got)
	}
}
