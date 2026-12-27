// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package fileutil writes files so that a crash leaves either the old content or the new one, and
// locks files between processes.
package fileutil

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// WriteAtomic replaces dir/name with data: it writes a temporary file that is synced, renames it
// over the old one, then syncs the directory.
func WriteAtomic(dir, name string, data []byte, perm fs.FileMode) error {
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op once the rename has happened
	toOwner(tmp, dir)
	if err := tmp.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	return SyncDir(dir)
}

// SyncDir makes a rename or removal in dir durable. Windows has no equivalent and does not need
// one.
func SyncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
