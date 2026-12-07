// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A module that imports a function the host does not provide.
package main

//go:wasmimport other reach
func reach() uint32

//go:wasmexport incentru_alloc
func alloc(size uint32) uint32 { return reach() }

//go:wasmexport incentru_call
func call(ptr, n uint32) uint64 { return uint64(reach()) }

func main() {}
