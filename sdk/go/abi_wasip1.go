// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build wasip1

package incentru

import (
	"runtime"
	"unsafe"
)

//go:wasmimport incentru_host_1 request
func hostRequest(ptr unsafe.Pointer, n uint32) uint32

//go:wasmimport incentru_host_1 result
func hostResult(ptr unsafe.Pointer, n uint32) uint32

//go:wasmimport incentru_host_1 log
func hostLog(level uint32, ptr unsafe.Pointer, n uint32, count int64)

// pinned keeps the buffers the host writes into and reads from alive: the call's envelope, until
// the call has it, and the last answer, until the host has read it.
var pinned = map[uintptr][]byte{}

func roundTrip(req []byte) []byte {
	if len(req) == 0 {
		return nil
	}
	n := hostRequest(unsafe.Pointer(unsafe.SliceData(req)), uint32(len(req)))
	runtime.KeepAlive(req)
	if n == 0 {
		return nil
	}
	out := make([]byte, n)
	got := hostResult(unsafe.Pointer(unsafe.SliceData(out)), n)
	return out[:got]
}

func logLine(level uint32, msg string, count int64) {
	if msg == "" {
		return
	}
	b := []byte(msg)
	hostLog(level, unsafe.Pointer(unsafe.SliceData(b)), uint32(len(b)), count)
	runtime.KeepAlive(b)
}

//go:wasmexport incentru_alloc
func incentruAlloc(size uint32) uint32 {
	if size == 0 {
		return 0
	}
	b := make([]byte, size)
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	pinned[p] = b
	return uint32(p)
}

//go:wasmexport incentru_call
func incentruCall(ptr, n uint32) uint64 {
	in := pinned[uintptr(ptr)]
	delete(pinned, uintptr(ptr))
	if uint32(len(in)) < n {
		in = nil
	}
	out := handle(in[:min(int(n), len(in))])
	clear(pinned)
	p := uintptr(unsafe.Pointer(unsafe.SliceData(out)))
	pinned[p] = out
	return uint64(p)<<32 | uint64(len(out))
}
