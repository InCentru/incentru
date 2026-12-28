// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

// resumeAsOwner does nothing on Windows, where no command changes its user.
func resumeAsOwner() {}

// runAsOwner is never needed on Windows: othersFolder is always false there.
func runAsOwner(string, []string, func(string) string) int { return 1 }

// splitAtOwner leaves dir whole on Windows, where no command works as root in another user's folder.
func splitAtOwner(dir string) (base, rest string) { return dir, "." }
