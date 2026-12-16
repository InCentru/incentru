// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && !windows && (!darwin || (desktop && cgo))

package main

// registerLinks does nothing on macOS: the app's bundle registers incentru:// links.
func (a *app) registerLinks() error { return nil }
