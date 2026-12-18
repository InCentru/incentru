// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Paths a macOS install uses.
const (
	MacLabel     = "com.incentru.server"
	MacPlistPath = "/Library/LaunchDaemons/" + MacLabel + ".plist"
	MacStateDir  = "/Library/Application Support/incentru"
	MacLogDir    = "/Library/Logs/incentru"
	MacLogFile   = MacLogDir + "/server.log"
)

// SettingsFile is the file in the state directory where a service on macOS and Windows keeps
// its settings, such as the setup key, as KEY=value lines. `incentru server run` reads it.
const SettingsFile = "incentru.env"

// Plist is the LaunchDaemon that runs binary as user.
func Plist(binary, user string) string {
	esc := html.EscapeString
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + MacLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + esc(binary) + `</string>
		<string>server</string>
		<string>run</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>INCENTRU_STATE_DIR</key>
		<string>` + MacStateDir + `</string>
	</dict>
	<key>UserName</key>
	<string>` + esc(user) + `</string>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	<string>` + MacLogFile + `</string>
	<key>StandardErrorPath</key>
	<string>` + MacLogFile + `</string>
</dict>
</plist>
`
}

// writeSettings merges o's settings into the settings file in dir, owner-only.
func writeSettings(dir string, o Options) (map[string]string, error) {
	path := filepath.Join(dir, SettingsFile)
	env, err := readEnv(path)
	if err != nil {
		return nil, err
	}
	if o.SetupKey != "" {
		env["INCENTRU_SETUP_KEY"] = o.SetupKey
	}
	if o.Name != "" {
		env["INCENTRU_NAME"] = o.Name
	}
	for k, v := range o.Env {
		env[k] = v
	}
	return env, os.WriteFile(path, []byte(formatEnv(env)), 0o600)
}

// ReadSettings reads the settings file in dir; a missing file is empty.
func ReadSettings(dir string) (map[string]string, error) {
	return readEnv(filepath.Join(dir, SettingsFile))
}

func modeOf(env map[string]string, dir string) Mode {
	if env["INCENTRU_SETUP_KEY"] != "" || enrolledIn(dir) {
		return Cloud
	}
	return Server
}

func installLaunchd(s System, o Options) (Result, error) {
	if o.User == "" || o.User == "root" {
		return Result{}, errors.New("on macOS the service runs as a user who is not root: give --user, or run with sudo from that user's account")
	}
	if err := s.check("id", "-u", o.User); err != nil {
		return Result{}, fmt.Errorf("there is no user %q on this Mac", o.User)
	}
	for _, d := range []string{MacStateDir, MacLogDir} {
		if err := os.MkdirAll(s.path(d), 0o700); err != nil {
			return Result{}, err
		}
	}
	if o.Locks != nil {
		if err := os.MkdirAll(s.path(configDir), 0o755); err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(s.path(LocksPath), o.Locks, 0o644); err != nil {
			return Result{}, err
		}
	}
	env, err := writeSettings(s.path(MacStateDir), o)
	if err != nil {
		return Result{}, err
	}
	for _, d := range []string{MacStateDir, MacLogDir} {
		if err := s.Run("chown", "-R", o.User, s.path(d)); err != nil {
			return Result{}, fmt.Errorf("give %s to %s: %w", d, o.User, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.path(MacPlistPath)), 0o755); err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(s.path(MacPlistPath), []byte(Plist(o.Binary, o.User)), 0o644); err != nil {
		return Result{}, err
	}
	// Not loaded yet, on a first install: nothing to stop.
	_ = s.check("launchctl", "bootout", "system/"+MacLabel)
	if err := s.Run("launchctl", "enable", "system/"+MacLabel); err != nil {
		return Result{}, fmt.Errorf("launchctl enable: %w", err)
	}
	// bootout returns before a running service has quite stopped, and bootstrap fails until it
	// has: try a few times.
	for try := 0; try < 5; try++ {
		if try > 0 {
			time.Sleep(time.Second)
		}
		if err = s.Run("launchctl", "bootstrap", "system", MacPlistPath); err == nil {
			break
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("launchctl bootstrap: %w", err)
	}
	return Result{Mode: modeOf(env, s.path(MacStateDir)), Started: true}, nil
}

func uninstallLaunchd(s System, purge bool) error {
	_ = s.check("launchctl", "bootout", "system/"+MacLabel)
	if err := os.Remove(s.path(MacPlistPath)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if purge {
		for _, p := range []string{MacStateDir, MacLogDir, configDir} {
			if err := os.RemoveAll(s.path(p)); err != nil {
				return err
			}
		}
	}
	return nil
}

func statusLaunchd(s System) (State, error) {
	st := State{StateDir: MacStateDir, LogFile: MacLogFile}
	if _, err := os.Stat(s.path(MacPlistPath)); err != nil {
		return st, nil
	}
	st.Installed = true
	if s.Output != nil {
		out, err := s.Output("launchctl", "print", "system/"+MacLabel)
		st.Running = err == nil && strings.Contains(out, "state = running")
	}
	return st, nil
}
