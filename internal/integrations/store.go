// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package integrations installs, loads and removes the integrations on this machine: connector
// modules beside those that ship with incentru.
//
// An integration comes from a signed marketplace release, or from a folder (a module someone is
// writing, installed with --dev). A marketplace integration is verified when it is installed
// and again every time it is loaded: its release document must carry a valid signature by a
// trusted marketplace key, and the files on disk must be exactly the ones the release lists.
// One that fails is left out, never loaded as unverified. An integration from a folder is
// loaded as not verified.
//
// Each integration is a directory named after its key, holding the module's files and
// installed.json, which records where it came from.
package integrations

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing/fstest"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/marketplace"
)

// InstalledFile records, in an integration's directory, where the integration came from.
const InstalledFile = "installed.json"

// Installation is InstalledFile's content.
type Installation struct {
	// Source is connector.SourceMarketplace or connector.SourceDev.
	Source string `json:"source"`
	// From is where the integration was installed from: the index, a bundle file, or a folder.
	From      string    `json:"from"`
	Version   string    `json:"version,omitempty"`
	Installed time.Time `json:"installed"`
	// Chosen says the version was asked for by its number, so it stays until another is chosen.
	Chosen bool `json:"chosen,omitempty"`
	// Digest is the hex SHA-256 the node declares for the connector.
	Digest string `json:"digest"`
	// Release and Signature are a marketplace integration's signed release document.
	Release   json.RawMessage        `json:"release,omitempty"`
	Signature *marketplace.Signature `json:"signature,omitempty"`
}

// Installed is an integration that loaded.
type Installed struct {
	Connector connector.Connector
	Key       string
	Version   string
	// Source is connector.SourceMarketplace or connector.SourceDev.
	Source string
	// Release is a marketplace integration's verified release document.
	Release *marketplace.Release
	Info    Installation
}

// LoadError is an integration that did not load.
type LoadError struct {
	Key string
	Err error
}

func (e *LoadError) Error() string { return e.Err.Error() }
func (e *LoadError) Unwrap() error { return e.Err }

// Dir is where integrations are installed, in the state directory.
func Dir(state string) string { return filepath.Join(state, "integrations") }

// Load loads the integrations installed under dir, sorted by key, checking each marketplace one
// against its signed release with keys. One that does not load is left out, with a *LoadError.
func Load(dir string, keys map[string]ed25519.PublicKey) ([]Installed, []error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, []error{err}
	}
	var out []Installed
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		in, err := loadOne(filepath.Join(dir, e.Name()), e.Name(), keys)
		if err != nil {
			errs = append(errs, &LoadError{Key: e.Name(), Err: err})
			continue
		}
		out = append(out, in)
	}
	return out, errs
}

func loadOne(dir, key string, keys map[string]ed25519.PublicKey) (Installed, error) {
	info, err := readInstallation(dir)
	if err != nil {
		// A module put there by hand, or installed before installed.json was written: not
		// verified, like one installed from a folder.
		info = Installation{Source: connector.SourceDev}
	}
	files, err := readTree(dir)
	if err != nil {
		return Installed{}, fmt.Errorf("the integration in %s: %w", dir, err)
	}
	if info.Source != connector.SourceMarketplace {
		m, err := contract.Load(files, ".")
		if err == nil && m.TheKind() == contract.KindBuiltin {
			err = errors.New("a builtin module describes a connector compiled into incentru, and cannot be installed")
		}
		if err == nil && m.Key != key {
			err = fmt.Errorf("the module's key is %q", m.Key)
		}
		var c connector.Connector
		if err == nil {
			c, err = connector.FromModule(m)
		}
		if err != nil {
			return Installed{}, fmt.Errorf("the integration in %s: %w", dir, err)
		}
		return Installed{Connector: c, Key: m.Key, Version: m.Version, Source: connector.SourceDev, Info: info}, nil
	}
	r, c, err := verifyInstalled(info, files, key, keys)
	if err != nil {
		return Installed{}, fmt.Errorf("the integration in %s does not match its signed release: %w; install it again or remove it", dir, err)
	}
	return Installed{Connector: c, Key: r.Key, Version: r.Version, Source: connector.SourceMarketplace, Release: r, Info: info}, nil
}

// verifyInstalled checks a marketplace integration's files against its signed release.
func verifyInstalled(info Installation, files fstest.MapFS, key string, keys map[string]ed25519.PublicKey) (*marketplace.Release, connector.Connector, error) {
	if info.Signature == nil || len(info.Release) == 0 {
		return nil, nil, errors.New("it has no signed release")
	}
	sig, _ := json.Marshal(info.Signature)
	r, err := marketplace.VerifyRelease(info.Release, sig, keys)
	if err != nil {
		return nil, nil, err
	}
	if r.Key != key {
		return nil, nil, fmt.Errorf("the release is of %s", r.Key)
	}
	for p, f := range files {
		i := slices.IndexFunc(r.Files, func(rf marketplace.File) bool { return rf.Path == p })
		if i < 0 {
			return nil, nil, fmt.Errorf("%s is not one of its files", p)
		}
		if int64(len(f.Data)) != r.Files[i].Size || sum(f.Data) != r.Files[i].SHA256 {
			return nil, nil, fmt.Errorf("%s has changed", p)
		}
	}
	for _, rf := range r.Files {
		if files[rf.Path] == nil {
			return nil, nil, fmt.Errorf("%s is missing", rf.Path)
		}
	}
	c, err := CheckModule(files, r)
	return r, c, err
}

// CheckModule loads the module in fsys, whose files are those r lists, and checks it is the
// module r describes.
func CheckModule(fsys fs.FS, r *marketplace.Release) (connector.Connector, error) {
	m, err := contract.Load(fsys, ".")
	if err != nil {
		return nil, err
	}
	switch {
	case m.Key != r.Key || m.Version != r.Version:
		return nil, fmt.Errorf("the module is %s %s, the release %s %s", m.Key, m.Version, r.Key, r.Version)
	case m.TheKind() != r.Kind:
		return nil, fmt.Errorf("the module is of kind %s, the release of kind %s", m.TheKind(), r.Kind)
	}
	c, err := connector.FromModule(m)
	if err != nil {
		return nil, err
	}
	if d := Digest(c); d != r.Digest {
		return nil, fmt.Errorf("the module's digest is %s, the release's %s", d, r.Digest)
	}
	return c, nil
}

// Digest is the hex digest a node declares for connector c.
func Digest(c connector.Connector) string {
	return hex.EncodeToString(connector.NewRegistry(c).Declared()[0].GetDigest())
}

var errTooManyFiles = fmt.Errorf("an integration holds at most %d files", marketplace.MaxFiles)

// readTree reads every file under dir except InstalledFile. It refuses anything that is not a
// regular file or a directory, such as a link.
func readTree(dir string) (fstest.MapFS, error) {
	out := fstest.MapFS{}
	var total int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is not a regular file", rel)
		case rel == InstalledFile:
			return nil
		}
		if len(out) >= marketplace.MaxFiles {
			return errTooManyFiles
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if total += int64(len(b)); total > marketplace.MaxBundle {
			return errors.New("it is too large")
		}
		out[rel] = &fstest.MapFile{Data: b, Mode: 0o600}
		return nil
	})
	return out, err
}

func readInstallation(dir string) (Installation, error) {
	var in Installation
	raw, err := os.ReadFile(filepath.Join(dir, InstalledFile))
	if err == nil {
		err = json.Unmarshal(raw, &in)
	}
	return in, err
}

// Read returns the installation record of the integration key installed under dir, and whether
// one is installed there.
func Read(dir, key string) (Installation, bool) {
	if !ValidKey(key) {
		return Installation{}, false
	}
	d := filepath.Join(dir, key)
	if _, err := os.Stat(filepath.Join(d, contract.File)); err != nil {
		return Installation{}, false
	}
	in, err := readInstallation(d)
	if err != nil {
		in = Installation{Source: connector.SourceDev}
	}
	return in, true
}

// write installs files from fsys as the integration key under dir, with its installation
// record, replacing what was installed under that key.
func write(dir, key string, fsys fs.FS, files []string, in Installation) error {
	if !ValidKey(key) {
		return fmt.Errorf("%q is not a connector key", key)
	}
	if len(files) > marketplace.MaxFiles {
		return errTooManyFiles
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, "."+key+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, f := range files {
		raw, err := fs.ReadFile(fsys, f)
		if err != nil {
			return err
		}
		dest := filepath.Join(tmp, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(dest, raw, 0o600); err != nil {
			return err
		}
	}
	raw, _ := json.MarshalIndent(in, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, InstalledFile), append(raw, '\n'), 0o600); err != nil {
		return err
	}
	dest := filepath.Join(dir, key)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

// setChosen records whether the version of key installed under dir was asked for by its number.
func setChosen(dir, key string, chosen bool) error {
	in, err := readInstallation(filepath.Join(dir, key))
	if err != nil || in.Chosen == chosen {
		return err
	}
	in.Chosen = chosen
	raw, _ := json.MarshalIndent(in, "", "  ")
	// Written beside the integration's directory: a file left in it would not match the release.
	tmp, err := os.CreateTemp(dir, "."+key+"-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(raw, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, key, InstalledFile))
}

// Remove removes the integration key installed under dir.
func Remove(dir, key string) error {
	if _, ok := Read(dir, key); !ok {
		return fmt.Errorf("no integration %s is installed", key)
	}
	return os.RemoveAll(filepath.Join(dir, key))
}

// ValidKey reports whether key can name an integration's directory.
func ValidKey(key string) bool {
	return key != "" && !strings.HasPrefix(key, ".") && !strings.ContainsAny(key, `/\:`) && key == filepath.Base(key)
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
