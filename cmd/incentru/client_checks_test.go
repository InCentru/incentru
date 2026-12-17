// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

func TestTestChecksReadsTheConnectorsChecks(t *testing.T) {
	got := testChecks([]byte(`{"ok":true,"checks":[{"key":"up","ok":true,"title":"example.org answers in 0.4 seconds"},
		{"key":"cert","ok":null,"title":"The certificate could not be read"},{"key":"x","ok":false}]}`))
	if len(got) != 2 || got[0].Title != "example.org answers in 0.4 seconds" || got[0].OK == nil || !*got[0].OK || got[1].OK != nil {
		t.Errorf("checks = %+v", got)
	}
}
