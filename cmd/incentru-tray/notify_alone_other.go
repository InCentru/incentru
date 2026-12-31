// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && (!darwin || (desktop && cgo))

package main

import "github.com/InCentru/incentru/internal/desktop"

// tellAlone shows text as a notification; a click on it opens link where the system lets.
func tellAlone(text, _, link string) error { return desktop.Notify("InCentru", text, link) }
