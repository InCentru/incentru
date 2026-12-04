// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import "testing"

func TestCheckHostTakesOneAddressOfThisMachine(t *testing.T) {
	for host, ok := range map[string]bool{
		"192.168.1.20": true, "10.8.0.3": true, "fd00::12": true,
		"0.0.0.0": false, "::": false, "127.0.0.1": false, "::1": false, "client.example": false, "": false,
	} {
		if err := CheckHost(host); (err == nil) != ok {
			t.Errorf("CheckHost(%q) = %v", host, err)
		}
	}
}
