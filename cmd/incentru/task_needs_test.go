// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestOnlyHideStepsThatRequireAPick(t *testing.T) {
	inputs := []contract.TaskInput{{Key: "device", Type: "device"}}
	for _, when := range []string{"input.device.found == false", "!(input.device.found)", "!input.device.found", "input.device.found != true", "input.device.found || true", "'input.device.found' != ''"} {
		if got := needs(when, inputs); len(got) != 0 {
			t.Errorf("%s needs %v", when, got)
		}
	}
	if len(needs("input.device.found && true", inputs)) != 1 {
		t.Error("missing dependency")
	}
}
