// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package background runs the InCentru Client in the background for the user who installs it:
// a systemd user service on Linux, a launch agent on macOS, and a sign-in entry on Windows.
// Nothing here needs root, and it is separate from the system service of `incentru up`.
package background

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrUnsupported is returned where there is no service manager for the user, such as a Linux
// session without a systemd user instance.
var ErrUnsupported = errors.New("this system has no per-user service manager")

// Names of the service.
const (
	UnitName = "incentru-client"
	Label    = "com.incentru.client"
	RunKey   = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
)

// System is what an install changes. Home is the user's home directory and ConfigDir their
// configuration directory (XDG_CONFIG_HOME on Linux); GOOS picks the service manager and UID is
// the user's id, for launchctl. Run runs a command such as systemctl. Check runs a command whose
// failure is an answer rather than an error, so its output is not shown; unset, Run is used.
type System struct {
	Home, ConfigDir string
	GOOS            string
	UID             int
	Run             func(name string, args ...string) error
	Check           func(name string, args ...string) error
}

func (s System) check(name string, args ...string) error {
	if s.Check != nil {
		return s.Check(name, args...)
	}
	return s.Run(name, args...)
}

// UnitPath is where the systemd user unit goes.
func (s System) UnitPath() string {
	return filepath.Join(s.ConfigDir, "systemd", "user", UnitName+".service")
}

// PlistPath is where the launch agent goes.
func (s System) PlistPath() string {
	return filepath.Join(s.Home, "Library", "LaunchAgents", Label+".plist")
}

// LogPath is where the launch agent's messages go on macOS.
func (s System) LogPath() string {
	return filepath.Join(s.Home, "Library", "Logs", UnitName+".log")
}

// Unit is the systemd user unit that runs binary.
func Unit(binary string) string {
	return fmt.Sprintf(`[Unit]
Description=InCentru Client
Documentation=https://github.com/InCentru/incentru
# A Client that keeps failing, such as when another program has its port, is not restarted
# again after five tries in two minutes.
StartLimitIntervalSec=120
StartLimitBurst=5

[Service]
ExecStart=%s client --background
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, systemdQuote(binary))
}

// systemdQuote makes path one word of an ExecStart line.
func systemdQuote(path string) string {
	path = strings.NewReplacer("%", "%%", "$", "$$").Replace(path)
	if !strings.ContainsAny(path, " \t\"'\\;") {
		return path
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
}

// Plist is the launch agent that runs binary, its messages going to logPath.
func Plist(binary, logPath string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>client</string>
		<string>--background</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, Label, xmlEscape(binary), xmlEscape(logPath))
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(s)
}

// RunEntry is the command Windows runs at sign-in.
func RunEntry(binary string) string {
	return `"` + binary + `" client --background`
}

// RegAdd is the reg command that adds the sign-in entry.
func RegAdd(binary string) []string {
	return []string{"add", RunKey, "/v", UnitName, "/t", "REG_SZ", "/d", RunEntry(binary), "/f"}
}

// Install sets the Client up to run in the background as this user, from binary, and starts it
// where the service manager can. started is false on Windows, where the caller starts it.
func Install(s System, binary string) (started bool, err error) {
	switch s.GOOS {
	case "linux":
		if s.check("systemctl", "--user", "show-environment") != nil {
			return false, ErrUnsupported
		}
		if err := writeFile(s.UnitPath(), Unit(binary)); err != nil {
			return false, err
		}
		for _, args := range [][]string{{"daemon-reload"}, {"enable", UnitName}, {"restart", UnitName}} {
			if err := s.Run("systemctl", append([]string{"--user"}, args...)...); err != nil {
				return false, fmt.Errorf("systemctl --user %s: %w", strings.Join(args, " "), err)
			}
		}
		return true, nil
	case "darwin":
		if err := os.MkdirAll(filepath.Dir(s.LogPath()), 0o755); err != nil {
			return false, err
		}
		if err := writeFile(s.PlistPath(), Plist(binary, s.LogPath())); err != nil {
			return false, err
		}
		domain := fmt.Sprintf("gui/%d", s.UID)
		_ = s.check("launchctl", "bootout", domain+"/"+Label) // a running one picks up a new binary
		if err := s.Run("launchctl", "bootstrap", domain, s.PlistPath()); err != nil {
			return false, fmt.Errorf("launchctl bootstrap: %w", err)
		}
		return true, nil
	case "windows":
		if err := s.Run("reg", RegAdd(binary)...); err != nil {
			return false, fmt.Errorf("reg add: %w", err)
		}
		return false, nil
	}
	return false, ErrUnsupported
}

// Installed reports whether the Client is set up to run in the background.
func Installed(s System) bool {
	switch s.GOOS {
	case "linux":
		return exists(s.UnitPath())
	case "darwin":
		return exists(s.PlistPath())
	case "windows":
		return s.check("reg", "query", RunKey, "/v", UnitName) == nil
	}
	return false
}

// Start asks the service manager to start the installed Client. On Windows it returns
// ErrUnsupported: the caller starts the Client itself.
func Start(s System) error {
	switch s.GOOS {
	case "linux":
		return s.Run("systemctl", "--user", "start", UnitName)
	case "darwin":
		return s.Run("launchctl", "kickstart", fmt.Sprintf("gui/%d/%s", s.UID, Label))
	}
	return ErrUnsupported
}

// Uninstall removes the background Client and stops it where the service manager runs it.
func Uninstall(s System) error {
	switch s.GOOS {
	case "linux":
		_ = s.check("systemctl", "--user", "disable", "--now", UnitName)
		if err := remove(s.UnitPath()); err != nil {
			return err
		}
		_ = s.check("systemctl", "--user", "daemon-reload")
		return nil
	case "darwin":
		_ = s.check("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", s.UID, Label))
		return remove(s.PlistPath())
	case "windows":
		if !Installed(s) {
			return nil
		}
		if err := s.Run("reg", "delete", RunKey, "/v", UnitName, "/f"); err != nil {
			return fmt.Errorf("reg delete: %w", err)
		}
		return nil
	}
	return ErrUnsupported
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
