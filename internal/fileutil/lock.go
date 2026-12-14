// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package fileutil

import "errors"

// ErrLocked is TryLock's answer when another process or call holds the lock.
var ErrLocked = errors.New("the lock is held")
