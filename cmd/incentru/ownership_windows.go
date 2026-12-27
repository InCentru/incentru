// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import "context"

// handOver does nothing on Windows: files take the rights of the folder they are in.
func handOver(dir string) {}

// ownerRunsVersion returns nil on Windows: a downloaded build runs as this user.
func ownerRunsVersion(string) func(ctx context.Context, path string) (string, error) { return nil }

// othersFolder is always false on Windows, where no staged release runs from a state directory.
func othersFolder(dir string) bool { return false }
