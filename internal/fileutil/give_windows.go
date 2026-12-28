// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package fileutil

import (
	"errors"
	"os"
	"time"
)

// Give is not for Windows, where files take the rights of the folder they are in.
func Give(*os.Root, int, int, func(int, time.Time) bool) ([]string, error) {
	return nil, errors.ErrUnsupported
}

// sameOwner is true on Windows: the rights on the folder say who can put a file there.
func sameOwner(_, _ os.FileInfo) bool { return true }

const nonblock = 0
