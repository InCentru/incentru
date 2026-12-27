/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

package main

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/update"
)

// TestMain runs the tests on machines whose user chose no locks of their own, so each test sets
// the locks it is about. The locks package tests the default a new machine gets.
//
// With INCENTRU_TEST_RUN_MAIN=1 the test binary is the incentru command instead, so a test can run
// `incentru mcp` as a process of its own. With INCENTRU_TEST_RUN_MAIN=main it is the installed
// program, which hands over to a staged release and trusts the key in INCENTRU_TEST_RELEASE_KEY.
func TestMain(m *testing.M) {
	locks.UserDefaults = locks.Locks{}
	switch os.Getenv("INCENTRU_TEST_RUN_MAIN") {
	case "1":
		os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
	case "main":
		if key, err := hex.DecodeString(os.Getenv("INCENTRU_TEST_RELEASE_KEY")); err == nil && len(key) == ed25519.PublicKeySize {
			updateKeys = func() map[string]ed25519.PublicKey { return map[string]ed25519.PublicKey{update.KeyID(key): key} }
		}
		rootReleases = os.Getenv("INCENTRU_TEST_ROOT_RELEASES")
		main()
	}
	os.Exit(m.Run())
}
