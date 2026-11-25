package connector

import (
	"context"
	"strings"
	"testing"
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
