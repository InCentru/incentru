// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package localmodel

import "golang.org/x/sys/unix"

// TotalMemory is the machine's memory in bytes, or 0 when it cannot be read.
func TotalMemory() uint64 {
	n, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return n
}
