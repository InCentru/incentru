// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recorder struct {
	calls   []string
	missing bool // `id -u incentru` fails: the user does not exist yet
}

func (r *recorder) run(name string, args ...string) error {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	if r.missing && name == "id" {
		return errors.New("no such user")
	}
	return nil
}

func TestInstallWritesTheServiceAndStartsItWithASetupKey(t *testing.T) {
	root := t.TempDir()
	r := &recorder{missing: true}
	res, err := Install(System{Root: root, GOOS: "linux", Run: r.run}, Options{
		Binary:   "/usr/local/bin/incentru",
		SetupKey: "inc_example",
		Name:     "edge-1",
	})
	if err != nil || !res.Started || res.Mode != Cloud {
		t.Fatalf("Install = %+v, %v; want started for InCentru Cloud", res, err)
	}
	unitText, _ := os.ReadFile(filepath.Join(root, UnitPath))
	if !strings.Contains(string(unitText), "ExecStart=/usr/local/bin/incentru up") {
		t.Fatalf("unit does not run the given binary:\n%s", unitText)
	}
	info, _ := os.Stat(filepath.Join(root, EnvPath))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("env file mode = %v, want 0600", info.Mode().Perm())
	}
	env, _ := readEnv(filepath.Join(root, EnvPath))
	if env["INCENTRU_SETUP_KEY"] != "inc_example" || env["INCENTRU_NAME"] != "edge-1" ||
		env["INCENTRU_STATE_DIR"] != StateDir {
		t.Fatalf("env = %v", env)
	}
	joined := strings.Join(r.calls, "\n")
	for _, want := range []string{"useradd --system", "systemctl daemon-reload", "systemctl enable incentru", "systemctl restart incentru"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls missing %q:\n%s", want, joined)
		}
	}
}

func TestInstallWithoutAKeyOrIdentityStartsAServerOnItsOwn(t *testing.T) {
	root := t.TempDir()
	r := &recorder{}
	res, err := Install(System{Root: root, GOOS: "linux", Run: r.run}, Options{Binary: "/usr/bin/incentru"})
	if err != nil || !res.Started || res.Mode != Server {
		t.Fatalf("Install = %+v, %v; want a server on its own, started", res, err)
	}
	unitText, _ := os.ReadFile(filepath.Join(root, UnitPath))
	if !strings.Contains(string(unitText), "ExecStart=/usr/bin/incentru server run") {
		t.Fatalf("unit does not run the server:\n%s", unitText)
	}
	if InstalledMode(System{Root: root, GOOS: "linux"}) != Server {
		t.Fatal("the installed mode is not read back from the unit")
	}
	joined := strings.Join(r.calls, "\n")
	if !strings.Contains(joined, "systemctl restart incentru") || strings.Contains(joined, "useradd") {
		t.Fatalf("calls: %v", r.calls)
	}
}

func TestInstallKeepsAnEnrolledNodeInTheCloud(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, StateDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, StateDir, identity), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Install(System{Root: root, GOOS: "linux", Run: (&recorder{}).run}, Options{Binary: "/usr/bin/incentru"})
	if err != nil || !res.Started || res.Mode != Cloud {
		t.Fatalf("Install = %+v, %v; want the enrolled node started", res, err)
	}
}

func TestInstallOnMacWritesALaunchDaemonForTheUser(t *testing.T) {
	root := t.TempDir()
	r := &recorder{}
	res, err := Install(System{Root: root, GOOS: "darwin", Run: r.run}, Options{
		Binary: "/usr/local/bin/incentru", User: "alex", Name: "office-mac"})
	if err != nil || !res.Started || res.Mode != Server {
		t.Fatalf("Install = %+v, %v", res, err)
	}
	plist, _ := os.ReadFile(filepath.Join(root, MacPlistPath))
	for _, want := range []string{"<string>/usr/local/bin/incentru</string>", "<string>server</string>",
		"<key>UserName</key>\n\t<string>alex</string>", MacStateDir, MacLogFile} {
		if !strings.Contains(string(plist), want) {
			t.Fatalf("plist lacks %q:\n%s", want, plist)
		}
	}
	env, _ := ReadSettings(filepath.Join(root, MacStateDir))
	if env["INCENTRU_NAME"] != "office-mac" {
		t.Fatalf("settings = %v", env)
	}
	joined := strings.Join(r.calls, "\n")
	if !strings.Contains(joined, "chown -R alex") || !strings.Contains(joined, "launchctl bootstrap system "+MacPlistPath) {
		t.Fatalf("calls: %v", r.calls)
	}
	if _, err := Install(System{Root: root, GOOS: "darwin", Run: r.run}, Options{Binary: "/usr/local/bin/incentru", User: "root"}); err == nil {
		t.Fatal("a LaunchDaemon running as root was installed")
	}
}

func TestInstallOnWindowsSharesTheStateWithTheServiceOnly(t *testing.T) {
	root := t.TempDir()
	r := &recorder{}
	var gotArgs []string
	windowsCreate = func(binary string, args []string) error { gotArgs = args; return nil }
	t.Cleanup(func() { windowsCreate = createWindowsService })
	res, err := Install(System{Root: root, GOOS: "windows", Run: r.run}, Options{
		Binary: `C:\Program Files\incentru\incentru.exe`, SetupKey: "inc_example", Locks: []byte(`{"org_key":"hold"}`)})
	if err != nil || !res.Started || res.Mode != Cloud {
		t.Fatalf("Install = %+v, %v", res, err)
	}
	if strings.Join(gotArgs, " ") != "server run --state-dir "+WindowsStateDir()+" --locks-file "+WindowsLocksFile() {
		t.Fatalf("service args = %v", gotArgs)
	}
	if b, err := os.ReadFile(filepath.Join(root, WindowsLocksFile())); err != nil || !strings.Contains(string(b), "hold") {
		t.Fatalf("lock file: %q, %v", b, err)
	}
	joined := strings.Join(r.calls, "\n")
	if !strings.Contains(joined, "/inheritance:r") || !strings.Contains(joined, sidLocalService+":(OI)(CI)F") {
		t.Fatalf("calls: %v", r.calls)
	}
	env, _ := ReadSettings(filepath.Join(root, WindowsStateDir()))
	if env["INCENTRU_SETUP_KEY"] != "inc_example" {
		t.Fatalf("settings = %v", env)
	}
}

func TestTheUnitShippedByPackagesRunsThePackagedBinary(t *testing.T) {
	if Unit("", Cloud) != unit || !strings.Contains(Unit("", Cloud), "ExecStart=/usr/bin/incentru up") {
		t.Fatal("the packaged unit must run /usr/bin/incentru")
	}
}

func TestInstallAsksWhetherTheUserExistsThroughCheck(t *testing.T) {
	r := &recorder{}
	var checked []string
	check := func(name string, args ...string) error {
		checked = append(checked, strings.Join(append([]string{name}, args...), " "))
		return errors.New("no such user")
	}
	if _, err := Install(System{Root: t.TempDir(), GOOS: "linux", Run: r.run, Check: check}, Options{Binary: "/usr/bin/incentru"}); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.calls, "\n")
	if len(checked) != 1 || checked[0] != "id -u incentru" || strings.Contains(joined, "id -u") ||
		!strings.Contains(joined, "useradd --system") {
		t.Fatalf("checked %v, ran %v", checked, r.calls)
	}
}

func TestRestartAsksTheServiceManager(t *testing.T) {
	for goos, want := range map[string]string{
		"linux":  "systemctl restart incentru",
		"darwin": "launchctl kickstart -k system/com.incentru.server",
	} {
		r := &recorder{}
		if err := Restart(System{GOOS: goos, Run: r.run}); err != nil || len(r.calls) != 1 || r.calls[0] != want {
			t.Errorf("%s: %q, %v; want %q", goos, r.calls, err, want)
		}
	}
	if err := Restart(System{GOOS: "windows"}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("windows: %v", err)
	}
}

type systemctlExit int

func (e systemctlExit) Error() string { return "systemctl failed" }
func (e systemctlExit) ExitCode() int { return int(e) }

func TestStatusDistinguishesInactiveFromUnreachableSystemd(t *testing.T) {
	s := System{Root: t.TempDir(), GOOS: "linux", Run: new(recorder).run}
	if _, err := Install(s, Options{Binary: "/usr/local/bin/incentru"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		err              error
		running, unknown bool
	}{
		{nil, true, false},
		{systemctlExit(3), false, false},
		{systemctlExit(4), false, false},
		{systemctlExit(1), false, true},
		{errors.New("systemctl unavailable"), false, true},
	} {
		s.Check = func(name string, args ...string) error {
			if name != "systemctl" || strings.Join(args, " ") != "is-active --quiet incentru" {
				t.Fatalf("unexpected check: %s %v", name, args)
			}
			return tc.err
		}
		st, err := Status(s)
		if err != nil || !st.Installed || st.Running != tc.running || st.RunningUnknown != tc.unknown {
			t.Errorf("check %#v: got %+v, %v", tc.err, st, err)
		}
	}
}
