// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// BaseEnv names the installed binary for a staged build, which execs it to restart.
const BaseEnv = "INCENTRU_BASE_BINARY"

// Launch is what Decide needs to know about the process that is starting.
type Launch struct {
	StateDir string
	// Self is the running executable.
	Self string
	// Version is the running build's.
	Version string
	// Pin is the owner's pinned_version lock; "" pins nothing.
	Pin string
	// Enabled is false when self-update is turned off on the machine.
	Enabled bool
	GOOS    string
	GOARCH  string
	Now     func() time.Time
}

// Enabled reports whether this machine lets the agent update itself: on Linux, unless
// INCENTRU_SELF_UPDATE is false.
func Enabled(getenv func(string) string) bool {
	return runtime.GOOS == "linux" && !TurnedOff(getenv)
}

// StandaloneEnabled reports whether incentru on a machine that is not enrolled may run a
// release it staged itself, when its owner asks for one: on Linux and macOS, unless
// INCENTRU_SELF_UPDATE is false.
func StandaloneEnabled(getenv func(string) string) bool {
	return standaloneEnabled(runtime.GOOS, getenv)
}

func standaloneEnabled(goos string, getenv func(string) string) bool {
	return (goos == "linux" || goos == "darwin") && !TurnedOff(getenv)
}

// TurnedOff reports whether INCENTRU_SELF_UPDATE turns self-update off.
func TurnedOff(getenv func(string) string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv("INCENTRU_SELF_UPDATE"))) {
	case "false", "0", "no", "off":
		return true
	}
	return false
}

// Decide returns the staged build the base should run instead of itself, or "" to run itself.
// A staged build never runs another one. An unconfirmed build counts one more start, and after
// MaxAttempts it is marked bad and the node goes back to the build before it.
func Decide(l Launch) (string, error) {
	if l.Now == nil {
		l.Now = time.Now
	}
	if l.GOOS == "" {
		l.GOOS, l.GOARCH = runtime.GOOS, runtime.GOARCH
	}
	s := Open(l.StateDir)
	if within(l.Self, s.Dir) || !l.Enabled {
		return "", nil
	}
	var path string
	_, err := s.Update(func(st *State) bool {
		changed := false
		for st.Current != "" {
			if !Newer(st.Current, l.Version) || (l.Pin != "" && l.Pin != st.Current) {
				return changed // a newer installed build supersedes what is staged, or the owner pinned another
			}
			if !st.Confirmed && st.Attempts >= MaxAttempts {
				st.fallBack(l.Version, agentv2.UpdateReport_OUTCOME_ROLLED_BACK,
					fmt.Sprintf("version %s did not start properly in %d starts", st.Current, MaxAttempts), l.Now())
				changed = true
				continue
			}
			if err := check(s, st.Current, l.GOOS, l.GOARCH); err != nil {
				st.fallBack(l.Version, agentv2.UpdateReport_OUTCOME_FAILED, err.Error(), l.Now())
				changed = true
				continue
			}
			if !st.Confirmed {
				st.Attempts++
				changed = true
			}
			path = s.Binary(st.Current)
			return true
		}
		return changed
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

// Chosen returns the staged build a short-lived command, such as the `incentru mcp` an AI tool
// starts, should run instead of the installed one, or "" to run itself. It follows Decide's
// rules but only reads: it runs only a build that `incentru up` already started and confirmed,
// counts no starts and never changes the update state, so a build that is still being tried
// stays with the process that tries it.
func Chosen(l Launch) string {
	if l.GOOS == "" {
		l.GOOS, l.GOARCH = runtime.GOOS, runtime.GOARCH
	}
	s := Open(l.StateDir)
	if within(l.Self, s.Dir) || !l.Enabled {
		return ""
	}
	st, err := s.Load()
	if err != nil || st.Current == "" || !st.Confirmed || !Newer(st.Current, l.Version) ||
		(l.Pin != "" && l.Pin != st.Current) {
		return ""
	}
	if check(s, st.Current, l.GOOS, l.GOARCH) != nil {
		return ""
	}
	return s.Binary(st.Current)
}

// check compares the staged build with its manifest. It catches a damaged file; it is not a
// trust check, since whoever can write the state directory already holds the node's identity.
func check(s *Store, v, goos, goarch string) error {
	b, err := os.ReadFile(filepath.Join(s.Dir, v, ManifestFile))
	if err != nil {
		return fmt.Errorf("the manifest of version %s cannot be read: %v", v, err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("the manifest of version %s cannot be read: %v", v, err)
	}
	e, ok := m.Entry(goos, goarch)
	if !ok {
		return fmt.Errorf("version %s has no build for %s/%s", v, goos, goarch)
	}
	f, err := os.Open(s.Binary(v))
	if err != nil {
		return fmt.Errorf("the build of version %s cannot be read: %v", v, err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
		return fmt.Errorf("the build of version %s on disk does not match its manifest", v)
	}
	return nil
}

func within(path, dir string) bool {
	if path == "" {
		return false
	}
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// ExecEnv is env with BaseEnv set to base, unless it is set already.
func ExecEnv(env []string, base string) []string {
	for _, kv := range env {
		if strings.HasPrefix(kv, BaseEnv+"=") {
			return env
		}
	}
	return append(slices.Clone(env), BaseEnv+"="+base)
}

// Base is the installed binary: BaseEnv when a staged build runs, or else the running one.
func Base(getenv func(string) string) (string, error) {
	if b := getenv(BaseEnv); b != "" {
		return b, nil
	}
	return os.Executable()
}
