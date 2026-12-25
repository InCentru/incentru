// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"strings"
	"testing"
)

func TestTheDesktopEntryIsThePackagesOwn(t *testing.T) {
	raw, err := os.ReadFile("../../packaging/linux/incentru.desktop")
	if err != nil {
		t.Fatal(err)
	}
	if got := desktopEntry("incentru-tray"); got != string(raw) {
		t.Fatalf("they differ:\n%s", got)
	}
	if got := desktopEntry("/opt/my apps/incentru-tray"); strings.Count(got, `Exec="/opt/my apps/incentru-tray"`) != 3 {
		t.Fatalf("got:\n%s", got)
	}
}
