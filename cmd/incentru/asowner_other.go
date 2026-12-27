// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && !windows

package main

// closeToItsUser does nothing here: the system lets no process of the same user trace one that gave
// up root and has run no other program since.
func closeToItsUser() error { return nil }

const thisProgram = ""
