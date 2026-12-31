// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package files

// largeRows is how many rows the test with a large file has. The race detector makes each one slow.
const largeRows = MaxRows
