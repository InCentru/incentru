// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// registerLinks gives the app a desktop entry, so it shows among the applications and opens
// incentru:// links, unless a package installed the same one for the whole computer.
func (a *app) registerLinks() error {
	const name = "incentru.desktop"
	if raw, err := os.ReadFile(filepath.Join("/usr/share/applications", name)); err == nil &&
		strings.Contains(string(raw), "x-scheme-handler/incentru") && sameFile("/usr/bin/incentru-tray", a.self) {
		return nil
	}
	data := dataHome()
	icons := filepath.Join(data, "icons", "hicolor")
	for path, content := range map[string][]byte{
		filepath.Join(icons, "256x256", "apps", "incentru.png"):  iconLarge,
		filepath.Join(icons, "scalable", "apps", "incentru.svg"): iconSVG,
		filepath.Join(data, "applications", name):                []byte(desktopEntry(a.self)),
	} {
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, content) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return err
		}
	}
	if _, err := exec.LookPath("xdg-mime"); err == nil {
		if out, _ := exec.Command("xdg-mime", "query", "default", "x-scheme-handler/incentru").Output(); strings.TrimSpace(string(out)) != name {
			_ = exec.Command("xdg-mime", "default", name, "x-scheme-handler/incentru").Run()
		}
	}
	if _, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command("update-desktop-database", filepath.Join(data, "applications")).Run()
	}
	return nil
}

// desktopEntry is the app's desktop entry for the program at tray.
func desktopEntry(tray string) string {
	exec := tray
	if strings.ContainsAny(tray, " \t\"'\\$`%") {
		exec = `"` + strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(tray) + `"`
	}
	return `[Desktop Entry]
Type=Application
Name=incentru
GenericName=All your systems in one app
GenericName[ro]=Toate sistemele tale într-o singură aplicație
Comment=Find anyone, do everyday jobs and get told when something needs you
Comment[ro]=Găsește pe oricine, fă treburile de zi cu zi și află când e nevoie de tine
Exec=` + exec + ` %u
Icon=incentru
Terminal=false
Categories=Utility;Network;
MimeType=x-scheme-handler/incentru;
StartupWMClass=incentru
StartupNotify=true
Actions=copy-safe;names-back;

[Desktop Action copy-safe]
Name=Make what I copied safe
Name[ro]=Fă sigur ce am copiat
Exec=` + exec + ` --copy safe

[Desktop Action names-back]
Name=Put the names back in what I copied
Name[ro]=Pune numele la loc în ce am copiat
Exec=` + exec + ` --copy back
`
}
