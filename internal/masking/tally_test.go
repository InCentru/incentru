// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import "testing"

func TestReportCountsEachField(t *testing.T) {
	record := map[string]any{
		"name":     "Ana Pop",
		"mail":     "ana@example.org",
		"status":   "open",
		"password": "hunter2-Very-Secret-9",
	}

	_, rep := MaskReport(record, NewTable(), Settings{Level: Masked, Plain: plainSet(nil)}, "crm", "", 0)
	if got := rep.Fields["name"]; got == nil || got.Hidden != 1 || got.Shown != 0 {
		t.Fatalf("name: %+v", got)
	}
	if got := rep.Fields["status"]; got == nil || got.Shown != 1 {
		t.Fatalf("status: %+v", got)
	}
	if got := rep.Fields["password"]; got == nil || got.LeftOut != 1 {
		t.Fatalf("password: %+v", got)
	}

	_, rep = MaskReport(record, NewTable(), Settings{Level: Real}, "crm", "", 0)
	if got := rep.Fields["mail"]; got == nil || got.Shown != 1 || got.Looks[DetectEmail] != 1 {
		t.Fatalf("mail at real: %+v", got)
	}

	var sum Report
	sum.Add(rep)
	sum.Add(rep)
	if sum.Fields["mail"].Shown != 2 || sum.Fields["mail"].Looks[DetectEmail] != 2 {
		t.Fatalf("sum: %+v", sum.Fields["mail"])
	}
}
