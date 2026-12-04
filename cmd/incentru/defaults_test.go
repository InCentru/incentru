/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

package main

import (
	"os"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
)

// TestMain runs the tests on machines whose user chose no locks of their own, so each test sets
// the locks it is about. The locks package tests the default a new machine gets.
func TestMain(m *testing.M) {
	locks.UserDefaults = locks.Locks{}
	os.Exit(m.Run())
}
