// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Command release makes and checks the signed node releases nodes update themselves to, and
// writes the files that list a release in winget and in the MCP registry.
//
//	release keygen -keys F                      makes a key: prints the seed, adds the public key to F
//	release sign -dir D -version V [-commit C] [-desktop]  signs every incentru_<os>_<arch> file in D
//	release verify -dir D [-desktop]                       checks D with the keys this build trusts
//	release listings -version V -checksums F -date YYYY-MM-DD -out D   writes the listings of V into D
//
// sign reads the base64 Ed25519 seed from INCENTRU_RELEASE_SIGNING_KEY and writes
// manifest.json and manifest.sig into D. With -desktop it signs the incentru-tray_<os>_<arch>
// files instead and writes desktop-manifest.json and desktop-manifest.sig; verify -desktop
// checks those.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/update"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New("usage: release keygen | sign -dir D -version V [-commit C] [-desktop] | verify -dir D [-keys F] [-desktop] | listings -version V -checksums F -date YYYY-MM-DD -out D")
	}
	switch args[0] {
	case "keygen":
		f := flag.NewFlagSet("keygen", flag.ContinueOnError)
		keys := f.String("keys", "", "the release_keys.json to add the public key to")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return keygen(stdout, *keys)
	case "sign":
		f := flag.NewFlagSet("sign", flag.ContinueOnError)
		dir := f.String("dir", "", "the directory of builds")
		v := f.String("version", "", "the release's version")
		commit := f.String("commit", "", "the commit it was built from")
		desktop := f.Bool("desktop", false, "sign the desktop app's incentru-tray builds")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		key, err := seedKey(getenv("INCENTRU_RELEASE_SIGNING_KEY"))
		if err != nil {
			return err
		}
		return sign(*dir, *v, *commit, key, time.Now(), *desktop)
	case "verify":
		f := flag.NewFlagSet("verify", flag.ContinueOnError)
		dir := f.String("dir", "", "the release directory")
		keysFile := f.String("keys", "", "a release_keys.json to check against (default: the keys this build trusts)")
		desktop := f.Bool("desktop", false, "check the desktop app's manifest")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		keys := update.TrustedKeys
		if *keysFile != "" {
			b, err := os.ReadFile(*keysFile)
			if err != nil {
				return err
			}
			if keys, err = update.ParseKeys(b); err != nil {
				return fmt.Errorf("%s: %w", *keysFile, err)
			}
		}
		m, err := verify(*dir, keys, *desktop)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "release %s verified: %d builds\n", m.Version, len(m.Files))
		return nil
	case "listings":
		f := flag.NewFlagSet("listings", flag.ContinueOnError)
		v := f.String("version", "", "the release's version")
		checksums := f.String("checksums", "", "the release's checksums.txt")
		date := f.String("date", "", "the day of the release, YYYY-MM-DD")
		out := f.String("out", "", "the directory to write to")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return writeListings(*v, *checksums, *date, *out)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// keygen adds a new public key to the keys file and prints only the seed, so it can be piped
// straight into `gh secret set` without being shown or saved.
func keygen(stdout io.Writer, keysFile string) error {
	if keysFile == "" {
		return errors.New("keygen needs -keys, the release_keys.json to add the public key to")
	}
	var list []update.PublicKey
	if b, err := os.ReadFile(keysFile); err == nil {
		if err := json.Unmarshal(b, &list); err != nil {
			return fmt.Errorf("%s: %w", keysFile, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	list = append(list, update.PublicKey{KeyID: update.KeyID(pub), Public: base64.StdEncoding.EncodeToString(pub)})
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(keysFile, append(b, '\n'), 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprint(stdout, base64.StdEncoding.EncodeToString(priv.Seed()))
	return err
}

func seedKey(b64 string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("INCENTRU_RELEASE_SIGNING_KEY is not a base64 Ed25519 seed")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

var (
	buildName = regexp.MustCompile(`^incentru_([a-z0-9]+)_([a-z0-9]+)(\.exe)?$`)
	trayName  = regexp.MustCompile(`^incentru-tray_([a-z0-9]+)_([a-z0-9]+)(\.exe)?$`)
)

func sign(dir, v, commit string, key ed25519.PrivateKey, now time.Time, desktop bool) error {
	if dir == "" || !update.Valid(v) {
		return errors.New("sign needs -dir and a semantic -version")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	schema, names, pattern := update.Schema, buildName, "incentru_<os>_<arch>"
	manifestFile, sigFile, signer := update.ManifestFile, update.SignatureFile, update.Sign
	if desktop {
		schema, names, pattern = update.DesktopSchema, trayName, "incentru-tray_<os>_<arch>"
		manifestFile, sigFile, signer = update.DesktopManifestFile, update.DesktopSignatureFile, update.SignDesktop
	}
	m := update.Manifest{Schema: schema, Version: strings.TrimPrefix(v, "v"), Commit: commit,
		BuiltAt: now.UTC().Format(time.RFC3339)}
	for _, e := range entries {
		g := names.FindStringSubmatch(e.Name())
		if g == nil || !e.Type().IsRegular() {
			continue
		}
		sum, size, err := hashFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		m.Files = append(m.Files, update.File{OS: g[1], Arch: g[2], Name: e.Name(), SHA256: sum, Size: size})
	}
	if len(m.Files) == 0 {
		return fmt.Errorf("%s has no %s builds", dir, pattern)
	}
	sort.Slice(m.Files, func(i, j int) bool { return m.Files[i].Name < m.Files[j].Name })
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	sig, err := signer(key, manifest)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, manifestFile), manifest, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, sigFile), sig, 0o644)
}

func verify(dir string, keys map[string]ed25519.PublicKey, desktop bool) (*update.Manifest, error) {
	manifestFile, sigFile, verifier := update.ManifestFile, update.SignatureFile, update.Verify
	if desktop {
		manifestFile, sigFile, verifier = update.DesktopManifestFile, update.DesktopSignatureFile, update.VerifyDesktop
	}
	manifest, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(filepath.Join(dir, sigFile))
	if err != nil {
		return nil, err
	}
	m, err := verifier(manifest, sig, keys)
	if err != nil {
		return nil, err
	}
	for _, f := range m.Files {
		sum, size, err := hashFile(filepath.Join(dir, f.Name))
		if err != nil {
			return nil, err
		}
		if sum != f.SHA256 || size != f.Size {
			return nil, fmt.Errorf("%s does not match the manifest", f.Name)
		}
	}
	return m, nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}
