// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package background runs incentru in the background for the user who installs it: the Client,
// and `incentru up` for a node of that user's own. Each is a systemd user service on Linux, a
// launch agent on macOS, and (the Client only) a sign-in entry on Windows. Nothing here needs
// root, and it is separate from the system service of `incentru up`.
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

// Names of the Client's service.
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

// Service is one program that runs in the background: its systemd unit name, its launchd
// label, its description, the arguments it runs with, a note for the unit file, and whether it
// has a sign-in entry on Windows.
type Service struct {
	Unit, Label, Description string
	Args                     []string
	Note                     string
	Windows                  bool
	// Tray says the incentru app, where it is installed beside the program, starts at sign-in
	// in the service's place and runs it.
	Tray bool
}

// Client is the InCentru Client.
var Client = Service{
	Unit: UnitName, Label: Label, Description: "InCentru Client", Args: []string{"client", "--background"},
	Note: "# A Client that keeps failing, such as when another program has its port, is not restarted\n" +
		"# again after five tries in two minutes.\n",
	Windows: true,
	Tray:    true,
}

// Node is `incentru up` for a node in the user's own state directory.
var Node = Service{
	Unit: "incentru", Label: "com.incentru", Description: "InCentru node", Args: []string{"up"},
	Note: "# A node that keeps failing is not restarted again after five tries in two minutes.\n",
}

// UnitPath is where the systemd user unit goes.
func (v Service) UnitPath(s System) string {
	return filepath.Join(s.ConfigDir, "systemd", "user", v.Unit+".service")
}

// PlistPath is where the launch agent goes.
func (v Service) PlistPath(s System) string {
	return filepath.Join(s.Home, "Library", "LaunchAgents", v.Label+".plist")
}

// LogPath is where the launch agent's messages go on macOS.
func (v Service) LogPath(s System) string {
	return filepath.Join(s.Home, "Library", "Logs", v.Unit+".log")
}

// UnitPath is where the Client's systemd user unit goes.
func (s System) UnitPath() string { return Client.UnitPath(s) }

// PlistPath is where the Client's launch agent goes.
func (s System) PlistPath() string { return Client.PlistPath(s) }

// LogPath is where the Client's messages go on macOS.
func (s System) LogPath() string { return Client.LogPath(s) }

// Unit is the systemd user unit that runs the Client from binary.
func Unit(binary string) string { return Client.UnitText(binary) }

// UnitText is the systemd user unit that runs the service from binary.
func (v Service) UnitText(binary string) string {
	return fmt.Sprintf(`[Unit]
Description=%s
Documentation=https://github.com/InCentru/incentru
%sStartLimitIntervalSec=120
StartLimitBurst=5

[Service]
ExecStart=%s %s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, v.Description, v.Note, systemdQuote(binary), strings.Join(v.Args, " "))
}

// systemdQuote makes path one word of an ExecStart line.
func systemdQuote(path string) string {
	path = strings.NewReplacer("%", "%%", "$", "$$").Replace(path)
	if !strings.ContainsAny(path, " \t\"'\\;") {
		return path
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
}

// Plist is the launch agent that runs the Client from binary, its messages going to logPath.
func Plist(binary, logPath string) string { return Client.PlistText(binary, logPath) }

// PlistText is the launch agent that runs the service from binary, its messages going to
// logPath.
func (v Service) PlistText(binary, logPath string) string {
	var args strings.Builder
	for _, a := range append([]string{binary}, v.Args...) {
		fmt.Fprintf(&args, "\t\t<string>%s</string>\n", xmlEscape(a))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
%s	</array>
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
`, v.Label, args.String(), xmlEscape(logPath))
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(s)
}

// RunEntry is the command Windows runs at sign-in for the Client.
func RunEntry(binary string) string { return Client.RunEntry(binary) }

// RunEntry is the command Windows runs at sign-in.
func (v Service) RunEntry(binary string) string {
	if tray, ok := TrayBeside(binary); ok && v.Tray {
		if !TrayHides(tray) {
			return `"` + tray + `"`
		}
		return `"` + tray + `" --background`
	}
	return `"` + binary + `" ` + strings.Join(v.Args, " ")
}

// RegAdd is the reg command that adds the Client's sign-in entry.
func RegAdd(binary string) []string { return Client.RegAdd(binary) }

// RegAdd is the reg command that adds the sign-in entry.
func (v Service) RegAdd(binary string) []string {
	return []string{"add", RunKey, "/v", v.Unit, "/t", "REG_SZ", "/d", v.RunEntry(binary), "/f"}
}

// Install sets the Client up to run in the background; see Service.Install.
func Install(s System, binary string) (started bool, err error) { return Client.Install(s, binary) }

// Install sets the service up to run in the background as this user, from binary, and starts it
// where the service manager can. started is false on Windows, where the caller starts it.
func (v Service) Install(s System, binary string) (started bool, err error) {
	if tray, ok := TrayBeside(binary); ok && v.Tray && (s.GOOS == "linux" || s.GOOS == "darwin") {
		return false, v.installTray(s, tray)
	}
	switch {
	case s.GOOS == "linux":
		if s.check("systemctl", "--user", "show-environment") != nil {
			return false, ErrUnsupported
		}
		if err := writeFile(v.UnitPath(s), v.UnitText(binary)); err != nil {
			return false, err
		}
		for _, args := range [][]string{{"daemon-reload"}, {"enable", v.Unit}, {"restart", v.Unit}} {
			if err := s.Run("systemctl", append([]string{"--user"}, args...)...); err != nil {
				return false, fmt.Errorf("systemctl --user %s: %w", strings.Join(args, " "), err)
			}
		}
		return true, nil
	case s.GOOS == "darwin":
		if err := os.MkdirAll(filepath.Dir(v.LogPath(s)), 0o755); err != nil {
			return false, err
		}
		if err := writeFile(v.PlistPath(s), v.PlistText(binary, v.LogPath(s))); err != nil {
			return false, err
		}
		domain := fmt.Sprintf("gui/%d", s.UID)
		_ = s.check("launchctl", "bootout", domain+"/"+v.Label) // a running one picks up a new binary
		if err := s.Run("launchctl", "bootstrap", domain, v.PlistPath(s)); err != nil {
			return false, fmt.Errorf("launchctl bootstrap: %w", err)
		}
		return true, nil
	case s.GOOS == "windows" && v.Windows:
		if err := s.Run("reg", v.RegAdd(binary)...); err != nil {
			return false, fmt.Errorf("reg add: %w", err)
		}
		return false, nil
	}
	return false, ErrUnsupported
}

// Installed reports whether the Client is set up to run in the background.
func Installed(s System) bool { return Client.Installed(s) }

// Installed reports whether the service is set up to run in the background.
func (v Service) Installed(s System) bool {
	switch {
	case s.GOOS == "linux":
		return exists(v.UnitPath(s)) || (v.Tray && exists(AutostartPath(s)))
	case s.GOOS == "darwin":
		return exists(v.PlistPath(s))
	case s.GOOS == "windows" && v.Windows:
		return s.check("reg", "query", RunKey, "/v", v.Unit) == nil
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

// Uninstall removes the background Client; see Service.Uninstall.
func Uninstall(s System) error { return Client.Uninstall(s) }

// Uninstall removes the service and stops it where the service manager runs it.
func (v Service) Uninstall(s System) error {
	switch {
	case s.GOOS == "linux":
		if v.Tray {
			if err := remove(AutostartPath(s)); err != nil {
				return err
			}
		}
		return v.removeUnit(s)
	case s.GOOS == "darwin":
		// The app's own entry only starts it at sign-in: removing the file is enough, and leaves
		// the app that runs now alone.
		if !v.trayPlist(s) {
			_ = s.check("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", s.UID, v.Label))
		}
		return remove(v.PlistPath(s))
	case s.GOOS == "windows" && v.Windows:
		if !v.Installed(s) {
			return nil
		}
		if err := s.Run("reg", "delete", RunKey, "/v", v.Unit, "/f"); err != nil {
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

// TrayHides says the incentru app at tray starts without its window when given --background.
// A Windows tray without a window of its own takes no options and starts hidden; a program
// that can tell the two apart replaces this.
var TrayHides = func(tray string) bool { return true }

// TrayName is the file name of the incentru app on Windows; elsewhere it has no .exe.
const TrayName = "incentru-tray.exe"

// TrayBeside returns the incentru app installed beside binary, if there is one. Where it is, it
// starts at sign-in in the Client's place and runs the Client.
// A symlinked binary is followed, so a link to the command inside an app bundle finds the
// bundle's app.
func TrayBeside(binary string) (string, bool) {
	if real, err := filepath.EvalSymlinks(binary); err == nil {
		binary = real
	}
	name := strings.TrimSuffix(TrayName, ".exe")
	if strings.HasSuffix(strings.ToLower(binary), ".exe") {
		name = TrayName
	}
	tray := filepath.Join(filepath.Dir(binary), name)
	if !exists(tray) {
		return "", false
	}
	return tray, true
}

// AutostartPath is the entry that starts the incentru app when the owner signs in on Linux.
func AutostartPath(s System) string {
	return filepath.Join(s.ConfigDir, "autostart", "incentru.desktop")
}

// AutostartText is the sign-in entry for the incentru app at tray: it starts with no window.
func AutostartText(tray string) string {
	return `[Desktop Entry]
Type=Application
Name=incentru
Comment=Tells you when something needs you
Exec=` + desktopQuote(tray) + ` --background
Icon=incentru
Terminal=false
NoDisplay=true
X-GNOME-Autostart-enabled=true
`
}

// desktopQuote quotes path for the Exec line of a desktop entry, as the Desktop Entry
// Specification says: a backslash is escaped once for the quoting and once for the string.
func desktopQuote(path string) string {
	if !strings.ContainsAny(path, " \t\n\"'\\><~|&;$*?#()`=%") {
		return path
	}
	return `"` + strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(path) + `"`
}

// TrayPlistText is the launch agent that starts the incentru app at tray when the owner signs in.
// It is not kept alive: quitting the app stops it until the next sign-in or until it is opened.
func (v Service) TrayPlistText(tray string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>--background</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<false/>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
</dict>
</plist>
`, v.Label, xmlEscape(tray))
}

// trayPlist says the launch agent installed is the incentru app's.
func (v Service) trayPlist(s System) bool {
	raw, err := os.ReadFile(v.PlistPath(s))
	return err == nil && strings.Contains(string(raw), "<string>--background</string>") && !strings.Contains(string(raw), "<string>client</string>")
}

// installTray makes the incentru app at tray start at sign-in, in place of a service manager's
// entry for the Client, which it stops: the app runs the Client from now on.
func (v Service) installTray(s System, tray string) error {
	switch s.GOOS {
	case "linux":
		if exists(v.UnitPath(s)) {
			if err := v.removeUnit(s); err != nil {
				return err
			}
		}
		return writeFile(AutostartPath(s), AutostartText(tray))
	case "darwin":
		if exists(v.PlistPath(s)) && !v.trayPlist(s) {
			_ = s.check("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", s.UID, v.Label))
		}
		return writeFile(v.PlistPath(s), v.TrayPlistText(tray))
	}
	return ErrUnsupported
}

// removeUnit stops and removes the systemd user unit.
func (v Service) removeUnit(s System) error {
	_ = s.check("systemctl", "--user", "disable", "--now", v.Unit)
	if err := remove(v.UnitPath(s)); err != nil {
		return err
	}
	_ = s.check("systemctl", "--user", "daemon-reload")
	return nil
}
