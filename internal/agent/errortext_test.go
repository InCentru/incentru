// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// existing is a directory where every entry already exists.
type existing struct{}

func (existing) Manifest() connector.Manifest {
	return connector.Manifest{Key: "dir", Version: "1", Actions: []connector.Action{{Key: "add"}}}
}

func (existing) Invoke(_ context.Context, c connector.Call) (map[string]any, error) {
	return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "entry already exists: uid=%v", c.Input["uid"])
}

func TestAFailedStepSendsItsErrorWithTheRunsValuesMasked(t *testing.T) {
	a := New(Config{Registry: connector.NewRegistry(existing{}), Slots: 2})
	a.onAssign(assign("add", &agentv2.Invoke{Connector: "dir", Action: "add",
		InputJson: []byte(`{"uid":"jdoe","cn":"Jane Doe"}`)}))
	if got := result(t, a, "add").GetFailed().GetError().GetMessage(); got != "entry already exists: uid=[value 1]" {
		t.Fatalf("message %q", got)
	}
}

func TestAnUnresolvedStepMasksTheValuesItResolved(t *testing.T) {
	a := New(Config{Registry: connector.NewRegistry(existing{}), Slots: 2})
	// The uid is made on the node from an input, so neither the scope nor the config holds it whole.
	config := `{"uid":{"ref":"concat","parts":[{"ref":"input","name":"user"},{"ref":"literal","value":".k"}]}}`
	a.onAssign(scoped("made", testScope, func(t *agentv2.Task) {
		t.Kind = &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{Connector: "dir", Action: "add", ConfigJson: []byte(config)}}
	}))
	if got := result(t, a, "made").GetFailed().GetError().GetMessage(); got != "entry already exists: uid=[value 1]" {
		t.Fatalf("message %q", got)
	}
}
