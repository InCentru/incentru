// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"github.com/InCentru/incentru/internal/applink"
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

// desktopFile records that the incentru app runs for this state directory, so links handed out
// open in the app.
const desktopFile = "desktop.json"

// Desktop is what the incentru app records about itself in desktop.json.
type Desktop struct {
	Tray    string `json:"tray"` // the app's program
	Version string `json:"version"`
}

// WriteDesktop records that the incentru app at d.Tray runs for stateDir.
func WriteDesktop(stateDir string, d Desktop) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(stateDir, desktopFile, raw, 0o600)
}

// ReadDesktop is what the incentru app recorded about itself for stateDir.
func ReadDesktop(stateDir string) (Desktop, bool) {
	raw, err := os.ReadFile(filepath.Join(stateDir, desktopFile))
	if err != nil {
		return Desktop{}, false
	}
	var d Desktop
	if json.Unmarshal(raw, &d) != nil || d.Tray == "" {
		return Desktop{}, false
	}
	return d, true
}

// HasDesktop says the incentru app is installed for stateDir: it recorded itself, and its
// program is still there.
func HasDesktop(stateDir string) bool {
	d, ok := ReadDesktop(stateDir)
	if !ok {
		return false
	}
	_, err := os.Stat(d.Tray)
	return err == nil
}

// OutsideLink is the link that opens the Client page route from a message read elsewhere, such
// as a chat or an email. Chats make a web address clickable and not an incentru:// link. It
// opens on this computer, and on a phone on the same network when the Client listens on host.
func OutsideLink(stateDir, host, route string) string {
	if host == "" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(ReadPort(stateDir))) + "/#" + route
}

// AppLink is the link that opens the Client page route: an incentru:// link, which opens the
// incentru app, when the app is installed, and the Client's address in a browser otherwise.
// Neither opens anything without a session.
func AppLink(stateDir string, port int, route string) string {
	if HasDesktop(stateDir) {
		return applink.ForRoute(route)
	}
	return fmt.Sprintf("http://127.0.0.1:%d/#%s", port, route)
}
