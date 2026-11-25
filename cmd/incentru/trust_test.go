// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

func TestNormaliseFingerprint(t *testing.T) {
	fp, err := normaliseFingerprint(" 6E75-6362-9896-B556 c92c be98 f692 d648 ")
	if err != nil || fp != "6e7563629896b556c92cbe98f692d648" {
		t.Fatalf("%q %v", fp, err)
	}
	if _, err := normaliseFingerprint("6e75-6362-9896-b556"); err == nil || !strings.Contains(err.Error(), "administrators' code") {
		t.Errorf("the code: %v", err)
	}
	if _, err := normaliseFingerprint("not a fingerprint"); err == nil {
		t.Error("accepted text")
	}
}
