// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package fileutil

import (
	"errors"
	"os"
)

// ErrNotOwn is OpenOwn's answer for anything but a file of the folder's owner.
var ErrNotOwn = errors.New("it is a link, or not a file of the user who owns the folder")

// OpenOwn opens the regular file name in root to read it. It follows no link, and opens no file
// that belongs to anybody but the user who owns root. So a process of root's reads nothing there
// that this user could not read without it.
func OpenOwn(root *os.Root, name string) (*os.File, error) {
	named, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !named.Mode().IsRegular() {
		return nil, ErrNotOwn
	}
	f, err := root.OpenFile(name, os.O_RDONLY|nonblock, 0)
	if err != nil {
		return nil, err
	}
	folder, err := root.Stat(".")
	if err == nil {
		var opened os.FileInfo
		if opened, err = f.Stat(); err == nil && (!os.SameFile(named, opened) || !sameOwner(opened, folder)) {
			err = ErrNotOwn
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
