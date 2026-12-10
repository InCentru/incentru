// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package desktop shows a notification on the computer's desktop, with the programs the
// operating system already has.
package desktop

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/client"
)

// MaxText is the most characters of text a notification shows from a name given by an AI tool.
const MaxText = 120

// Clean makes s safe to show: control and invisible formatting characters go, and at most
// MaxText characters stay.
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxText {
		s = string([]rune(s)[:MaxText-1]) + "…"
	}
	return s
}

// command is the program, arguments and extra environment that show a notification on goos. The
// text only ever travels as an argument or an environment value, never inside a shell string.
// The program is "" where goos has no way to notify.
func command(goos, title, body, link string) (name string, args, env []string) {
	title, body = Clean(title), Clean(body)
	switch goos {
	case "linux":
		return "notify-send", []string{"--app-name=incentru", "--action=open=Open", "--wait", "--", title, body}, nil
	case "darwin":
		script := `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`
		return "osascript", []string{"-e", script, "--", title, body}, nil
	case "windows":
		return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", windowsScript},
			[]string{"INCENTRU_TITLE=" + title, "INCENTRU_BODY=" + body, "INCENTRU_LINK=" + link}
	}
	return "", nil, nil
}

// windowsScript shows a toast from the three INCENTRU_ environment values. Clicking it opens
// the link.
const windowsScript = `$ErrorActionPreference = 'Stop'
[void][Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
[void][Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime]
$e = { param($s) [System.Security.SecurityElement]::Escape($s) }
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml('<toast activationType="protocol" launch="' + (& $e $env:INCENTRU_LINK) + '"><visual><binding template="ToastGeneric"><text>' + (& $e $env:INCENTRU_TITLE) + '</text><text>' + (& $e $env:INCENTRU_BODY) + '</text></binding></visual></toast>')
$id = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($id).Show([Windows.UI.Notifications.ToastNotification]::new($xml))`

// Available reports whether this computer can show a notification: on Linux that needs
// notify-send and a desktop session.
func Available() bool {
	return available(runtime.GOOS, exec.LookPath, os.Getenv)
}

func available(goos string, lookPath func(string) (string, error), getenv func(string) string) bool {
	switch goos {
	case "linux":
		if _, err := lookPath("notify-send"); err != nil {
			return false
		}
		return getenv("DBUS_SESSION_BUS_ADDRESS") != ""
	case "darwin":
		_, err := lookPath("osascript")
		return err == nil
	case "windows":
		_, err := lookPath("powershell")
		return err == nil
	}
	return false
}

// Notify shows a notification with the title and body. Clicking it opens link in the browser,
// where the system lets a click be heard. It returns once the notification is on its way.
func Notify(title, body, link string) error {
	name, args, env := command(runtime.GOOS, title, body, link)
	if name == "" {
		return exec.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	go func() {
		defer cancel()
		_ = cmd.Wait()
		if runtime.GOOS == "linux" && strings.TrimSpace(out.String()) == "open" && link != "" {
			_ = client.OpenBrowser(link, os.Getenv)
		}
	}()
	return nil
}
