// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"strings"

	"golang.org/x/mod/semver"
)

func canonical(v string) string { return "v" + strings.TrimPrefix(v, "v") }

// Valid reports whether v is a semantic version, with or without a leading "v".
func Valid(v string) bool { return v != "" && semver.IsValid(canonical(v)) }

// Newer reports whether a is a newer version than b. It is false when either is not a semantic
// version, so a node with a version it cannot compare never moves.
func Newer(a, b string) bool {
	return Valid(a) && Valid(b) && semver.Compare(canonical(a), canonical(b)) > 0
}
