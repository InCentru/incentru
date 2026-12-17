// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows && (!darwin || (desktop && cgo))

package main

import _ "embed"

var (
	//go:embed icons/incentru.png
	iconOn []byte
	//go:embed icons/incentru-paused.png
	iconPaused []byte
)
