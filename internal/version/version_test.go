// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package version

import (
	"runtime/debug"
	"testing"
)

func TestFromBuild(t *testing.T) {
	installed := func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Version: "v0.2.1-0.20261207120000-0123456789ab"}}, true
	}
	local := func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true }
	for _, c := range []struct {
		v    string
		read func() (*debug.BuildInfo, bool)
		want string
	}{
		{"0.0.0-dev", installed, "v0.2.1-0.20261207120000-0123456789ab"},
		{"0.0.0-dev", local, "0.0.0-dev"},
		{"v1.2.3", installed, "v1.2.3"},
	} {
		if got := fromBuild(c.v, c.read); got != c.want {
			t.Errorf("fromBuild(%q) = %q, want %q", c.v, got, c.want)
		}
	}
}
