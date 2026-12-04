/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

package main

import (
	"context"
	"os"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
)

// TestMain runs the tests on machines whose user chose no locks of their own, so each test sets
// the locks it is about. The locks package tests the default a new machine gets.
//
// With INCENTRU_TEST_RUN_MAIN=1 the test binary is the incentru command instead, so a test can run
// `incentru mcp` as a process of its own.
func TestMain(m *testing.M) {
	locks.UserDefaults = locks.Locks{}
	if os.Getenv("INCENTRU_TEST_RUN_MAIN") == "1" {
		os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
	}
	os.Exit(m.Run())
}
