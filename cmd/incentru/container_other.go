// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package main

// prepareContainer makes the state folder ready for a server in a container, which is Linux.
func prepareContainer(string, func(string) string) error { return nil }

// dropToOwner does nothing here: what root writes is given to the folder's owner when the command
// ends (handOver).
func dropToOwner(string) {}
