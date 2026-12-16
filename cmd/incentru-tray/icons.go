// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import _ "embed"

var (
	//go:embed icons/incentru-template.png
	iconTemplate []byte // the macOS menu bar's
	//go:embed icons/incentru-256.png
	iconLarge []byte // the desktop entry's on Linux, and notifications'
	//go:embed icons/incentru.svg
	iconSVG []byte
)
