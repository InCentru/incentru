// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"regexp"
	"strings"
)

// adminName matches a word that ends in admin or administrator, in a few languages, or one of
// the names systems give their administrators' groups.
var adminName = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:[\p{L}\p{N}]*admins?|[\p{L}\p{N}]*administra(?:t[eo]|do)\p{L}*|root|wheel|sudo|sudoers|superusers?)(?:$|[^\p{L}\p{N}])`)

// AdminName says the name is that of a group or a role that gives administrator rights.
func AdminName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "owner" || n == "owners" || adminName.MatchString(n)
}
