// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/statedir"
)

// Paths a macOS install uses.
const (
	MacLabel     = "com.incentru.server"
	MacPlistPath = "/Library/LaunchDaemons/" + MacLabel + ".plist"
	MacStateDir  = statedir.Mac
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

// writeSettings merges o's settings into the settings file in dir, owner-only. The service's user
// can change what is in dir, so it reads that user's own file only, and puts a new file in its place.
func writeSettings(dir string, o Options) (map[string]string, error) {
	env, err := ownSettings(dir)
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
	return env, fileutil.WriteAtomic(dir, SettingsFile, []byte(formatEnv(env)), 0o600)
}

// ownSettings reads the settings file in dir when it is a file of the user who owns dir. A missing
// file is empty; a link or somebody else's file is an error, as going on would lose the settings.
func ownSettings(dir string) (map[string]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := fileutil.OpenOwn(root, SettingsFile)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if errors.Is(err, fileutil.ErrNotOwn) {
		return nil, fmt.Errorf("the service's settings are not read from %s: %w. Remove it, then install again with the settings you want",
			filepath.Join(dir, SettingsFile), err)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return parseEnv(data), nil
}

// openFolder opens the folder at path, which it makes when there is none. A link there is an error.
func openFolder(path string) (*os.Root, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, err
	}
	there, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !there.IsDir() {
		return nil, fmt.Errorf("%s is a link: the service needs a folder of its own there", path)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err == nil && !os.SameFile(there, opened) {
		err = fmt.Errorf("%s changed while it was opened", path)
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

// giveFolder gives the open folder and what is in it to the user uid, and returns the paths of the
// files it leaves as they are because they have a second name. Each keeps its group.
func giveFolder(root *os.Root, uid int) ([]string, error) {
	left, err := fileutil.Give(root, uid, -1, func(owner int, _ time.Time) bool { return owner != uid })
	for i, name := range left {
		left[i] = filepath.Join(root.Name(), name)
	}
	return left, err
}

// userID is the id of the user name on this machine.
func (s System) userID(name string) (int, error) {
	if s.Output == nil {
		return 0, ErrUnsupported
	}
	out, err := s.Output("id", "-u", name)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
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
	notRoot := errors.New("on macOS the service runs as a user who is not root: give --user, or run with sudo from that user's account")
	if o.User == "" || o.User == "root" {
		return Result{}, notRoot
	}
	uid, err := s.userID(o.User)
	if err != nil {
		return Result{}, fmt.Errorf("there is no user %q on this Mac", o.User)
	}
	if uid == 0 {
		return Result{}, notRoot
	}
	var folders []*os.Root
	for _, d := range []string{MacStateDir, MacLogDir} {
		root, err := openFolder(s.path(d))
		if err != nil {
			return Result{}, err
		}
		defer root.Close()
		folders = append(folders, root)
	}
	if o.Locks != nil {
		if err := os.MkdirAll(s.path(configDir), 0o755); err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(s.path(LocksPath), o.Locks, 0o644); err != nil {
			return Result{}, err
		}
	}
	var left []string
	for _, root := range folders {
		names, err := giveFolder(root, uid)
		if err != nil {
			return Result{}, fmt.Errorf("give %s to %s: %w", root.Name(), o.User, err)
		}
		left = append(left, names...)
	}
	// The settings come after the folder is the user's: a settings file of root's is theirs by now.
	env, err := writeSettings(s.path(MacStateDir), o)
	if err != nil {
		return Result{}, err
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
	return Result{Mode: modeOf(env, s.path(MacStateDir)), Started: true, Left: left}, nil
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
