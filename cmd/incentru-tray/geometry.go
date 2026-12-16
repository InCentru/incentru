// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/InCentru/incentru/internal/fileutil"
)

// geometry is the window's size and place, kept in window.json for the next start. X and Y
// are kept only where the system lets an app place its window.
type geometry struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	X      int `json:"x,omitempty"`
	Y      int `json:"y,omitempty"`
}

// defaultGeometry is the window's first size.
var defaultGeometry = geometry{Width: 1200, Height: 800}

func loadGeometry(stateDir string) geometry {
	g := defaultGeometry
	raw, err := os.ReadFile(filepath.Join(stateDir, "window.json"))
	if err == nil && json.Unmarshal(raw, &g) == nil && g.Width >= 480 && g.Height >= 360 && g.Width <= 10000 && g.Height <= 10000 {
		return g
	}
	return defaultGeometry
}

func saveGeometry(stateDir string, g geometry) {
	if g.Width < 480 || g.Height < 360 {
		return
	}
	if raw, err := json.Marshal(g); err == nil {
		_ = fileutil.WriteAtomic(stateDir, "window.json", raw, 0o600)
	}
}

// webviewDir is where the window keeps its pages' data, such as the signed-in session.
func webviewDir(stateDir string) string { return filepath.Join(stateDir, "webview") }
