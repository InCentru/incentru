package connector

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestADPrecheckExplainsLimits(t *testing.T) {
	ad := map[string]any{"directory_type": "active_directory"}
	call := Call{Action: "add", Connection: ad, Input: map[string]any{
		"dn":           "CN=Ann,OU=People,DC=example,DC=com",
		"object_class": []any{"top", "person", "user"},
		"attributes":   map[string]any{"sAMAccountName": "averyveryverylongname1", "givenName": "Ann"},
	}}
	got := NewLDAP().Precheck(call)
	if len(got) != 1 || !strings.Contains(got[0], "at most 20 characters") {
		t.Fatalf("problems = %v", got)
	}
	call.Input["attributes"] = map[string]any{"sAMAccountName": "ann/b"}
	if got := NewLDAP().Precheck(call); len(got) != 1 || !strings.Contains(got[0], `contains /`) {
		t.Fatalf("problems = %v", got)
	}
	// The run is refused before any connection is opened.
	if _, err := NewLDAP().Invoke(context.Background(), call); err == nil || !strings.Contains(err.Error(), "does not allow") {
		t.Fatalf("err = %v", err)
	}
	// Other directories are not held to AD's limits.
	call.Connection = map[string]any{}
	if got := NewLDAP().Precheck(call); len(got) != 0 {
		t.Fatalf("problems = %v", got)
	}
}

func TestLDAPPrecheckRefusesWhatARunRefuses(t *testing.T) {
	conn := map[string]any{"base_dn": "DC=example,DC=org"}
	dn := "CN=Ann Example,OU=People,DC=example,DC=org"
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"modify", map[string]any{"dn": dn, "changes": []any{map[string]any{"operation": "replace", "attribute": "title", "values": []any{"Engineer"}}}}, `{"op": "replace"`},
		{"modify", map[string]any{"dn": dn, "changes": map[string]any{"title": []any{"Engineer"}}}, "must be an object with an 'op'"},
		{"modify", map[string]any{"dn": dn, "changes": map[string]any{"title": map[string]any{"op": "set", "values": []any{"x"}}}}, "use replace, add or delete"},
		{"add", map[string]any{"dn": dn, "object_class": []any{"person"}, "attributes": []any{"cn"}}, "'attributes' must be an object"},
		{"add", map[string]any{"dn": dn}, "'object_class' is required"},
		{"restore", map[string]any{"dn": dn, "before": map[string]any{"userPassword;binary": []any{"value"}}}, "password attributes"},
		{"restore", map[string]any{"dn": dn, "before": map[string]any{"title": []any{}}}, "state after"},
		{"restore", map[string]any{"dn": "CN=Ann,DC=other,DC=org"}, "outside this connection's write boundary"},
		{"delete", map[string]any{"dn": dn, "if_unchanged": nil}, "state after"},
		{"delete", map[string]any{"dn": "CN=Ann,DC=other,DC=org"}, "outside this connection's write boundary"},
		{"clone", map[string]any{"dn": dn, "new_dn": "CN=Ben Example,OU=People,DC=example,DC=org", "overrides": map[string]any{"sn": map[string]any{}}}, `the override for "sn"`},
	} {
		call := Call{Action: tc.action, Input: tc.input, Connection: conn}
		got := NewLDAP().Precheck(call)
		if len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Errorf("%s %v: problems = %v, want %q", tc.action, tc.input, got, tc.want)
		}
		if _, err := NewLDAP().Invoke(context.Background(), call); err == nil || err.Error() != got[0] {
			t.Errorf("%s: run error = %v, precheck = %v", tc.action, err, got)
		}
	}
	ok := Call{Action: "modify", Connection: conn, Input: map[string]any{"dn": dn,
		"changes": map[string]any{"title": map[string]any{"op": "replace", "values": []any{"Engineer"}}}}}
	if got := NewLDAP().Precheck(ok); len(got) != 0 {
		t.Fatalf("problems = %v", got)
	}
}

func TestLDAPInputSchemaCoversEveryAction(t *testing.T) {
	l := NewLDAP()
	for _, a := range l.Manifest().Actions {
		s := l.InputSchema(a.Key, a.ReadOnly)
		if s == nil {
			t.Fatalf("no schema for %s", a.Key)
		}
		props := s["properties"].(map[string]any)
		for _, r := range s["required"].([]any) {
			if props[r.(string)] == nil {
				t.Errorf("%s requires %s, which it does not describe", a.Key, r)
			}
		}
	}
	changes := l.InputSchema("modify", false)["properties"].(map[string]any)["changes"].(map[string]any)
	if changes["type"] != "object" || changes["additionalProperties"] == nil {
		t.Fatalf("changes = %v", changes)
	}
}

// A password the directory's policy refuses is wrong input, said plainly; the server's text stays
// in the detail.
func TestLDAPErrorExplainsAPasswordPolicyRefusal(t *testing.T) {
	diag := "0000052D: Constraint violation - check_password_restrictions: the password is too short."
	e := ldapError("set_password", ldap.NewError(ldap.LDAPResultConstraintViolation, errors.New(diag)))
	if e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !e.NoSideEffects ||
		!strings.Contains(e.Message, "password policy") || e.Detail != diag {
		t.Fatalf("%+v", e)
	}
	e = ldapError("modify", ldap.NewError(ldap.LDAPResultConstraintViolation, errors.New("value too long")))
	if e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || strings.Contains(e.Message, "password") {
		t.Fatalf("%+v", e)
	}
}

// A directory that wants an encrypted connection says how to give it one.
func TestLDAPErrorExplainsEncryptionRequired(t *testing.T) {
	for _, code := range []uint16{ldap.LDAPResultStrongAuthRequired, ldap.LDAPResultConfidentialityRequired} {
		e := ldapError("bind", ldap.NewError(code, errors.New("BindSimple: Transport encryption required.")))
		if e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED || !strings.Contains(e.Message, "ldaps://") ||
			!strings.Contains(e.Message, "start_tls") {
			t.Fatalf("%d: %+v", code, e)
		}
	}
}
