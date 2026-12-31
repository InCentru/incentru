// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import "testing"

// Active Directory counts time in steps of 100 nanoseconds since 1601, and gives its largest number
// for a date that never comes.
func TestWhenReadsWindowsTime(t *testing.T) {
	for v, want := range map[any]string{"133800768000000000": "2024-12-31T00:00:00Z", "9223372036854775807": "", "1735603200": "2024-12-31T00:00:00Z"} {
		at := when(v)
		got := ""
		if !at.IsZero() {
			got = at.UTC().Format("2006-01-02T15:04:05Z")
		}
		if got != want {
			t.Errorf("%v is %q, want %q", v, got, want)
		}
	}
}
