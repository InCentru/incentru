// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"fmt"
	"io"
	"os"
)

// OldSuffix names the build Swap moved aside, beside the installed one.
const OldSuffix = ".old"

// Swap puts the build at staged in place of the installed program at base. Windows does not let
// a running program be overwritten but does let it be renamed, so base is moved to base.old
// first; RemoveOld deletes it once that program has stopped. When the new build cannot be put
// in place, base is moved back.
func Swap(base, staged string) error {
	old := base + OldSuffix
	if err := os.Remove(old); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("the build from the last update is still in use: %w", err)
	}
	tmp := base + ".new"
	if err := copyFile(staged, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(base, old); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, base); err != nil {
		os.Remove(tmp)
		if back := os.Rename(old, base); back != nil {
			return fmt.Errorf("%w (and the installed build cannot be put back: %v)", err, back)
		}
		return err
	}
	return nil
}

// RemoveOld deletes the build Swap moved aside, if there is one and it is no longer running.
func RemoveOld(base string) {
	_ = os.Remove(base + OldSuffix)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
