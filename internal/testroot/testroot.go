// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package testroot finds files of this module for the tests of any package.
package testroot

import (
	"os"
	"path/filepath"
)

// root is looked up when a test program starts: it starts in the folder of its package, and a test
// may move elsewhere later.
var root = find()

// Path returns the path of a file or folder of this module, given from the module's root. It does not
// rely on the file names the compiler records, so it works in programs built with -trimpath too.
func Path(parts ...string) string {
	if root == "" {
		panic("testroot: no go.mod in the folder the tests were started in, or above it")
	}
	return filepath.Join(append([]string{root}, parts...)...)
}

func find() string {
	dir, err := os.Getwd()
	for err == nil {
		if _, e := os.Stat(filepath.Join(dir, "go.mod")); e == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return ""
}
