// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// folderUserID is the user who owns the state folder in these tests.
const folderUserID = 4321

func needsRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
}

// openTempDir is a temporary folder of root's that every user can look into.
func openTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{filepath.Dir(dir), dir} {
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// giveAway makes everything in dir the folder's user's.
func giveAway(t *testing.T, dir string) {
	t.Helper()
	if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		return errors.Join(err, os.Lchown(path, folderUserID, folderUserID))
	}); err != nil {
		t.Fatal(err)
	}
}

// usersFolder is a state folder that belongs to another user.
func usersFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(openTempDir(t), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	giveAway(t, dir)
	return dir
}

func write(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// contents says of everything in dir what it is, whose it is, when it changed and what it holds.
func contents(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		st := info.Sys().(*syscall.Stat_t)
		fmt.Fprintf(&b, "%s %v %d:%d %d %v", strings.TrimPrefix(path, dir), info.Mode(), st.Uid, st.Gid, st.Nlink, info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, " %q", raw)
		}
		b.WriteString("\n")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// namesIn are the paths of the files and folders in dir, relative to it.
func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if rel, _ := filepath.Rel(dir, path); err == nil && rel != "." {
			names = append(names, rel)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return names
}

// The commands TestRootPlantedLinksLeadNowhere types. OUT is a folder of root's, for the files a
// command is told to read, and STATE the state folder.
var plantedCommands = []string{
	"connection add website --name other --set addresses=127.0.0.1:1",
	"connection set site --description new",
	"connection test site",
	"connection remove site",
	"connection list",
	"clients add Example",
	"settings history --keep-days 9",
	"settings masking --preset hide-personal",
	"tasks list",
	"index refresh",
	"access",
	"checkup site",
	"routines list",
	"routines on morning",
	"locks try --from-now --read-only",
	"pause",
	"resume",
	"reach",
	"integrations list",
	"activity check",
	"apply -f OUT/apply.yaml",
	"data show",
	"data delete --yes",
	"relay key --public-url https://relay.example.org",
	"relay key --new --public-url https://relay.example.org",
	"relay key --new --public-url https://relay.example.org --state-dir STATE/relay",
	"update --check",
	"status",
	"mcp",
	"a-command-nobody-knows",
	"up",
	"client --no-browser --port 0",
}

const applied1 = `systems:
  - name: applied
    type: website
    settings: {addresses: "127.0.0.1:1"}
routines: []
`

// The user who owns the state folder can put a link under any name a command of root's writes.
// Nothing outside the folder changes: no file or folder is made, written, given away or removed.
func TestRootPlantedLinksLeadNowhere(t *testing.T) {
	needsRoot(t)
	first := usersFolder(t)
	for _, args := range [][]string{
		{"connection", "add", "website", "--name", "site", "--set", "addresses=127.0.0.1:1"},
		{"connection", "add", "echo", "--name", "echo"},
		{"settings", "history", "--keep-days", "7"},
		{"connection", "test", "site"},
	} {
		if _, errOut := asInstalled(t, first, args...); strings.Contains(errOut, "denied") {
			t.Fatalf("%v: %s", args, errOut)
		}
	}
	had := namesIn(t, first)
	if !slices.Contains(had, "local.json") {
		t.Fatalf("the commands before wrote only %v", had)
	}
	// Commands that go on until they are stopped are stopped soon.
	runs := func(t *testing.T, dir, out, command string) string {
		args := strings.Fields(strings.NewReplacer("OUT", out, "STATE", dir).Replace(command))
		if command == "up" || strings.HasPrefix(command, "client ") {
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			cmd := installed(t, ctx, dir, args...)
			cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
			cmd.WaitDelay = 10 * time.Second
			b, _ := cmd.CombinedOutput()
			return string(b)
		}
		stdout, stderr := asInstalled(t, dir, args...)
		return stdout + stderr
	}
	folders := func(t *testing.T) (dir, out string) {
		base := openTempDir(t)
		dir, out = filepath.Join(base, "state"), filepath.Join(base, "out")
		if err := errors.Join(os.CopyFS(dir, os.DirFS(first)), os.Chmod(dir, 0o700), os.Mkdir(out, 0o755)); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(out, "apply.yaml"), applied1)
		return dir, out
	}
	busy := make(chan struct{}, 8)
	for _, command := range plantedCommands {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			busy <- struct{}{}
			defer func() { <-busy }()
			dir, out := folders(t)
			giveAway(t, dir)
			said := runs(t, dir, out, command)
			names := namesIn(t, dir)
			for _, n := range slices.Clone(names) {
				names = append(names, n+".tmp", n+".new")
			}
			for _, n := range had {
				if !slices.Contains(names, n) {
					names = append(names, n) // the command removed it
				}
			}
			slices.Sort(names)
			// Links in place of the first name on each path, then of the last.
			for _, deep := range []bool{false, true} {
				for _, to := range []string{"file", "missing", "folder"} {
					dir, out := folders(t)
					planted := 0
					for _, name := range names {
						info, err := os.Lstat(filepath.Join(first, name))
						if deep && (err == nil && info.IsDir() || slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, name+"/") })) {
							_ = os.MkdirAll(filepath.Join(dir, name), 0o700)
							continue
						}
						if !deep && strings.Contains(name, "/") {
							continue
						}
						target := filepath.Join(out, fmt.Sprintf("%d-%s", planted, to))
						switch to {
						case "file":
							// What the file held before lets the command get as far as it can.
							held, _ := os.ReadFile(filepath.Join(dir, name))
							if err := errors.Join(os.WriteFile(target, held, 0o644), os.Chmod(target, 0o644)); err != nil {
								t.Fatal(err)
							}
						case "folder":
							if err := os.Mkdir(target, 0o755); err != nil {
								t.Fatal(err)
							}
						}
						if err := errors.Join(os.RemoveAll(filepath.Join(dir, name)), os.Symlink(target, filepath.Join(dir, name))); err != nil {
							t.Fatal(err)
						}
						planted++
					}
					giveAway(t, dir)
					before := contents(t, out)
					said := runs(t, dir, out, command)
					if after := contents(t, out); after != before {
						t.Errorf("links to a %s (deep %v) lead out:\nbefore:\n%s\nafter:\n%s\nit said: %s", to, deep, before, after, said)
					}
				}
			}
			t.Logf("%d names; it said: %.200q", len(names), said)
		})
	}
}

// A system set up on the state folder reads what the folder's user may read, also when root types
// the command.
func TestRootsRightsOpenNoSystem(t *testing.T) {
	needsRoot(t)
	dir := usersFolder(t)
	closed := filepath.Join(filepath.Dir(dir), "closed")
	if err := os.Mkdir(closed, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(closed, "secret.csv"), "a,b\n1,2\n")
	for _, connector := range []string{"files", "spreadsheet"} {
		_, _ = asInstalled(t, dir, "connection", "add", connector, "--name", connector, "--set", map[string]string{"files": "address=" + closed, "spreadsheet": "path=" + filepath.Join(closed, "secret.csv")}[connector])
		out, errOut := asInstalled(t, dir, "connection", "test", connector)
		if !strings.Contains(out+errOut, "permission denied") {
			t.Errorf("%s: %q %q", connector, out, errOut)
		}
	}
}

// Files root names on the command line are opened with root's rights.
func TestRootNamesFilesOnlyRootCanOpen(t *testing.T) {
	needsRoot(t)
	dir, roots := usersFolder(t), t.TempDir()
	if err := os.Chmod(roots, 0o700); err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(roots, name) }
	secret := write(t, at("secret"), "a-secret-value")
	system := `systems:
  - name: desk
    type: http
    settings: {base_url: "http://127.0.0.1:1", auth: {type: bearer}}
    secrets: {token: {file: ` + secret + `}}
`
	file := write(t, at("systems.yaml"), system)
	run := func(want string, args ...string) {
		t.Helper()
		if out, errOut := asInstalled(t, dir, args...); !strings.Contains(out+errOut, want) {
			t.Errorf("%v: %q %q; want %q", args, out, errOut, want)
		}
	}
	run("system desk: added", "apply", "-f", file)
	run("system desk: unchanged", "apply", "-f", file)
	run("system desk: unchanged", "apply", "-f", roots)

	// A file the folder's user can write names no secret of root's.
	theirs := write(t, filepath.Join(filepath.Dir(dir), "theirs.yaml"), system)
	if err := os.Chown(theirs, folderUserID, folderUserID); err != nil {
		t.Fatal(err)
	}
	run("permission denied", "apply", "-f", theirs)

	pass := write(t, at("passphrase"), "a long enough passphrase\n")
	run("Saved your setup", "data", "export", at("setup.incentru"), "--passphrase-file", pass)
	info, err := os.Stat(at("setup.incentru"))
	if err != nil {
		t.Fatal(err)
	}
	if ownerOf(t, at("setup.incentru")) != 0 || info.Mode().Perm() != 0o600 {
		t.Errorf("the export is user %d's, with mode %v", ownerOf(t, at("setup.incentru")), info.Mode())
	}
	run("system desk: unchanged", "apply", "-f", file)
	run("", "connection", "remove", "desk")
	run("desk", "data", "import", "--passphrase-file", pass, at("setup.incentru"))
	run("desk", "connection", "list")
	run("incentru activity export", "activity", "export", "--output", at("events"), "--format", "none")
	run("", "activity", "export", "--output", at("events"))
	if ownerOf(t, at("events")) != 0 {
		t.Error("the exported events are not root's")
	}

	run("added folder", "connection", "add", "files", "--name", "folder", "--set", "address="+roots)
	run("permission denied", "connection", "test", "folder")
}

// `update` downloads, tries and stages a release as the folder's user. Root's process does the one
// thing that takes root: it starts the service again.
func TestRootUpdatesAsTheOwner(t *testing.T) {
	needsRoot(t)
	dir := usersFolder(t)
	build := []byte("#!/bin/sh\n[ \"$(/usr/bin/id -u)\" = 4321 ] && echo incentru 999.0.0 " + runtime.GOOS + "/" + runtime.GOARCH + "\n")
	url := releaseServer(t, build, build)
	restarts := filepath.Join(t.TempDir(), "restarts")
	cmd := installed(t, context.Background(), dir, "update", "--state-dir", dir)
	cmd.Env = append(cmd.Env, "INCENTRU_DOWNLOAD_URL="+url, "INCENTRU_TEST_RESTARTS="+restarts)
	for _, key := range updateKeys() {
		cmd.Env = append(cmd.Env, "INCENTRU_TEST_RELEASE_KEY="+hex.EncodeToString(key))
	}
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "999.0.0 is in place, and the service started again") {
		t.Fatalf("%s, %v", out, err)
	}
	if b, err := os.ReadFile(restarts); err != nil || string(b) != "restarted by 0\n" {
		t.Errorf("the service was restarted: %q, %v", b, err)
	}
	for _, name := range namesIn(t, dir) {
		if ownerOf(t, filepath.Join(dir, name)) != folderUserID {
			t.Errorf("%s is root's", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "releases", "999.0.0", "incentru")); err != nil {
		t.Error(err)
	}
}

// While the service tries a release, no command that root types runs or confirms it: the service
// must be able to go back to the release before.
func TestRootLeavesATriedReleaseToTheService(t *testing.T) {
	needsRoot(t)
	hello := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"ping"}
`
	for _, tried := range []string{"999.0.0", version.Version} { // another build, and this one
		dir := stagedScript(t)
		releases := update.Open(dir)
		if _, err := releases.Update(func(st *update.State) bool {
			st.Current, st.Confirmed, st.Attempts = tried, false, 1
			return true
		}); err != nil {
			t.Fatal(err)
		}
		giveAway(t, dir)
		for _, command := range []string{"mcp", "status", "help"} {
			cmd := installed(t, context.Background(), dir, command)
			cmd.Env = append(cmd.Env, "INCENTRU_TEST_RELEASE_KEY="+hex.EncodeToString(testKey))
			cmd.Stdin = strings.NewReader(hello)
			out, _ := cmd.CombinedOutput()
			if strings.HasPrefix(string(out), "staged") || command == "mcp" && !strings.Contains(string(out), `"id":2`) {
				t.Errorf("%s with release %s being tried: %s", command, tried, out)
			}
			if st, err := releases.Load(); err != nil || st.Current != tried || st.Confirmed || st.Attempts != 1 {
				t.Errorf("%s leaves the state of release %s as %+v, %v", command, tried, st, err)
			}
		}
	}
}

// installed is this build as the installed program with args, in the state directory dir.
func installed(t *testing.T, ctx context.Context, dir string, args ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Env = append(os.Environ(), "INCENTRU_TEST_RUN_MAIN=main", "INCENTRU_STATE_DIR="+dir, "INCENTRU_PAIR_LISTEN=127.0.0.1:0")
	return cmd
}

// syncBuffer is what a command that still runs has said.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// childOf waits for the process pid to start another one, and returns that.
func childOf(t *testing.T, pid int) int {
	t.Helper()
	for range 100 {
		out, _ := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
		if n, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil {
			return n
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no process was started")
	return 0
}

func gone(pid int) bool {
	for range 250 {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// The command runs without anything of root's, and ends with the process root started.
func TestRootsCommandGivesUpRoot(t *testing.T) {
	needsRoot(t)
	dir := usersFolder(t)
	extra, err := os.Open("/etc/hostname")
	if err != nil {
		t.Skip(err)
	}
	defer extra.Close()
	start := func() (*exec.Cmd, int, *syncBuffer) {
		var said syncBuffer
		cmd := installed(t, context.Background(), dir, "client", "--no-browser", "--port", "0")
		cmd.Env = append(cmd.Env, "ROOTS_TOKEN=for-root-alone")
		cmd.Stdout, cmd.Stderr = &said, &said
		cmd.ExtraFiles = []*os.File{extra, extra, extra, extra}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		child := childOf(t, cmd.Process.Pid)
		for range 250 {
			if strings.Contains(said.String(), "http://127.0.0.1") {
				return cmd, child, &said
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("the Client did not start: %s", said.String())
		return nil, 0, nil
	}

	cmd, child, _ := start()
	proc := "/proc/" + strconv.Itoa(child)
	if status, err := os.ReadFile(proc + "/status"); err == nil {
		fields := map[string]string{}
		for _, line := range strings.Split(string(status), "\n") {
			k, v, _ := strings.Cut(line, ":")
			fields[k] = strings.Join(strings.Fields(v), " ")
		}
		id := strconv.Itoa(folderUserID)
		all := strings.Join([]string{id, id, id, id}, " ")
		if fields["Uid"] != all || fields["Gid"] != all || fields["Groups"] != "" || strings.Trim(fields["CapPrm"]+fields["CapEff"], "0") != "" {
			t.Errorf("it runs as user %q, group %q, groups %q, with capabilities %q", fields["Uid"], fields["Gid"], fields["Groups"], fields["CapPrm"])
		}
		// The files of a process its own user can't trace are root's.
		if ownerOf(t, proc+"/environ") != 0 {
			t.Error("its user can trace it")
		}
		fds, _ := os.ReadDir(proc + "/fd")
		for _, fd := range fds {
			if to, _ := os.Readlink(proc + "/fd/" + fd.Name()); to == "/etc/hostname" {
				t.Errorf("it holds file %s of root's shell", fd.Name())
			}
		}
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("stopped, it ends with %v", err)
	}
	if !gone(child) {
		t.Error("the command goes on after SIGTERM")
	}

	cmd, child, _ = start()
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !gone(child) {
		_ = syscall.Kill(child, syscall.SIGKILL)
		t.Error("the command goes on without root's process")
	}
}

// The exit code is the command's, and a failure to give up root ends it.
func TestRootsCommandEndsWithItsCode(t *testing.T) {
	needsRoot(t)
	dir := usersFolder(t)
	code := func(cmd *exec.Cmd) (int, string) {
		out, _ := cmd.CombinedOutput()
		return cmd.ProcessState.ExitCode(), string(out)
	}
	for want, args := range map[int][]string{0: {"connection", "list"}, 1: {"connection", "show", "none"}, 2: {"connection", "nothing"}} {
		if got, out := code(installed(t, context.Background(), dir, args...)); got != want {
			t.Errorf("%v ends with %d, want %d: %s", args, got, want, out)
		}
	}
	for _, mark := range []string{"", "{}", `{"dir":"/","uid":0,"gid":0}`, `{"dir":"` + dir + `","uid":4321,"gid":4321,"groups":[]}`} {
		cmd := installed(t, context.Background(), dir, "connection", "list")
		cmd.Env = append(cmd.Env, asOwnerEnv+"="+mark)
		if got, out := code(cmd); got != 1 || !strings.Contains(out, "can't go on as user") {
			t.Errorf("with the mark %q it ends with %d: %s", mark, got, out)
		}
	}
}

// The user whose rights a command needs is the one who can change what it works on.
func TestRootFindsWhoseFolderItIs(t *testing.T) {
	needsRoot(t)
	base := openTempDir(t)
	theirs, roots := filepath.Join(base, "theirs"), filepath.Join(base, "roots")
	if err := errors.Join(os.Mkdir(theirs, 0o700), os.Mkdir(roots, 0o700), os.Chown(theirs, folderUserID, folderUserID),
		os.Symlink(roots, filepath.Join(theirs, "to-roots")), os.Lchown(filepath.Join(theirs, "to-roots"), folderUserID, folderUserID),
		os.Symlink(theirs, filepath.Join(roots, "to-theirs"))); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{theirs: folderUserID, theirs + "/missing/too": folderUserID, theirs + "/to-roots": folderUserID,
		roots + "/to-theirs": folderUserID, roots: 0, roots + "/missing": 0, "/": 0} {
		if uid, _, ok := folderUser(path); uid != want || ok != (want != 0) {
			t.Errorf("%s: user %d, %v; want %d", path, uid, ok, want)
		}
	}
}

func TestKeepsRoot(t *testing.T) {
	for command, want := range map[string]bool{"": false, "up": false, "update": false, "mcp": false, "locks try": false, "tasks list": false,
		"a-new-command": false, "server run": false, "server pair": false, "connector list": false, "connector": false, "version": true, "setup cursor": true,
		"relay key": true, "service run": true, "server install": true, "server uninstall": true, "server logs": runtime.GOOS != "darwin", "server": true, "connector test x": true} {
		if got := keepsRoot(strings.Fields(command)); got != want {
			t.Errorf("%q keeps root: %v", command, got)
		}
	}
}

// Root's process opens what the command line names, for the use the command has for it.
func TestNamedFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.yaml"), "systems:\n  - {name: a, type: http, secrets: {token: {file: /secrets/a}}}\n")
	write(t, filepath.Join(dir, "b.txt"), "")
	locksFile := "/etc/incentru/locks.json"
	for _, c := range []struct {
		args string
		want string
	}{
		{"", ""},
		{"status", ""},
		{"status --locks-file /l", "-default read:/l"},
		{"up --setup-key-file=/k", "read:/k"},
		{"apply -f DIR", "read:DIR read:DIR/a.yaml read:/secrets/a"},
		{"apply -f -", ""},
		{"connection add http --name x --set folder=/no --secret-file token=/s --secret-file other=/o --openapi /api", "read:/s read:/o read:/api"},
		{"connection set x --description-file -", ""},
		{"connection add-many /list --yes", "read:/list"},
		{"data export /f --passphrase-file /p", "read:/p write:/f write:/p"},
		{"data import --preview /f", "read:/f"},
		{"data delete --yes", ""},
		{"tasks run leaving --rows /r --save /s", "read:/r new:/s"},
		{"tasks check /t", "read:/t"},
		{"routines check /t", "read:/t"},
		{"checkup example.org --pdf /p", "write:/p"},
		{"clients report Example --pdf /p", "write:/p"},
		{"activity export --output /o --cursor /c --syslog-ca /ca", "append:/o read:/c replace:/c read:/ca"},
		{"integrations install /x-1.tar.gz", "read:/x-1.tar.gz read:/x-1.release.json read:/x-1.release.json.sig"},
		{"integrations install --dev /x", "tree:/x"},
		{"integrations install x", ""},
		{"integrations offer x y --out /o", "write:/o"},
		{"tasks offer own:x --out=/o", "write:/o"},
		{"server status", "read:/etc/incentru/incentru.env"},
	} {
		args := strings.Fields(strings.ReplaceAll(c.args, "DIR", dir))
		var got []string
		for _, r := range namedFiles(args, func(string) string { return "" }, func(string) bool { return false }) {
			got = append(got, string(r.May)+":"+r.Path)
		}
		want := strings.Fields(strings.ReplaceAll(c.want, "DIR", dir))
		if len(want) > 0 && want[0] == "-default" {
			want = want[1:]
		} else if len(args) > 0 {
			want = append([]string{"read:" + locksFile}, want...)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", c.args, got, want)
		}
	}
	steered := namedFiles([]string{"apply", "-f", dir}, func(string) string { return "" }, func(string) bool { return true })
	if slices.ContainsFunc(steered, func(r named.Rule) bool { return r.Path == "/secrets/a" }) {
		t.Error("a file that another user can write names root's secrets")
	}
}

// ownFiles are the functions of this command that open files with package os: files of the state
// folder, of incentru itself, or of a command that keeps root.
var ownFiles = []string{"activityCopy", "connectorTest", "copyAside", "demoOn", "installLocks", "isStandaloneBeat", "keepFiles", "loadApplied",
	"readConfig", "runApply", "runRelay", "runWindowsService", "spawnIncentru", "tailFile"}

// A file that a person names on the command line is opened with package named, so that it also works
// when root types the command. A function that opens another file with package os is listed above.
func TestNamedFilesAreOpenedAsNamed(t *testing.T) {
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if s, ok := n.(*ast.SelectorExpr); ok {
					if pkg, ok := s.X.(*ast.Ident); ok && pkg.Name == "os" &&
						slices.Contains([]string{"ReadFile", "Open", "OpenFile", "WriteFile", "Create"}, s.Sel.Name) {
						found = append(found, fn.Name.Name)
					}
				}
				return true
			})
		}
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for _, name := range found {
		if !slices.Contains(ownFiles, name) {
			t.Errorf("%s opens a file with package os: if a person names the file, use package named", name)
		}
	}
	for _, name := range ownFiles {
		if !slices.Contains(found, name) {
			t.Errorf("%s opens no file with package os any more: take it off the list", name)
		}
	}
}

// Programs the command starts, whose environment their user can read, get none of root's secrets.
func TestOwnerEnvironmentHoldsNoSecrets(t *testing.T) {
	before := os.Environ()
	t.Cleanup(func() {
		os.Clearenv()
		for _, kv := range before {
			name, v, _ := strings.Cut(kv, "=")
			_ = os.Setenv(name, v)
		}
	})
	for _, name := range []string{"ROOTS_TOKEN", "INCENTRU_SETUP_KEY", "INCENTRU_SECRET_MAIL", "INCENTRU_NAME"} {
		_ = os.Setenv(name, "value")
	}
	getenv := ownerEnvironment(folderOwner{Dir: "/srv/state", Home: "/srv/state", Name: "service"})
	for _, name := range []string{"ROOTS_TOKEN", "INCENTRU_SETUP_KEY", "INCENTRU_SECRET_MAIL"} {
		if os.Getenv(name) != "" || getenv(name) != "value" {
			t.Errorf("%s: programs get %q, the command %q", name, os.Getenv(name), getenv(name))
		}
	}
	if os.Getenv("INCENTRU_NAME") != "value" || os.Getenv("HOME") != "/srv/state" {
		t.Errorf("programs get the name %q and the home %q", os.Getenv("INCENTRU_NAME"), os.Getenv("HOME"))
	}
	if os.Getenv("INCENTRU_STATE_DIR") != "/srv/state" || getenv("INCENTRU_STATE_DIR") != "" {
		t.Errorf("programs get the folder %q, the command %q", os.Getenv("INCENTRU_STATE_DIR"), getenv("INCENTRU_STATE_DIR"))
	}
}
