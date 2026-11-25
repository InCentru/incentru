// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import "testing"

// Every builtin connector lists the connection fields it reads, once each. Noop and secret take
// no connection at all.
func TestManifestFields(t *testing.T) {
	r := Builtin()
	for _, d := range r.Declared() {
		c, _ := r.Get(d.Key)
		fields := c.Manifest().Fields
		if len(fields) == 0 && d.Key != "noop" && d.Key != "secret" {
			t.Errorf("%s lists no fields", d.Key)
		}
		seen := map[string]bool{}
		for _, f := range fields {
			if seen[f] {
				t.Errorf("%s lists %q twice", d.Key, f)
			}
			seen[f] = true
		}
	}
}
