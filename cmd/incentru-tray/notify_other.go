// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && !windows && !darwin

package main

import (
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/desktop"
)

// notify shows n the plain way, without buttons; a click opens its page where the system lets.
func (a *app) notify(n client.Notice) {
	port, _, _ := client.ReadClient(a.stateDir)
	_ = desktop.Notify(n.Title, n.Body, client.AppLink(a.stateDir, port, n.Route))
}
