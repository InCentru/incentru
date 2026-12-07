// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package version holds the build's version.
package version

import "runtime/debug"

// Version is set at build time with -ldflags "-X .../internal/version.Version=v1.2.3". A build
// made with `go install github.com/InCentru/incentru/cmd/incentru@<version>` reports the module
// version Go recorded, such as a pseudo-version for a commit.
var Version = "0.0.0-dev"

func init() {
	Version = fromBuild(Version, debug.ReadBuildInfo)
}

func fromBuild(v string, read func() (*debug.BuildInfo, bool)) string {
	if v != "0.0.0-dev" {
		return v
	}
	if bi, ok := read(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return v
}
