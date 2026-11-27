// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/InCentru/incentru/internal/fingerprint"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

// testdata/run-inputs.json is contracts/conformance/run-inputs.json from the control plane,
// generated from the Python reference. Copy it again when it changes.

type searchVector struct {
	Field string `json:"field"`
	Value string `json:"value"`
	Hash  string `json:"hash"`
}

type caseVector struct {
	Name            string          `json:"name"`
	Declared        json.RawMessage `json:"declared"`
	Inputs          json.RawMessage `json:"inputs"`
	AllowUndeclared []string        `json:"allow_undeclared"`
	Presets         json.RawMessage `json:"presets"`
	Locked          []string        `json:"locked"`
	Values          json.RawMessage `json:"values"`
	InputMap        json.RawMessage `json:"input_map"`
	ContentType     string          `json:"content_type"`
	Body            string          `json:"body"`
	Fixed           json.RawMessage `json:"fixed"`
	Scope           string          `json:"scope"`
	Rows            json.RawMessage `json:"rows"`
	Outputs         json.RawMessage `json:"outputs"`
	ColumnMap       json.RawMessage `json:"column_map"`
	Edit            json.RawMessage `json:"edit"`
	Expect          json.RawMessage `json:"expect"`
	ExpectError     *string         `json:"expect_error"`
	Search          []searchVector  `json:"search"`
}

type rowVector struct {
	Inputs      json.RawMessage `json:"inputs"`
	Canonical   string          `json:"canonical"`
	Ledger      string          `json:"ledger"`
	DuplicateOf *int            `json:"duplicate_of"`
	Search      []searchVector  `json:"search"`
	Error       *string         `json:"error"`
}

type vectorFile struct {
	OrgKey  string `json:"org_key"`
	NodeKey struct {
		PKCS8 string `json:"recipient_pkcs8_b64"`
	} `json:"node_key"`
	Values  []caseVector `json:"values"`
	Form    []caseVector `json:"form"`
	Payload []caseVector `json:"payload"`
	Rows    []caseVector `json:"rows"`
	Cohort  []caseVector `json:"cohort"`
	Edit    []caseVector `json:"edit"`
	Sealed  []struct {
		Name, Info, Plaintext, Sealed string
	} `json:"sealed"`
	SealedInvalid []struct {
		Name, Info, Sealed string
	} `json:"sealed_invalid"`
}

func loadVectors(t *testing.T) vectorFile {
	t.Helper()
	raw, err := os.ReadFile("testdata/run-inputs.json")
	if err != nil {
		t.Fatal(err)
	}
	var f vectorFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	// The vectors give the org key in hex; the node holds it as base64url material.
	key, err := hex.DecodeString(f.OrgKey)
	if err != nil {
		t.Fatal(err)
	}
	f.OrgKey = base64.RawURLEncoding.EncodeToString(key)
	return f
}

func rawValue(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	v, err := values.Decode(raw)
	if err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return v
}

func rawObject(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	m, _ := rawValue(t, raw).(map[string]any)
	return m
}

// checkSearch compares the run-search pairs, and their fingerprints under the vectors' org key,
// with the expected ones.
func checkSearch(t *testing.T, orgKey string, got [][2]string, want []searchVector) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("search = %v, want %d pairs", got, len(want))
	}
	for i, p := range got {
		if p[0] != want[i].Field || p[1] != want[i].Value {
			t.Fatalf("search[%d] = %v, want %s=%s", i, p, want[i].Field, want[i].Value)
		}
		hashes, err := fingerprint.Hashes(orgKey, "run-search", "runs", [][]byte{[]byte(p[1])})
		if err != nil {
			t.Fatal(err)
		}
		if hashes[0] != want[i].Hash {
			t.Fatalf("search[%d] hash = %s, want %s", i, hashes[0], want[i].Hash)
		}
	}
}

func runVector(t *testing.T, f vectorFile, spec Spec, c caseVector, plaintext []byte) {
	t.Helper()
	runWith(t, f, spec, c, plaintext, Run)
}

func runWith(t *testing.T, f vectorFile, spec Spec, c caseVector, plaintext []byte, run func(Spec, []byte) ([]Prepared, error)) {
	t.Helper()
	spec.Inputs, _ = rawValue(t, c.Declared).([]any)
	got, err := run(spec, plaintext)
	if c.ExpectError != nil {
		if err == nil {
			t.Fatalf("no error, want %q", *c.ExpectError)
		}
		if Message(err) != *c.ExpectError {
			t.Fatalf("error %q, want %q", Message(err), *c.ExpectError)
		}
		return
	}
	if err != nil {
		t.Fatalf("error %q", Message(err))
	}
	if spec.Mode != ModeRows && spec.Mode != ModeCohort {
		if len(got) != 1 {
			t.Fatalf("%d results", len(got))
		}
		if want := rawValue(t, c.Expect); !reflect.DeepEqual(got[0].Inputs, want) {
			t.Fatalf("inputs = %#v, want %#v", got[0].Inputs, want)
		}
		checkSearch(t, f.OrgKey, got[0].Search, c.Search)
		return
	}
	var rows []rowVector
	if err := json.Unmarshal(c.Expect, &rows); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(rows) {
		t.Fatalf("%d rows, want %d", len(got), len(rows))
	}
	for i, want := range rows {
		if want.Error != nil {
			if got[i].Err != *want.Error || got[i].Inputs != nil || got[i].DuplicateOf != -1 {
				t.Fatalf("row %d = %+v, want error %q", i, got[i], *want.Error)
			}
			continue
		}
		if got[i].Err != "" {
			t.Fatalf("row %d error %q", i, got[i].Err)
		}
		if w := rawValue(t, want.Inputs); !reflect.DeepEqual(got[i].Inputs, w) {
			t.Fatalf("row %d inputs = %#v, want %#v", i, got[i].Inputs, w)
		}
		if string(got[i].Canonical) != want.Canonical {
			t.Fatalf("row %d canonical = %s, want %s", i, got[i].Canonical, want.Canonical)
		}
		dup := -1
		if want.DuplicateOf != nil {
			dup = *want.DuplicateOf
		}
		if got[i].DuplicateOf != dup {
			t.Fatalf("row %d duplicate_of = %d, want %d", i, got[i].DuplicateOf, dup)
		}
		ledger, err := fingerprint.Hashes(f.OrgKey, "bulk-row", c.Scope, [][]byte{got[i].Canonical})
		if err != nil {
			t.Fatal(err)
		}
		if ledger[0] != want.Ledger {
			t.Fatalf("row %d ledger = %s, want %s", i, ledger[0], want.Ledger)
		}
		checkSearch(t, f.OrgKey, got[i].Search, want.Search)
	}
}

func TestRunInputsVectors(t *testing.T) {
	f := loadVectors(t)
	for _, c := range f.Values {
		t.Run("values/"+c.Name, func(t *testing.T) {
			if len(c.AllowUndeclared) == 0 {
				runVector(t, f, Spec{Mode: ModeValues}, c, c.Inputs)
				return
			}
			// The payload passthrough, which mode payload allows.
			runWith(t, f, Spec{Mode: ModeValues}, c, c.Inputs, func(s Spec, p []byte) ([]Prepared, error) {
				given, _ := decodeObject(p)
				return one(s, given, c.AllowUndeclared...)
			})
		})
	}
	for _, c := range f.Form {
		t.Run("form/"+c.Name, func(t *testing.T) {
			spec := Spec{Mode: ModeForm, Presets: rawObject(t, c.Presets), Locked: map[string]bool{}}
			for _, name := range c.Locked {
				spec.Locked[name] = true
			}
			runVector(t, f, spec, c, c.Values)
		})
	}
	for _, c := range f.Payload {
		t.Run("payload/"+c.Name, func(t *testing.T) {
			env, _ := json.Marshal(map[string]string{
				"content_type": c.ContentType,
				"body_b64":     base64.StdEncoding.EncodeToString([]byte(c.Body)),
			})
			runVector(t, f, Spec{Mode: ModePayload, InputMap: rawValue(t, c.InputMap)}, c, env)
		})
	}
	for _, c := range f.Rows {
		t.Run("rows/"+c.Name, func(t *testing.T) {
			runVector(t, f, Spec{Mode: ModeRows, Presets: rawObject(t, c.Fixed)}, c, c.Rows)
		})
	}
	if len(f.Edit) == 0 {
		t.Fatal("no edit vectors")
	}
	for _, c := range f.Edit {
		t.Run("edit/"+c.Name, func(t *testing.T) {
			var e struct{ Scopes, Attributes []string }
			if err := json.Unmarshal(c.Edit, &e); err != nil {
				t.Fatal(err)
			}
			runVector(t, f, Spec{Mode: ModeEdit, Scopes: e.Scopes, Attributes: e.Attributes}, c, c.Inputs)
		})
	}
	if len(f.Cohort) == 0 {
		t.Fatal("no cohort vectors")
	}
	for _, c := range f.Cohort {
		t.Run("cohort/"+c.Name, func(t *testing.T) {
			var columnMap map[string]string
			if len(c.ColumnMap) > 0 {
				if err := json.Unmarshal(c.ColumnMap, &columnMap); err != nil {
					t.Fatal(err)
				}
			}
			spec := Spec{Mode: ModeCohort, Presets: rawObject(t, c.Fixed), ColumnMap: columnMap}
			runVector(t, f, spec, c, c.Outputs)
		})
	}
}

func TestRunInputsSealedVectors(t *testing.T) {
	f := loadVectors(t)
	der, err := base64.StdEncoding.DecodeString(f.NodeKey.PKCS8)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		t.Fatal(err)
	}
	key, err := parsed.(*ecdsa.PrivateKey).ECDH()
	if err != nil {
		t.Fatal(err)
	}
	var _ *ecdh.PrivateKey = key
	for _, s := range f.Sealed {
		got, err := secrets.Unseal(key, s.Sealed, s.Info)
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		if got != s.Plaintext {
			t.Fatalf("%s: plaintext %q, want %q", s.Name, got, s.Plaintext)
		}
	}
	edit := false
	for _, s := range f.Sealed {
		edit = edit || s.Info == secrets.DirectoryEditSealInfo
	}
	if !edit {
		t.Fatal("no sealed directory edit")
	}
	for _, s := range f.SealedInvalid {
		if _, err := secrets.Unseal(key, s.Sealed, s.Info); err == nil {
			t.Fatalf("%s: opened", s.Name)
		}
	}
}
