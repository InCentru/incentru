// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build race

package sandbox

// underRace is true in a build with the race detector, where a WebAssembly module runs many times
// slower.
const underRace = true
