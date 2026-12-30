// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package wasmtest builds WebAssembly modules for tests, with the Go toolchain that runs them.
package wasmtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/testroot"
)

var (
	mu    sync.Mutex
	built = map[string][]byte{}
	errs  = map[string]string{}
)

// Root is the directory of this package's fixtures.
func Root() string {
	return testroot.Path("internal", "wasmtest", "testdata")
}

// Build builds the Go module in dir as WebAssembly, once per test binary, and returns its bytes.
// With library set it builds a library (a reactor), as connectors are built; otherwise a program.
func Build(t testing.TB, dir string, library bool) []byte {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	key := dir
	if library {
		key += "\x00lib"
	}
	if b, ok := built[key]; ok {
		return b
	}
	if msg, ok := errs[key]; ok {
		t.Fatal(msg)
	}
	out, err := os.MkdirTemp("", "incentru-wasmtest-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(out)
	wasm := filepath.Join(out, "module.wasm")
	args := []string{"build", "-trimpath", "-o", wasm}
	if library {
		args = append(args, "-buildmode=c-shared")
	}
	cmd := exec.Command(goTool(), append(args, ".")...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=-mod=mod", "CGO_ENABLED=0")
	if msg, err := cmd.CombinedOutput(); err != nil {
		errs[key] = "building " + dir + ": " + err.Error() + "\n" + string(msg)
		t.Fatal(errs[key])
	}
	b, err := os.ReadFile(wasm)
	if err != nil {
		t.Fatal(err)
	}
	built[key] = b
	return b
}

// Fixture builds the fixture module name, a directory of testdata, as a library.
func Fixture(t testing.TB, name string) []byte {
	return Build(t, filepath.Join(Root(), name), true)
}

func goTool() string {
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return filepath.Join(runtime.GOROOT(), "bin", "go")
}
