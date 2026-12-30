// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/applyfile"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/routines"
)

// appliedFile is the file in the state directory that lists what `incentru apply` created, so
// that --prune removes only that.
const appliedFile = "applied.json"

// applied is the content of appliedFile.
type applied struct {
	Systems  []string `json:"systems,omitempty"`
	Routines []string `json:"routines,omitempty"`
}

func loadApplied(dir string) (applied, error) {
	var a applied
	raw, err := os.ReadFile(filepath.Join(dir, appliedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, fmt.Errorf("%s cannot be read: %w", filepath.Join(dir, appliedFile), err)
	}
	return a, nil
}

func (a applied) save(dir string) error {
	raw, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, appliedFile, append(raw, '\n'), 0o600)
}

// machineDir is the state directory `apply` and `update` work in: the one given, or the one the
// installed service uses when there is one, or the usual default.
func machineDir(given string, getenv func(string) string) string {
	if asOwner == nil && given == "" && getenv("INCENTRU_STATE_DIR") == "" {
		if d, ok := installedServerDir(); ok {
			return d
		}
	}
	return stateDir(given, getenv)
}

// runApply makes this machine's systems and routines match a file: it adds or changes what the
// file lists and leaves everything else alone, except that --prune removes what an earlier apply
// created and the file no longer lists.
func runApply(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("apply", stderr)
	path := l.flags.String("f", "", "the file, or a folder of files, that describes the systems and routines; - reads standard input")
	dry := l.flags.Bool("dry-run", false, "say what would change without changing or testing anything")
	prune := l.flags.Bool("prune", false, "remove the systems and routines an earlier apply created that the file no longer lists")
	if _, code, ok := l.parse(args); !ok {
		return code
	}
	if *path == "" {
		return complain(stderr, 2, "give the file: incentru apply -f <file|folder|->")
	}
	file, err := applyfile.ReadPath(*path, stdin)
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}

	// Everything is read and checked before anything is written.
	secrets := map[string]map[string]string{}
	for _, s := range file.Systems {
		values, err := readSecrets(s, getenv)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		secrets[s.Name] = values
	}
	routineJSON := map[string][]byte{}
	for _, r := range file.Routines {
		b, err := checkRoutine(ctx, *l.dir, *l.locksFile, getenv, r)
		if err != nil {
			return complain(stderr, 1, "routine %s: %v", r.ID, err)
		}
		routineJSON[r.ID] = b
	}

	dir := machineDir(*l.dir, getenv)
	var data local.Data
	var store *local.Store
	if _, err := os.Stat(dir); err == nil || !*dry {
		if store, err = local.Open(dir); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if data, err = store.Load(); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	done, err := loadApplied(dir)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	ops := &nodeOps{directory: dir, locksFile: *l.locksFile, explicitDir: true, getenv: getenv, log: quietLog()}
	failed := false
	say := func(format string, a ...any) { fmt.Fprintf(stdout, format+"\n", a...) }
	fail := func(format string, a ...any) { failed = true; complain(stderr, 1, format, a...) }
	would := func(word string) string {
		if *dry {
			return "would be " + word
		}
		return word
	}

	for _, s := range file.Systems {
		i := -1
		if store != nil {
			i = data.Find(s.Name)
		}
		if i >= 0 && data.Connections[i].Connector != s.Type {
			fail("system %s is a %s system, not %s: remove it first to change its type", s.Name, data.Connections[i].Connector, s.Type)
			continue
		}
		if i >= 0 && systemUnchanged(store, data, data.Connections[i], s, secrets[s.Name]) {
			say("system %s: unchanged", s.Name)
			continue
		}
		word := "added"
		if i >= 0 {
			word = "changed"
		}
		if *dry {
			say("system %s: %s", s.Name, would(word))
			continue
		}
		under, err := clientNamed(store, s.Client)
		if err != nil {
			fail("system %s: %v", s.Name, err)
			continue
		}
		_, err = ops.SaveConnection(ctx, client.ConnectionEdit{New: i < 0, Name: s.Name, Connector: s.Type,
			Set: s.Settings, Secrets: secrets[s.Name], Client: under})
		if err != nil {
			fail("system %s: %v", s.Name, err)
			continue
		}
		if i < 0 && !slices.Contains(done.Systems, s.Name) {
			done.Systems = append(done.Systems, s.Name)
		}
		res, err := ops.TestConnection(ctx, s.Name)
		switch {
		case err != nil:
			failed = true
			say("system %s: %s (test failed: %v)", s.Name, word, err)
		case !res.Works:
			failed = true
			reason := res.Title
			if reason == "" {
				reason = res.Message
			}
			say("system %s: %s (test failed: %s)", s.Name, word, reason)
		default:
			say("system %s: %s (test passed)", s.Name, word)
		}
	}

	routinesDir := filepath.Join(dir, routines.FilesDir)
	for _, r := range file.Routines {
		target := filepath.Join(routinesDir, r.ID+".json")
		old, err := os.ReadFile(target)
		switch {
		case err == nil && bytes.Equal(old, routineJSON[r.ID]):
			say("routine %s: unchanged", r.ID)
			continue
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			fail("routine %s: %v", r.ID, err)
			continue
		}
		word := "added"
		if err == nil {
			word = "changed"
		}
		if !*dry {
			if err := os.MkdirAll(routinesDir, 0o700); err != nil {
				fail("routine %s: %v", r.ID, err)
				continue
			}
			if err := fileutil.WriteAtomic(routinesDir, r.ID+".json", routineJSON[r.ID], 0o600); err != nil {
				fail("routine %s: %v", r.ID, err)
				continue
			}
			if word == "added" && !slices.Contains(done.Routines, r.ID) {
				done.Routines = append(done.Routines, r.ID)
			}
		}
		say("routine %s: %s", r.ID, would(word))
	}

	if *prune {
		// Saving a system above wrote the store again: prune what is there now.
		if store != nil && !*dry {
			if data, err = store.Load(); err != nil {
				return complain(stderr, 1, "%v", err)
			}
		}
		for _, name := range slices.Clone(done.Systems) {
			if slices.ContainsFunc(file.Systems, func(s applyfile.System) bool { return s.Name == name }) {
				continue
			}
			i := -1
			if store != nil {
				i = data.Find(name)
			}
			if i >= 0 && !*dry {
				gone := removeConnection(&data, i)
				if err := store.Save(data); err != nil {
					fail("system %s: %v", name, err)
					continue
				}
				if err := errors.Join(routines.ForgetSystem(dir, gone.ID), forgetMissing(dir, gone.ID)); err != nil {
					fail("system %s: %v", name, err)
				}
			}
			if !*dry {
				done.Systems = slices.DeleteFunc(done.Systems, func(n string) bool { return n == name })
			}
			if i >= 0 {
				say("system %s: %s", name, would("removed"))
			}
		}
		for _, id := range slices.Clone(done.Routines) {
			if slices.ContainsFunc(file.Routines, func(r applyfile.Routine) bool { return r.ID == id }) {
				continue
			}
			target := filepath.Join(routinesDir, id+".json")
			_, statErr := os.Stat(target)
			if statErr == nil && !*dry {
				if err := os.Remove(target); err != nil {
					fail("routine %s: %v", id, err)
					continue
				}
			}
			if !*dry {
				done.Routines = slices.DeleteFunc(done.Routines, func(n string) bool { return n == id })
			}
			if statErr == nil {
				say("routine %s: %s", id, would("removed"))
			}
		}
	}

	if !*dry {
		if err := done.save(dir); err != nil {
			fail("%v", err)
		}
	}
	if failed {
		return 1
	}
	return 0
}

// readSecrets reads a system's secrets from the environment and files its entry names. The
// values are trimmed of a trailing newline.
func readSecrets(s applyfile.System, getenv func(string) string) (map[string]string, error) {
	out := map[string]string{}
	for field, src := range s.Secrets {
		var value string
		if src.Env != "" {
			value = getenv(src.Env)
			if value == "" {
				return nil, fmt.Errorf("system %s: the secret %s is read from the environment variable %s, which is not set", s.Name, field, src.Env)
			}
		} else {
			raw, err := named.ReadFile(src.File)
			if err != nil {
				return nil, fmt.Errorf("system %s: the secret %s cannot be read from %s: %w", s.Name, field, src.File, err)
			}
			value = strings.TrimRight(string(raw), "\r\n")
			if value == "" {
				return nil, fmt.Errorf("system %s: the file %s for the secret %s is empty", s.Name, src.File, field)
			}
		}
		out[field] = value
	}
	return out, nil
}

// checkRoutine turns a routine of the file into the JSON of a routine file and checks it the way
// `incentru routines check` does.
func checkRoutine(ctx context.Context, dir, locksFile string, getenv func(string) string, r applyfile.Routine) ([]byte, error) {
	b, err := r.JSON()
	if err != nil {
		return nil, err
	}
	var parsed contract.Routine
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return nil, err
	}
	parsed.ID = r.ID
	if err := routines.Check(parsed); err != nil {
		return nil, err
	}
	directory := machineDir(dir, getenv)
	if _, err := os.Stat(directory); err != nil {
		return b, nil // a new machine has none of the tasks yet
	}
	if parsed.When.Schedule != nil && slices.ContainsFunc(parsed.Do, func(d contract.Do) bool { return d.Task != nil }) {
		if _, err := checkBrake(ctx, directory, locksFile, getenv, parsed); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// clientNamed is the id of the client a system in a file is under, adding the client when there
// is none called that: "" for none, and nil when the file does not say.
func clientNamed(store *local.Store, name *string) (*string, error) {
	if name == nil {
		return nil, nil
	}
	if strings.TrimSpace(*name) == "" {
		return new(string), nil
	}
	var id string
	err := store.Change(func(d *local.Data) error {
		c, ok := d.ClientByName(*name)
		if !ok {
			var err error
			if c, err = d.AddClient(*name, nil); err != nil {
				return err
			}
		}
		id = c.ID
		return nil
	})
	return &id, err
}

// systemUnchanged says whether the stored connection already has what the file describes: the
// client and the settings it lists, and the secrets it lists once opened.
func systemUnchanged(store *local.Store, d local.Data, c local.Connection, s applyfile.System, secrets map[string]string) bool {
	if s.Client != nil && !strings.EqualFold(d.ClientName(c), strings.Join(strings.Fields(*s.Client), " ")) {
		return false
	}
	same := func(a, b any) bool {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return bytes.Equal(x, y)
	}
	for field, want := range s.Settings {
		if got, ok := c.Config[field]; !ok || local.IsSecret(got) || !same(got, want) {
			return false
		}
	}
	if len(secrets) == 0 {
		return true
	}
	if !store.HasKey() {
		return false
	}
	env, err := store.Key()
	if err != nil {
		return false
	}
	for field, want := range secrets {
		ref, ok := c.Config[field].(map[string]any)
		if !ok || !local.IsSecret(ref) {
			return false
		}
		sealed, _ := ref["secret_ref"].(string)
		if _, got, err := env.Get(sealed); err != nil || got != want {
			return false
		}
	}
	return true
}
