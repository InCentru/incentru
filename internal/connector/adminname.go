// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"regexp"
	"strings"
)

// adminName matches a word that ends in admin or administrator, in a few languages, with or
// without a number after it, a word that starts with admin, such as AdminGroup, or one of the
// names systems give their administrators' groups. Administration is a department, not a right.
var adminName = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:[\p{L}\p{N}]*admins?\p{N}*|admin[a-hj-z][\p{L}\p{N}]*|` +
	`[\p{L}\p{N}]*administra(?:t[eo]|do)[\p{L}\p{N}]*|root|wheel|sudo|sudoers|superusers?)(?:$|[^\p{L}\p{N}])`)

// AdminName says the name is that of a group or a role that gives administrator rights.
func AdminName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "owner" || n == "owners" || adminName.MatchString(n)
}
