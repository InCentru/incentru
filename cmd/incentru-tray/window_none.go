// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

// noWindow is the app where this computer shows no window: incentru opens in the browser.
type noWindow struct{}

func (noWindow) show(string, string) bool { return false }
func (noWindow) eval(string)              {}
func (noWindow) quit()                    {}
