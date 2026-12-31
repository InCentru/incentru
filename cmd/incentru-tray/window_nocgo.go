// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows && !darwin && !(desktop && cgo)

package main

import "fyne.io/systray"

// A build without cgo has no window of its own: incentru opens in the browser.

func canShowWindow() bool { return false }

func (a *app) runAlone(show func()) {
	a.win = noWindow{}
	show()
}

func (a *app) main(first request) {
	a.win = noWindow{}
	systray.Run(func() { a.ready(first) }, nil)
}
