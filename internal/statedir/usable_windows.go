// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package statedir

// usable is false on Windows, where the service is given its state directory.
func usable(string) bool { return false }
