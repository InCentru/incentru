// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secretname

import "testing"

func TestWhichNamesPromiseAPassword(t *testing.T) {
	for name, want := range map[string]bool{
		"password": true, "Starting password": true, "db_pass": true, "apiKey": true, "Parolă inițială": true, "parola": true, "Passport password": true,
		"recovery_codes": true, "Passport number": false,
		"password_expires": false, "Password expires on": false, "passwordLastSet": false, "password_changed_at": false,
		"name": false, "Compass": false, "city": false, "": false,
	} {
		if got := OfSecret(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
}
