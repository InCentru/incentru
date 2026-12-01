// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/fingerprint"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

// searchVectors is the conformance org key as material and its run-search vectors: normalised
// text → fingerprint.
func searchVectors(t *testing.T) (string, map[string]string) {
	t.Helper()
	raw, err := os.ReadFile("../fingerprint/testdata/fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		OrgKey       string `json:"org_key"`
		Fingerprints []struct{ Purpose, Scope, Value, Fingerprint string }
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	org, err := hex.DecodeString(v.OrgKey)
	if err != nil {
		t.Fatal(err)
	}
	hashes := map[string]string{}
	for _, f := range v.Fingerprints {
		if f.Purpose == "run-search" && f.Scope == "runs" {
			hashes[f.Value] = f.Fingerprint
		}
	}
	if len(hashes) < 3 {
		t.Fatalf("want three run-search vectors, have %d", len(hashes))
	}
	return base64.RawURLEncoding.EncodeToString(org), hashes
}

func computeTask(c *agentv2.Compute, seal bool) *agentv2.Task {
	return &agentv2.Task{TaskId: "c", SealRunData: seal, Kind: &agentv2.Task_Compute{Compute: c}}
}

// searchOf decodes a sealed skeleton and returns its search entries as field → hash pairs.
func searchOf(t *testing.T, skeleton []byte) (map[string]any, [][2]string) {
	t.Helper()
	v, err := values.Decode(skeleton)
	if err != nil {
		t.Fatal(err)
	}
	obj := v.(map[string]any)
	var out [][2]string
	list, ok := obj["search"].([]any)
	if !ok {
		t.Fatalf("no search list in %s", skeleton)
	}
	for _, e := range list {
		m := e.(map[string]any)
		out = append(out, [2]string{m["field"].(string), m["hash"].(string)})
	}
	return obj, out
}

func noClearText(t *testing.T, out []byte, texts ...string) {
	t.Helper()
	lower := strings.ToLower(string(out))
	for _, s := range texts {
		if strings.Contains(lower, s) {
			t.Fatalf("output %s shows %q", out, s)
		}
	}
}

func TestSealOutputFingerprintsSearchFields(t *testing.T) {
	material, h := searchVectors(t)
	k, err := newOrgKey(material)
	if err != nil {
		t.Fatal(err)
	}

	// value_json: the keys of the resolved object, in search_fields order.
	task := computeTask(&agentv2.Compute{
		Kind:         &agentv2.Compute_ValueJson{ValueJson: []byte(`{}`)},
		SearchFields: []string{"email", "id", "tags", "on", "missing"},
	}, true)
	raw := `{"value":{"email":"  JDoe@Example.ORG ","id":1042,"tags":["jdoe@example.org","JDOE@example.org ",{"$sealed":"x"}],"on":true,"other":"Stéphane"}}`
	out, blobs, err := sealOutput(task, k, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	obj, got := searchOf(t, out)
	want := [][2]string{{"email", h["jdoe@example.org"]}, {"id", h["1042"]}, {"tags", h["jdoe@example.org"]}}
	if !slices.Equal(got, want) {
		t.Fatalf("search %v, want %v", got, want)
	}
	if obj["key_id"] != secrets.KeyID(material) || len(obj) != 3 {
		t.Fatalf("skeleton %s", out)
	}
	id := markerIn(t, obj["value"])
	plain, err := rundata.Open(k.run, blobs[id])
	if err != nil {
		t.Fatal(err)
	}
	clear, _ := values.Decode([]byte(raw))
	if want, _ := values.Encode(clear.(map[string]any)["value"]); string(plain) != string(want) {
		t.Fatalf("value opens to %s, want %s", plain, want)
	}
	noClearText(t, out, "jdoe", "phane")

	// run_outputs_json: the output names.
	task = computeTask(&agentv2.Compute{
		Kind:         &agentv2.Compute_RunOutputsJson{RunOutputsJson: []byte(`[]`)},
		SearchFields: []string{"who", "n"},
	}, true)
	out, blobs, err = sealOutput(task, k, []byte(`{"outputs":{"who":"Stéphane STRASSE","n":1042,"x":"not searched"}}`))
	if err != nil {
		t.Fatal(err)
	}
	obj, got = searchOf(t, out)
	want = [][2]string{{"who", h["stéphane strasse"]}, {"n", h["1042"]}}
	if !slices.Equal(got, want) {
		t.Fatalf("search %v, want %v", got, want)
	}
	outs := obj["outputs"].(map[string]any)
	if len(outs) != 3 || len(blobs) != 3 || obj["key_id"] != secrets.KeyID(material) {
		t.Fatalf("skeleton %s", out)
	}
	for _, v := range outs {
		markerIn(t, v)
	}
	noClearText(t, out, "phane", "strasse", "not searched")

	// Nothing searchable: the key id and an empty list.
	task.GetCompute().SearchFields = []string{"missing"}
	out, _, err = sealOutput(task, k, []byte(`{"outputs":{"who":"ana"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if obj, got := searchOf(t, out); len(got) != 0 || obj["key_id"] != secrets.KeyID(material) || !strings.Contains(string(out), `"search":[]`) {
		t.Fatalf("skeleton %s", out)
	}
}

func TestSealOutputWithoutSearchFieldsKeepsItsSkeleton(t *testing.T) {
	material, _ := searchVectors(t)
	k, err := newOrgKey(material)
	if err != nil {
		t.Fatal(err)
	}
	keys := func(task *agentv2.Task, raw string) []string {
		t.Helper()
		out, _, err := sealOutput(task, k, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		v, _ := values.Decode(out)
		obj, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("skeleton %s", out)
		}
		var ks []string
		for k := range obj {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		return ks
	}
	value := `{"value":{"email":"ana@example.org"}}`
	outputs := `{"outputs":{"email":"ana@example.org"}}`
	cases := []struct {
		name string
		task *agentv2.Task
		raw  string
		want []string
	}{
		{"value_json without search_fields", computeTask(&agentv2.Compute{Kind: &agentv2.Compute_ValueJson{ValueJson: []byte(`{}`)}}, true), value, []string{"value"}},
		{"run_outputs_json without search_fields", computeTask(&agentv2.Compute{Kind: &agentv2.Compute_RunOutputsJson{RunOutputsJson: []byte(`[]`)}}, true), outputs, []string{"outputs"}},
		{"value_json that does not seal", computeTask(&agentv2.Compute{Kind: &agentv2.Compute_ValueJson{ValueJson: []byte(`{}`)}, SearchFields: []string{"email"}}, false), value, []string{"value"}},
		{"run_outputs_json that does not seal", computeTask(&agentv2.Compute{Kind: &agentv2.Compute_RunOutputsJson{RunOutputsJson: []byte(`[]`)}, SearchFields: []string{"email"}}, false), outputs, []string{"outputs"}},
		{"output_ref_json", computeTask(&agentv2.Compute{Kind: &agentv2.Compute_OutputRefJson{OutputRefJson: []byte(`{}`)}, SearchFields: []string{"email"}}, true), value, []string{"value"}},
	}
	for _, c := range cases {
		if got := keys(c.task, c.raw); !slices.Equal(got, c.want) {
			t.Errorf("%s: keys %v, want %v", c.name, got, c.want)
		}
	}

	// data_op stays one marker for the whole output.
	task := computeTask(&agentv2.Compute{Kind: &agentv2.Compute_DataOp{DataOp: &agentv2.DataOp{Op: "filter"}}, SearchFields: []string{"email"}}, true)
	out, blobs, err := sealOutput(task, k, []byte(`{"email":"ana@example.org"}`))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := values.Decode(out)
	if markerIn(t, v); len(blobs) != 1 {
		t.Fatalf("data_op skeleton %s", out)
	}
}

func searchedOutputs(id string) *agentv2.Assign {
	return scoped(id, testScope, func(t *agentv2.Task) {
		t.SealRunData, t.RunId = true, "run_s"
		t.Kind = &agentv2.Task_Compute{Compute: &agentv2.Compute{
			Kind:         &agentv2.Compute_RunOutputsJson{RunOutputsJson: []byte(`[{"name":"who","value":{"ref":"input","name":"user"}}]`)},
			SearchFields: []string{"who"},
		}}
	})
}

func TestASealedComputeReturnsItsSearchFingerprints(t *testing.T) {
	material, _ := searchVectors(t)
	a, k := sealerWith(t, material)
	a.onAssign(searchedOutputs("outs"))
	s := result(t, a, "outs").GetSucceeded()
	if s == nil {
		t.Fatalf("result %v", result(t, a, "outs"))
	}
	want, err := fingerprint.Hashes(material, "run-search", "runs", [][]byte{[]byte("ana")})
	if err != nil {
		t.Fatal(err)
	}
	obj, got := searchOf(t, s.GetOutputJson())
	if !slices.Equal(got, [][2]string{{"who", want[0]}}) || obj["key_id"] != secrets.KeyID(material) {
		t.Fatalf("output %s", s.GetOutputJson())
	}
	outs := obj["outputs"].(map[string]any)
	if b := opened(t, k, s.GetSealed()); b[markerIn(t, outs["who"])] != `"ana"` {
		t.Fatalf("blobs %v", b)
	}
	if rec := recorded(t, a, "outs"); string(rec.Output) != string(s.GetOutputJson()) {
		t.Fatalf("history output %s, result %s", rec.Output, s.GetOutputJson())
	}
}

func TestSealedSearchWithAnUnusableKeyFails(t *testing.T) {
	// The sealer's material seals run data but is not a key fingerprints accept.
	a, k := sealer(t)
	a.onAssign(searchedOutputs("outs"))
	f := result(t, a, "outs").GetFailed()
	e := f.GetError()
	if f == nil || e.GetCode() != agentv2.ErrorCode_ERROR_CODE_AGENT || !f.GetNoSideEffects() || e.GetMessage() != "" || len(f.GetOutputJson()) != 0 || len(f.GetSealed()) != 0 {
		t.Fatalf("result %v", result(t, a, "outs"))
	}
	plain, err := rundata.Open(k, e.GetMessageSealed())
	if err != nil || string(plain) != "the org key cannot be used for fingerprints" {
		t.Fatalf("message %q, %v", plain, err)
	}
	rec := recorded(t, a, "outs")
	if rec.Outcome != "failed" || strings.Contains(string(rec.Output), "ana") {
		t.Fatalf("history %+v", rec)
	}
}
