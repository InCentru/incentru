// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !wasip1

package incentru

// Outside WebAssembly there is no host: requests fail, and log lines go to logged, for tests.

var roundTrip = func([]byte) []byte {
	return []byte(`{"error":{"code":"unreachable","message":"there is no incentru host outside WebAssembly"}}`)
}

var logged []string

func logLine(_ uint32, msg string, _ int64) { logged = append(logged, msg) }
