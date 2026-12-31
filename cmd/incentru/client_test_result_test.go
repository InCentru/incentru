// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/doing"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestDiscoverEntitiesListsNamesOnly(t *testing.T) {
	var v map[string]any
	raw := `{"entities":[
		{"name":"user","attributes":["uid","mail"]},
		{"key":"group","attributes":[{"name":"cn","type":"string"},{"key":"member"}]},
		"not an entity"
	]}`
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	want := []client.Entity{
		{Name: "user", Fields: []string{"uid", "mail"}},
		{Name: "group", Fields: []string{"cn", "member"}},
	}
	if got := discoverEntities(v); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestFailedTestsReadInPlainWords(t *testing.T) {
	cases := []struct {
		code    agentv2.ErrorCode
		message string
		kind    string
		title   string
	}{
		{agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, `Get "https://nosuch.example/": dial tcp: lookup nosuch.example: no such host`, "address_unknown", "could not be found"},
		{agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "dial tcp 127.0.0.1:9: connect: connection refused", "refused", "Nothing answers"},
		{agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "tls: failed to verify certificate: x509: certificate signed by unknown authority", "certificate", "certificate is not trusted"},
		{agentv2.ErrorCode_ERROR_CODE_TIMEOUT, "context deadline exceeded", "timeout", "did not answer in time"},
		{agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "network is unreachable", "unreachable", "does not answer"},
		{agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "HTTP 401", "denied", "Example Helpdesk refused the token."},
		{agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "HTTP 403", "not_allowed", "Example Helpdesk refused the token."},
		{agentv2.ErrorCode_ERROR_CODE_PERMANENT, "HTTP 405 Method Not Allowed", "failed", "The test did not work."},
		{agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "context canceled", "unreachable", "does not answer"},
		{agentv2.ErrorCode_ERROR_CODE_UNSPECIFIED, doing.ErrStopped.Error(), "stopped", "Stopped by you."},
		{agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "HTTP 404", "not_found", "but Example Helpdesk was not found"},
		{agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "base_url: required", "invalid", "missing or not in the right form"},
		{agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED, "HTTP 429", "rate_limited", "Example Helpdesk asked to slow down."},
		{agentv2.ErrorCode_ERROR_CODE_TRANSIENT, "HTTP 503", "transient", "had a passing problem"},
		{agentv2.ErrorCode_ERROR_CODE_PERMANENT, "something else", "failed", "The test did not work."},
	}
	mod := &contract.Module{Key: "example_helpdesk", Name: "Example Helpdesk", Connection: contract.Connection{
		Problems: map[string]contract.ProblemText{"denied": {Title: "{name} refused the token."}}}}
	for _, c := range cases {
		kind := classifyFailure(c.code, c.message)
		if kind != c.kind {
			t.Errorf("%q: kind %q, want %q", c.message, kind, c.kind)
		}
		title, fix := problemText("", kind, mod)
		if !strings.Contains(title, c.title) || strings.Contains(title, "{name}") {
			t.Errorf("%s: title %q, want %q", kind, title, c.title)
		}
		if (fix == "") != (kind == "failed") {
			t.Errorf("%s: fix %q", kind, fix)
		}
	}
	mod.Translations = map[string]map[string]string{"ro": {"{name} refused the token.": "{name} a refuzat tokenul."}}
	if title, _ := problemText("ro", "denied", mod); title != "Example Helpdesk a refuzat tokenul." {
		t.Errorf("in Romanian: %q", title)
	}
	if title, _ := problemText("", "not_found", nil); title != "This address answers, but the system was not found there." {
		t.Errorf("without a module: %q", title)
	}
	if title, _ := problemText("", "transient", nil); title != "The system had a passing problem." {
		t.Errorf("without a module: %q", title)
	}
}
