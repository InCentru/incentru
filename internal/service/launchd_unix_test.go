// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// notRoot is the id of a user who is not root: this one's, or any other when this is root.
func notRoot() int {
	if uid := os.Getuid(); uid != 0 {
		return uid
	}
	return 4321
}

// idIs answers `id -u` with uid.
func idIs(uid int) func(string, ...string) (string, error) {
	return func(name string, _ ...string) (string, error) {
		if name != "id" {
			return "", errors.New("not expected")
		}
		return strconv.Itoa(uid) + "\n", nil
	}
}

func TestInstallOnMacWritesALaunchDaemonForTheUser(t *testing.T) {
	root := t.TempDir()
	r := &recorder{}
	res, err := Install(System{Root: root, GOOS: "darwin", Run: r.run, Output: idIs(notRoot())}, Options{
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
	if !strings.Contains(joined, "launchctl bootstrap system "+MacPlistPath) {
		t.Fatalf("calls: %v", r.calls)
	}
	if _, err := Install(System{Root: root, GOOS: "darwin", Run: r.run, Output: idIs(notRoot())}, Options{Binary: "/usr/local/bin/incentru", User: "root"}); err == nil {
		t.Fatal("a LaunchDaemon running as root was installed")
	}
}

func TestInstallOnMacNeedsAUserWhoIsNotRoot(t *testing.T) {
	for name, output := range map[string]func(string, ...string) (string, error){
		"another name of root's": idIs(0),
		"nobody":                 func(string, ...string) (string, error) { return "", errors.New("no such user") },
	} {
		root, r := t.TempDir(), &recorder{}
		if _, err := Install(System{Root: root, GOOS: "darwin", Run: r.run, Output: output}, Options{Binary: "/usr/local/bin/incentru", User: "alex"}); err == nil {
			t.Errorf("%s: installed", name)
		}
		if there, _ := os.ReadDir(root); len(there) > 0 || len(r.calls) > 0 {
			t.Errorf("%s: wrote %v and ran %v", name, there, r.calls)
		}
	}
}

func TestInstallOnMacRefusesALinkedFolder(t *testing.T) {
	for _, folder := range []string{MacStateDir, MacLogDir} {
		root, outside, r := t.TempDir(), t.TempDir(), &recorder{}
		at := filepath.Join(root, folder)
		must(t, os.MkdirAll(filepath.Dir(at), 0o755))
		must(t, os.Symlink(outside, at))
		_, err := Install(System{Root: root, GOOS: "darwin", Run: r.run, Output: idIs(notRoot())}, Options{Binary: "/usr/local/bin/incentru", User: "alex"})
		if err == nil || !strings.Contains(err.Error(), at) {
			t.Errorf("%s is a link: %v", folder, err)
		}
		if there, _ := os.ReadDir(outside); len(there) > 0 || len(r.calls) > 0 {
			t.Errorf("%s is a link: wrote %v and ran %v", folder, there, r.calls)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// snapshot says all there is to see of the files in dir.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	must(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		st := info.Sys().(*syscall.Stat_t)
		fmt.Fprintln(&b, path, info.Mode(), st.Uid, st.Gid, st.Nlink, info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			text, err := os.ReadFile(path)
			fmt.Fprintf(&b, "%q\n", text)
			return err
		}
		return nil
	}))
	return b.String()
}

// The service's user can put links in its folder, and second names of files that are not theirs.
// Installing again reads, changes and gives away nothing outside the folder.
func TestRootInstallsAgainOnAMac(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user, other, third = 4321, 4322, 4323
	const secretText = "INCENTRU_NAME=a-secret-of-roots"
	type mac struct {
		root, state, outside, secret, theirs string
	}
	install := func(m mac, uid int) (Result, []string, error) {
		r := &recorder{}
		res, err := Install(System{Root: m.root, GOOS: "darwin", Run: r.run, Output: idIs(uid)},
			Options{Binary: "/usr/local/bin/incentru", User: "alex"})
		return res, r.calls, err
	}
	// installed is a Mac with the service, and files of root's and of a third user's outside its folder.
	installed := func(t *testing.T) mac {
		m := mac{root: t.TempDir(), outside: t.TempDir()}
		m.state = filepath.Join(m.root, MacStateDir)
		m.secret, m.theirs = filepath.Join(m.outside, "secret"), filepath.Join(m.outside, "theirs")
		must(t, os.WriteFile(m.secret, []byte(secretText), 0o600))
		must(t, os.WriteFile(m.theirs, []byte("theirs"), 0o600))
		must(t, os.Chown(m.theirs, third, third))
		r := &recorder{}
		_, err := Install(System{Root: m.root, GOOS: "darwin", Run: r.run, Output: idIs(user)},
			Options{Binary: "/usr/local/bin/incentru", User: "alex", Name: "office-mac"})
		must(t, err)
		return m
	}
	owner := func(t *testing.T, path string) int {
		info, err := os.Lstat(path)
		must(t, err)
		return int(info.Sys().(*syscall.Stat_t).Uid)
	}

	t.Run("links and second names", func(t *testing.T) {
		m := installed(t)
		in := func(name string) string { return filepath.Join(m.state, name) }
		must(t, os.Symlink(m.outside, in("folder")))
		must(t, os.Symlink(m.secret, in("link")))
		must(t, os.Link(m.secret, in("second")))
		must(t, os.Link(m.theirs, in("third")))
		must(t, os.Symlink(m.secret, filepath.Join(m.root, MacLogFile)))
		must(t, os.MkdirAll(in("routines.d"), 0o700))
		must(t, os.WriteFile(in("routines.d/a.json"), []byte("{}"), 0o600))
		before := snapshot(t, m.outside)
		for _, uid := range []int{user, other} {
			res, _, err := install(m, uid)
			must(t, err)
			if want := []string{in("second"), in("third")}; !slices.Equal(res.Left, want) {
				t.Errorf("left %q, want %q", res.Left, want)
			}
			if after := snapshot(t, m.outside); after != before {
				t.Errorf("outside the folder:\n%s\nbefore:\n%s", after, before)
			}
			for _, path := range []string{m.state, in(SettingsFile), in("routines.d"), in("routines.d/a.json"), filepath.Join(m.root, MacLogDir)} {
				if got := owner(t, path); got != uid {
					t.Errorf("%s belongs to user %d, want %d", path, got, uid)
				}
			}
			if env, err := ReadSettings(m.state); err != nil || env["INCENTRU_NAME"] != "office-mac" {
				t.Errorf("settings = %v, %v", env, err)
			}
		}
		must(t, Uninstall(System{Root: m.root, GOOS: "darwin", Run: (&recorder{}).run}, true))
		if _, err := os.Lstat(m.state); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the folder is still there: %v", err)
		}
		if b, err := os.ReadFile(m.secret); err != nil || string(b) != secretText || owner(t, m.secret) != 0 || owner(t, m.theirs) != third {
			t.Errorf("removing the service changed what is outside: %q, %v", b, err)
		}
	})

	for name, plant := range map[string]func(m mac, settings string) error{
		"settings that are a link":        func(m mac, settings string) error { return os.Symlink(m.secret, settings) },
		"settings that are a second name": func(m mac, settings string) error { return os.Link(m.secret, settings) },
		"settings that are a pipe":        func(_ mac, settings string) error { return syscall.Mkfifo(settings, 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			m := installed(t)
			settings := filepath.Join(m.state, SettingsFile)
			must(t, os.Remove(settings))
			must(t, plant(m, settings))
			before := snapshot(t, m.outside)
			_, calls, err := install(m, user)
			if err == nil || !strings.Contains(err.Error(), settings) || strings.Contains(err.Error(), "a-secret") {
				t.Errorf("error = %v", err)
			}
			if len(calls) > 0 {
				t.Errorf("the service that runs was touched: %v", calls)
			}
			if after := snapshot(t, m.outside); after != before {
				t.Errorf("outside the folder:\n%s\nbefore:\n%s", after, before)
			}
			there, err := os.ReadDir(m.state)
			if must(t, err); len(there) != 1 {
				t.Errorf("the folder holds %v", there)
			}
		})
	}

	t.Run("settings root left there", func(t *testing.T) {
		m := installed(t)
		must(t, os.Chown(filepath.Join(m.state, SettingsFile), 0, 0))
		_, _, err := install(m, user)
		must(t, err)
		if env, _ := ReadSettings(m.state); env["INCENTRU_NAME"] != "office-mac" {
			t.Errorf("settings = %v", env)
		}
	})
}
