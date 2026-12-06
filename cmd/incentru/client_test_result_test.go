// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/InCentru/incentru/internal/client"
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

func TestTestProblemNamesTheFailure(t *testing.T) {
	for code, want := range map[agentv2.ErrorCode]string{
		agentv2.ErrorCode_ERROR_CODE_UNREACHABLE:       "unreachable",
		agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED: "denied",
		agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT:     "invalid",
		agentv2.ErrorCode_ERROR_CODE_NOT_FOUND:         "not_found",
		agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED:      "rate_limited",
		agentv2.ErrorCode_ERROR_CODE_TRANSIENT:         "transient",
		agentv2.ErrorCode_ERROR_CODE_PERMANENT:         "failed",
	} {
		problem, hint := testProblem(code)
		if problem != want {
			t.Errorf("%v: problem %q, want %q", code, problem, want)
		}
		if (hint == "") != (want == "failed") {
			t.Errorf("%v: hint %q", code, hint)
		}
	}
}
