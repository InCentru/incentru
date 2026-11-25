// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secrets

import "testing"

func TestIsSecretKey(t *testing.T) {
	for key, want := range map[string]bool{
		"api_key": true, "APIKey": true, "user_password": true, "passwd": true, "Token": true,
		"client_secret": true, "unicodePwd": true, "name": false, "city": false, "age": false,
	} {
		if got := IsSecretKey(key); got != want {
			t.Errorf("IsSecretKey(%q) = %v, want %v", key, got, want)
		}
	}
}
