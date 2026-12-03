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

// WriteClient records that a Client listens on port with launch key key, for the other
// incentru processes of this user: the links `incentru mcp` hands out, and `incentru` opening it.
func WriteClient(stateDir string, port int, key string) error {
	raw, err := json.Marshal(clientFile{Port: port, Key: key})
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(stateDir, portFile, raw, 0o600)
}

// RemoveClient forgets the recorded Client when it stops, unless another Client has recorded
// itself since.
func RemoveClient(stateDir, key string) error {
	if _, k, ok := ReadClient(stateDir); ok && k != key {
		return nil
	}
	err := os.Remove(filepath.Join(stateDir, portFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

type clientFile struct {
	Port int    `json:"port"`
	Key  string `json:"key,omitempty"`
}

// ReadClient returns the port and launch key a running Client recorded; ok is false when none
// did.
func ReadClient(stateDir string) (port int, key string, ok bool) {
	raw, err := os.ReadFile(filepath.Join(stateDir, portFile))
	if err != nil {
		return 0, "", false
	}
	var v clientFile
	if json.Unmarshal(raw, &v) != nil || v.Port < 1 || v.Port > 65535 {
		return 0, "", false
	}
	return v.Port, v.Key, true
}

// ReadPort returns the port a running Client recorded, or DefaultPort.
func ReadPort(stateDir string) int {
	if port, _, ok := ReadClient(stateDir); ok {
		return port
	}
	return DefaultPort
}

// SessionLink is the Client's address of line n of an AI session. It opens nothing without a
// Client session in the browser, and means nothing on another machine.
func SessionLink(port int, id string, n int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/#sessions/%s/%d", port, id, n)
}

// ApprovalLink is the Client's address for the change id that waits for the user's approval.
func ApprovalLink(port int, id string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/#approvals/%s", port, id)
}
