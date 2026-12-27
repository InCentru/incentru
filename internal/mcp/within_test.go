// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestAPickedThingSaysWhichOfItsValuesToGive(t *testing.T) {
	for want, in := range map[string]contract.TaskInput{
		"the order's id in its system":                                                               {Type: "order", Field: "id"},
		"the device's id, name, tag or number in its system":                                         {Type: "device"},
		"the other's name in its system":                                                             {Type: "other", Field: contract.FieldTitle},
		"the issue's number or short name, not its id, in its system; `repository` says where it is": {Type: "issue", Field: contract.FieldRef, Within: "repository"},
	} {
		if got := inputSchema(in)["description"]; got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
