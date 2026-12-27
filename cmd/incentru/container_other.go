// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package main

// prepareContainer makes the state folder ready for a server in a container, which is Linux.
func prepareContainer(string, func(string) string) error { return nil }

// dropToOwner does nothing here: only a Linux container calls it.
func dropToOwner(string) {}
