// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package background

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type recorder struct {
	calls []string
	fail  map[string]bool // calls, by their text, that fail
}

func (r *recorder) run(name string, args ...string) error {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	if r.fail[call] {
		return errors.New("failed")
	}
	return nil
}

func system(goos string, r *recorder, t *testing.T) System {
	home := t.TempDir()
	return System{Home: home, ConfigDir: home + "/.config", GOOS: goos, UID: 501, Run: r.run}
}

func TestUnitQuotesThePath(t *testing.T) {
	if u := Unit("/usr/local/bin/incentru"); !strings.Contains(u, "\nExecStart=/usr/local/bin/incentru client --background\n") {
		t.Fatal(u)
	}
	if u := Unit(`/home/a b/100%/incentru`); !strings.Contains(u, `ExecStart="/home/a b/100%%/incentru" client --background`) {
		t.Fatal(u)
	}
}

func TestPlistEscapesThePath(t *testing.T) {
	p := Plist("/Users/a&b/<x>/incentru", "/Users/a&b/Library/Logs/incentru-client.log")
	if !strings.Contains(p, "<string>/Users/a&amp;b/&lt;x&gt;/incentru</string>") ||
		!strings.Contains(p, "<string>/Users/a&amp;b/Library/Logs/incentru-client.log</string>") ||
		!strings.Contains(p, "<string>--background</string>") {
		t.Fatal(p)
	}
}

func TestRegAdd(t *testing.T) {
	got := RegAdd(`C:\Program Files\incentru\incentru.exe`)
	want := []string{"add", RunKey, "/v", "incentru-client", "/t", "REG_SZ", "/d",
		`"C:\Program Files\incentru\incentru.exe" client --background`, "/f"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestInstallOnLinux(t *testing.T) {
	r := &recorder{}
	s := system("linux", r, t)
	started, err := Install(s, "/usr/local/bin/incentru")
	if err != nil || !started {
		t.Fatal(started, err)
	}
	raw, err := os.ReadFile(s.UnitPath())
	if err != nil || string(raw) != Unit("/usr/local/bin/incentru") {
		t.Fatal(string(raw), err)
	}
	want := []string{
		"systemctl --user show-environment", "systemctl --user daemon-reload",
		"systemctl --user enable incentru-client", "systemctl --user restart incentru-client",
	}
	if !slices.Equal(r.calls, want) {
		t.Fatal(r.calls)
	}
	if !Installed(s) {
		t.Fatal("not installed")
	}
	if err := Uninstall(s); err != nil {
		t.Fatal(err)
	}
	if Installed(s) || !slices.Contains(r.calls, "systemctl --user disable --now incentru-client") {
		t.Fatal(r.calls)
	}
}

func TestNoUserManager(t *testing.T) {
	r := &recorder{fail: map[string]bool{"systemctl --user show-environment": true}}
	s := system("linux", r, t)
	if _, err := Install(s, "/bin/incentru"); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if Installed(s) {
		t.Fatal("a unit was written")
	}
	if _, err := Install(system("plan9", r, t), "/bin/incentru"); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestInstallOnMac(t *testing.T) {
	r := &recorder{}
	s := system("darwin", r, t)
	started, err := Install(s, "/opt/homebrew/bin/incentru")
	if err != nil || !started {
		t.Fatal(started, err)
	}
	if !Installed(s) {
		t.Fatal("no plist")
	}
	want := []string{"launchctl bootout gui/501/com.incentru.client", "launchctl bootstrap gui/501 " + s.PlistPath()}
	if !slices.Equal(r.calls, want) {
		t.Fatal(r.calls)
	}
	if err := Start(s); err != nil || r.calls[len(r.calls)-1] != "launchctl kickstart gui/501/com.incentru.client" {
		t.Fatal(r.calls)
	}
	if err := Uninstall(s); err != nil || Installed(s) {
		t.Fatal(err)
	}
}

func TestInstallOnWindows(t *testing.T) {
	r := &recorder{}
	s := system("windows", r, t)
	started, err := Install(s, `C:\incentru.exe`)
	if err != nil || started {
		t.Fatal(started, err)
	}
	if !errors.Is(Start(s), ErrUnsupported) {
		t.Fatal("Windows has no service to start")
	}
	if err := Uninstall(s); err != nil || !strings.HasPrefix(r.calls[len(r.calls)-1], "reg delete") {
		t.Fatal(r.calls, err)
	}
}

func TestNodeService(t *testing.T) {
	unit := Node.UnitText("/usr/local/bin/incentru")
	if !strings.Contains(unit, "Description=InCentru node\n") || !strings.Contains(unit, "ExecStart=/usr/local/bin/incentru up\n") {
		t.Fatalf("unit:\n%s", unit)
	}
	plist := Node.PlistText("/usr/local/bin/incentru", "/tmp/incentru.log")
	if !strings.Contains(plist, "<string>com.incentru</string>") || !strings.Contains(plist, "<string>up</string>") {
		t.Fatalf("plist:\n%s", plist)
	}
	s := System{ConfigDir: "/home/u/.config", Home: "/home/u", GOOS: "linux"}
	if Node.UnitPath(s) != "/home/u/.config/systemd/user/incentru.service" || s.UnitPath() == Node.UnitPath(s) {
		t.Fatalf("paths %s %s", Node.UnitPath(s), s.UnitPath())
	}
	win := System{GOOS: "windows", Run: func(string, ...string) error { return nil }}
	if _, err := Node.Install(win, `C:\incentru.exe`); err != ErrUnsupported {
		t.Fatalf("windows: %v", err)
	}
}

func TestRunEntryStartsTheTrayBesideTheBinary(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "incentru.exe")
	if got := RunEntry(binary); !strings.HasSuffix(got, "client --background") {
		t.Fatalf("without a tray: %q", got)
	}
	tray := filepath.Join(dir, TrayName)
	if err := os.WriteFile(tray, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := RunEntry(binary), `"`+tray+`" --background`; got != want {
		t.Fatalf("with a tray: %q, want %q", got, want)
	}
}

func TestTheAppStartsAtSignInInTheServicePlace(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "incentru")
	tray := filepath.Join(dir, "incentru-tray")
	if err := os.WriteFile(tray, nil, 0o755); err != nil {
		t.Fatal(err)
	}

	r := &recorder{}
	linux := system("linux", r, t)
	if err := writeFile(Client.UnitPath(linux), Client.UnitText(binary)); err != nil {
		t.Fatal(err)
	}
	if _, err := Client.Install(linux, binary); err != nil {
		t.Fatal(err)
	}
	if exists(Client.UnitPath(linux)) || !slices.Contains(r.calls, "systemctl --user disable --now incentru-client") {
		t.Errorf("the systemd unit was left: %v", r.calls)
	}
	raw, err := os.ReadFile(AutostartPath(linux))
	if err != nil || !strings.Contains(string(raw), "Exec="+tray+" --background\n") {
		t.Fatalf("autostart entry: %q, %v", raw, err)
	}
	if !Client.Installed(linux) {
		t.Error("the autostart entry does not count as installed")
	}
	if err := Client.Uninstall(linux); err != nil || exists(AutostartPath(linux)) {
		t.Errorf("uninstall left the autostart entry: %v", err)
	}

	r = &recorder{}
	mac := system("darwin", r, t)
	if err := writeFile(Client.PlistPath(mac), Client.PlistText(binary, "/tmp/x.log")); err != nil {
		t.Fatal(err)
	}
	if _, err := Client.Install(mac, binary); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(Client.PlistPath(mac))
	if !strings.Contains(string(raw), "<string>"+tray+"</string>") || !strings.Contains(string(raw), "<key>KeepAlive</key>\n\t<false/>") {
		t.Errorf("launch agent: %s", raw)
	}
	if !slices.Contains(r.calls, "launchctl bootout gui/501/com.incentru.client") || slices.ContainsFunc(r.calls, func(c string) bool { return strings.Contains(c, "bootstrap") }) {
		t.Errorf("launchctl calls: %v", r.calls)
	}
	r.calls = nil
	if err := Client.Uninstall(mac); err != nil || exists(Client.PlistPath(mac)) || len(r.calls) != 0 {
		t.Errorf("uninstall: %v, calls %v", err, r.calls)
	}
}

func TestDesktopQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/home/ada/.local/bin/incentru-tray": "/home/ada/.local/bin/incentru-tray",
		"/home/a b/incentru-tray":            `"/home/a b/incentru-tray"`,
		`/x/$y "z"`:                          `"/x/\\$y \\"z\\""`,
	} {
		if got := desktopQuote(in); got != want {
			t.Errorf("desktopQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestTrayBesideFollowsASymlinkedBinary(t *testing.T) {
	bundle := t.TempDir()
	if err := os.WriteFile(filepath.Join(bundle, "incentru"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	tray := filepath.Join(bundle, "incentru-tray")
	if err := os.WriteFile(tray, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	link := filepath.Join(bin, "incentru")
	if err := os.Symlink(filepath.Join(bundle, "incentru"), link); err != nil {
		t.Skip("no symlinks here")
	}
	got, ok := TrayBeside(link)
	want, _ := filepath.EvalSymlinks(tray)
	if !ok || got != want {
		t.Fatalf("TrayBeside(%q) = %q, %v; want %q", link, got, ok, want)
	}
}
