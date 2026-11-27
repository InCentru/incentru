// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/InCentru/incentru/internal/fileutil"
)

// DefaultPort is the port on 127.0.0.1 the Client listens on unless told otherwise, so a link
// to it from an AI session stays the same between runs.
const DefaultPort = 7437

// portFile is where a running Client tells the other incentru processes of its port.
const portFile = "client.json"

// WritePort records that a Client listens on port, for the links `incentru mcp` hands out.
func WritePort(stateDir string, port int) error {
	raw, err := json.Marshal(map[string]int{"port": port})
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(stateDir, portFile, raw, 0o600)
}

// RemovePort forgets the recorded port, when the Client stops.
func RemovePort(stateDir string) error {
	err := os.Remove(filepath.Join(stateDir, portFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// ReadPort returns the port a running Client recorded, or DefaultPort.
func ReadPort(stateDir string) int {
	raw, err := os.ReadFile(filepath.Join(stateDir, portFile))
	if err != nil {
		return DefaultPort
	}
	var v struct {
		Port int `json:"port"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Port < 1 || v.Port > 65535 {
		return DefaultPort
	}
	return v.Port
}

// SessionLink is the Client's address of line n of an AI session. It opens nothing without a
// Client session in the browser, and means nothing on another machine.
func SessionLink(port int, id string, n int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/#sessions/%s/%d", port, id, n)
}
