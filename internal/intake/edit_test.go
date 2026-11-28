// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
)

// The expected results below are what the Python reference of contracts/run-inputs.md gives.

func TestDecodeReplaceSubstitutesMaximalSubparts(t *testing.T) {
	for in, want := range map[string]string{
		"e282":     "�",
		"e28241":   "�A",
		"f09f98":   "�",
		"eda080":   "���",
		"c0af":     "��",
		"fffe":     "��",
		"f4908080": "����",
		"e08080":   "���",
		"e0a0":     "�",
		"c3":       "�",
		"c3a9":     "é",
	} {
		b, _ := hex.DecodeString(in)
		if got := decodeReplace(b); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestParseDNNormalisesAsTheContract(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{`cn=\e2\82`, `cn=\ef\bf\bd`, true},
		{`cn=\ff\ff`, `cn=\ef\bf\bd`, false},
		{`cn=\ff\ff`, `cn=\e2\82\e2\82`, true},
		{`ou=ΑΣ`, `ou=ασ`, false},
		{`ou=ΑΣ`, `ou=ας`, true},
		{`ou=ΑΣ.Β`, `ou=ασ.β`, true},
		{`cn=a\`, `cn=a\5c`, true},
		{`cn=a\ `, `cn=a`, false},
		{`cn=a\ `, `cn=a\`, true},
		{`cn=\ a`, `cn=a`, false},
		{`cn=b+cn=a`, `cn=a+cn=b`, true},
		{`cn=a=b`, `CN=A=B`, true},
		{`cn=x\2cy`, `cn=x\,y`, true},
		{`cn=x\+y`, `cn=x\2By`, true},
		{"CN=İ", "cn=i̇", true},
		{"CN=İ", "cn=i", false},
	} {
		a, okA := parseDN(c.a)
		b, okB := parseDN(c.b)
		if !okA || !okB {
			t.Errorf("%q or %q is not a DN", c.a, c.b)
			continue
		}
		if reflect.DeepEqual(a, b) != c.same {
			t.Errorf("%q and %q: same = %v, want %v", c.a, c.b, !c.same, c.same)
		}
	}
}

func TestParseDNRefusesWhatIsNotADN(t *testing.T) {
	for _, s := range []string{"cn= ", "cn=\x1c", " ", "", "=a", "cn=", "cn", "cn=a,", "cn=" + strings.Repeat("é", 1022)} {
		if _, ok := parseDN(s); ok {
			t.Errorf("%q parsed", s)
		}
	}
	if _, ok := parseDN("cn=" + strings.Repeat("é", 1021)); !ok {
		t.Error("a DN of 1024 code points did not parse")
	}
}

func TestCheckEditNeedsTheDNs(t *testing.T) {
	scopes := []string{"dc=example,dc=org"}
	if err := checkEdit(map[string]any{}, scopes, nil); Message(err) != notDN {
		t.Errorf("no dn: %v", err)
	}
	in := map[string]any{"dn": "uid=ana,dc=example,dc=org", "new_parent_dn": nil}
	if err := checkEdit(in, scopes, nil); Message(err) != notParent {
		t.Errorf("new_parent_dn null: %v", err)
	}
	in["new_parent_dn"] = "ou=people,dc=example,dc=org"
	if err := checkEdit(in, scopes, nil); err != nil {
		t.Errorf("a move within the scope: %v", Message(err))
	}
}
