// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// localStore is a folder on this computer. Every path is opened through an os.Root, so neither
// ".." nor a link leads out of the folder.
type localStore struct{ root *os.Root }

func openLocalStore(dir string) (fileStore, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
				Message: fmt.Sprintf("there is no folder at %s", dir)}
		}
		why := err
		var p *fs.PathError
		if errors.Is(err, fs.ErrPermission) {
			why = fs.ErrPermission
		} else if errors.As(err, &p) {
			why = p.Err
		}
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
			Message: fmt.Sprintf("incentru can't open the folder %s: %v", dir, why)}
	}
	return localStore{root}, nil
}

func (l localStore) List(_ context.Context, dir string) ([]fileEntry, error) {
	if dir == "" {
		dir = "."
	}
	des, err := fs.ReadDir(l.root.FS(), dir)
	if err != nil {
		return nil, err
	}
	out := make([]fileEntry, 0, len(des))
	for _, d := range des {
		info, err := d.Info()
		if err != nil || info.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		e := fileEntry{Path: path.Join(dir, d.Name()), Modified: info.ModTime(), Folder: d.IsDir()}
		if !e.Folder {
			e.Size = info.Size()
		}
		out = append(out, e)
	}
	return out, nil
}

func (l localStore) Get(_ context.Context, p string) (io.ReadCloser, error) { return l.root.Open(p) }

func (l localStore) Put(_ context.Context, p string, r io.Reader, _ int64) error {
	if dir := path.Dir(p); dir != "." {
		if err := l.root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	h, err := l.root.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(h, r); err != nil {
		h.Close()
		return err
	}
	return h.Close()
}

func (l localStore) Close() error { return l.root.Close() }
