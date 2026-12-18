// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

// handOver does nothing on Windows: files take the rights of the folder they are in.
func handOver(dir string) {}
