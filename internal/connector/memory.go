// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/statedir"
)

// What a connector remembers between checks (watch baselines, host keys) is kept in small files
// under the state directory: <state>/<sub>/<16 hex digits>.json, readable by its owner only.

// memoryDir is the folder sub of the state directory dir, or of the one incentru finds from its
// environment when dir is empty.
func memoryDir(dir, sub string) string {
	if dir == "" {
		dir = statedir.Find("", os.Getenv)
	}
	return filepath.Join(dir, sub)
}

func memoryName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:16] + ".json"
}

// recallJSON reads what is remembered under key into v; nothing remembered leaves v as it is.
func recallJSON(dir, sub, key string, v any) {
	b, err := os.ReadFile(filepath.Join(memoryDir(dir, sub), memoryName(key)))
	if err == nil {
		_ = json.Unmarshal(b, v)
	}
}

// rememberJSON writes v under key.
func rememberJSON(dir, sub, key string, v any) error {
	d := memoryDir(dir, sub)
	if err := os.MkdirAll(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(d, memoryName(key), b, 0o600)
}
