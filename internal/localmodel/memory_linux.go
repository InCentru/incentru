// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package localmodel

import "golang.org/x/sys/unix"

// TotalMemory is the machine's memory in bytes, or 0 when it cannot be read.
func TotalMemory() uint64 {
	var info unix.Sysinfo_t
	if unix.Sysinfo(&info) != nil {
		return 0
	}
	return uint64(info.Totalram) * uint64(info.Unit)
}
