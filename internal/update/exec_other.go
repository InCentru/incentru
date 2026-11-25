// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package update

import "errors"

// Exec is not available here: self-update runs on Linux only.
func Exec(path string, argv, env []string) error {
	return errors.New("the agent cannot restart itself on this system")
}
