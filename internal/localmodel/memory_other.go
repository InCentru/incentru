// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && !darwin && !windows

package localmodel

// TotalMemory is 0, unknown, where the machine's memory cannot be read.
func TotalMemory() uint64 { return 0 }
