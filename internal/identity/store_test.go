// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	ca := newIssuer(t)
	dir := filepath.Join(t.TempDir(), "state")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrNone) {
		t.Fatalf("an empty directory: got %v, want ErrNone", err)
	}

	state := enrolled(t, ca)
	state, err = state.BeginRenewal()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	// A second store on the same directory reads what the first one wrote.
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := reopened.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, state) {
		t.Errorf("loaded state differs:\n got %+v\nwant %+v", loaded, state)
	}
	if _, err := loaded.ClientCertificate(); err != nil {
		t.Errorf("the loaded identity cannot connect: %v", err)
	}
}

func TestStoreKeepsKeysPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits do not apply")
	}
	dir := filepath.Join(t.TempDir(), "state")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	state, err := New("https://cp.example.test", "host-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Errorf("directory mode %04o, want 0700", info.Mode().Perm())
	}
	if info, _ := os.Stat(store.Path()); info.Mode().Perm() != 0o600 {
		t.Errorf("file mode %04o, want 0600", info.Mode().Perm())
	}

	// A directory that other users can enter is refused rather than silently used.
	shared := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(shared); err == nil || !strings.Contains(err.Error(), "owner-only") {
		t.Errorf("a world-readable directory: got %v", err)
	}
}

func TestSaveReplacesTheFileAndLeavesNothingBehind(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// What an interrupted earlier save leaves: a temporary file beside the real one.
	stray := filepath.Join(dir, fileName+".123.tmp")
	if err := os.WriteFile(stray, []byte("{half a file"), 0o600); err != nil {
		t.Fatal(err)
	}

	first, _ := New("https://one.example.test", "host-1")
	second, _ := New("https://two.example.test", "host-1")
	for _, state := range []State{first, second} {
		if err := store.Save(state); err != nil {
			t.Fatal(err)
		}
		loaded, err := store.Load()
		if err != nil {
			t.Fatalf("load beside a stray temporary file: %v", err)
		}
		if loaded.URL != state.URL || string(loaded.Current.Key) != string(state.Current.Key) {
			t.Errorf("loaded %q, want %q", loaded.URL, state.URL)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{fileName, fileName + ".123.tmp"}; !reflect.DeepEqual(names, want) {
		t.Errorf("directory holds %v, want %v (Save must not leave its own temporary files)", names, want)
	}
}

func TestLoadRefusesWhatItCannotTrust(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"truncated":       `{"version": 1, "url": "https://cp.exa`,
		"another format":  `{"version": 2, "url": "https://cp.example.test"}`,
		"no version":      `{"url": "https://cp.example.test"}`,
		"not json at all": "\x00\x01\x02",
	} {
		if err := os.WriteFile(store.Path(), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		state, err := store.Load()
		if err == nil {
			t.Errorf("%s: loaded as %+v", name, state)
		}
		if errors.Is(err, ErrNone) {
			t.Errorf("%s: reported as no identity, which would make the agent enrol again", name)
		}
	}
}

func TestWipe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Wipe(); err != nil {
		t.Errorf("wiping an empty store: %v", err)
	}
	state, _ := New("https://cp.example.test", "host-1")
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	if err := store.Wipe(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrNone) {
		t.Errorf("after a wipe: got %v, want ErrNone", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a wipe left %d files", len(entries))
	}
}
