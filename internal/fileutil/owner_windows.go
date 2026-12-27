// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package fileutil

import "os"

// toOwner does nothing on Windows: files take the rights of the folder they are in.
func toOwner(*os.File, string) {}
