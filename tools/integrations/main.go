// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Command integrations tests, packs and signs the releases of an integrations repository: one
// directory per integration under integrations/<key>/, and the systems they are tested against
// under systems/<setup>/. Run it from the repository's root:
//
//	integrations keygen -keys F           makes a key: prints the seed, adds the public key to F
//	integrations matrix -all | -keys a,b | -changed REF
//	                                      prints which integrations to check and which live systems to start
//	integrations unreleased               lists the integrations whose version has no tag yet
//	integrations lint -base REF [key...]  checks the version, changelog and files of changed integrations
//	integrations readme [-check] DIR      writes (or checks) the generated part of DIR/README.md
//	integrations build DIR -out F         builds a WebAssembly module from its source in a container
//	integrations report -key K -results D prints the compatibility of K from its test results
//	integrations pack -dir D -compat F -repo URL -commit C [-wasm F] -out O
//	                                      checks a module and writes its bundle and release document
//	integrations sign FILE...             signs release documents and indexes
//	integrations verify -release F [-sig F] [-bundle F] | -index F [-sig F]
//	integrations index -releases D [-previous F] [-withdrawn F] [-modules D] -out O
//	                                      writes the index of every release
//	integrations site -out DIR [-index URL] [-keys F] [-base URL] [-public VERSION] [-table F]
//	                                      writes the marketplace web site from the signed index, for
//	                                      the newest public incentru or for VERSION
//	integrations vendor -lock F -modules D [-set key[@version],...] [-latest] [-index URL] [-keys F]
//	                                      copies integrations from signed releases into D and pins them in F
//
// sign reads the base64 Ed25519 seed from INCENTRU_MARKETPLACE_SIGNING_KEY. It writes a
// signature only once it verifies with the keys this build trusts.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/releases"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/tools/integrations/site"
)

func main() {
	err := run(os.Args[1:], os.Stdout, os.Getenv)
	var ex exitError
	if errors.As(err, &ex) {
		fmt.Fprintln(os.Stderr, "integrations:", err)
		os.Exit(int(ex))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "integrations:", err)
		os.Exit(1)
	}
}

// exitError ends the command with an exit code and no other message.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit %d", int(e)) }

const usage = "usage: integrations keygen | matrix | unreleased | lint | readme | build | report | pack | sign | verify | index | site | vendor"

func run(args []string, stdout io.Writer, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "keygen":
		keys := f.String("keys", "", "the marketplace_keys.json to add the public key to")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return keygen(stdout, *keys)
	case "matrix":
		all := f.Bool("all", false, "every integration")
		keys := f.String("keys", "", "these integrations, comma-separated")
		changed := f.String("changed", "", "the integrations changed since this git ref")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return matrix(stdout, *all, *keys, *changed)
	case "unreleased":
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		keys, err := unreleased()
		if err != nil {
			return err
		}
		for _, k := range keys {
			fmt.Fprintln(stdout, k)
		}
		return nil
	case "lint":
		base := f.String("base", "", "the git ref to compare with")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return lint(stdout, *base, f.Args())
	case "readme":
		check := f.Bool("check", false, "fail when README.md is not up to date, instead of writing it")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return errors.New("readme needs one integration directory")
		}
		return readme(stdout, f.Arg(0), *check)
	case "build":
		out := f.String("out", "", "where to write connector.wasm")
		if err := f.Parse(reorder(args[1:])); err != nil {
			return err
		}
		if f.NArg() != 1 || *out == "" {
			return errors.New("build needs one module directory and -out")
		}
		return build(stdout, f.Arg(0), *out, getenv)
	case "report":
		key := f.String("key", "", "the integration")
		results := f.String("results", "", "the directory of test results")
		out := f.String("out", "", "where to write the compatibility (default: standard output)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return report(stdout, *key, *results, *out)
	case "pack":
		var p packArgs
		f.StringVar(&p.dir, "dir", "", "the integration's directory")
		f.StringVar(&p.compat, "compat", "", "the compatibility report writes")
		f.StringVar(&p.repo, "repo", "", "the repository's address")
		f.StringVar(&p.commit, "commit", "", "the commit the release is built from")
		f.StringVar(&p.wasm, "wasm", "", "a wasm module's built connector.wasm")
		f.StringVar(&p.out, "out", "", "the directory to write into")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return pack(stdout, p)
	case "sign":
		keysFile := f.String("keys", "", "a marketplace_keys.json to check the signature against (default: the keys this build trusts)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		keys, err := loadKeys(*keysFile)
		if err != nil {
			return err
		}
		key, err := seedKey(getenv("INCENTRU_MARKETPLACE_SIGNING_KEY"))
		if err != nil {
			return err
		}
		for _, name := range f.Args() {
			if err := sign(stdout, name, key, keys); err != nil {
				return err
			}
		}
		return nil
	case "verify":
		release := f.String("release", "", "a release document")
		index := f.String("index", "", "an index")
		sig := f.String("sig", "", "its signature (default: the document's name with .sig added)")
		bundle := f.String("bundle", "", "the release's bundle")
		keysFile := f.String("keys", "", "a marketplace_keys.json to check against (default: the keys this build trusts)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		keys, err := loadKeys(*keysFile)
		if err != nil {
			return err
		}
		return verify(stdout, *release, *index, *sig, *bundle, keys)
	case "index":
		var a indexArgs
		f.StringVar(&a.releases, "releases", "", "the directory of new release documents and their signatures")
		f.StringVar(&a.previous, "previous", "", "the index published before, with its .sig next to it")
		f.StringVar(&a.withdrawn, "withdrawn", "", "the withdrawn.json list")
		f.StringVar(&a.modules, "modules", "", "the directory of the modules' sources, one directory per key: gives an entry the logo and translated descriptions of its newest release, when the folder holds that version")
		f.StringVar(&a.out, "out", "", "the directory to write index.json into")
		keysFile := f.String("keys", "", "a marketplace_keys.json to check the releases against (default: the keys this build trusts)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		keys, err := loadKeys(*keysFile)
		if err != nil {
			return err
		}
		a.keys = keys
		return writeIndex(stdout, a)
	case "site":
		out := f.String("out", "", "the directory to write the site to")
		index := f.String("index", integrations.URL(getenv), "the address of the marketplace index")
		keysFile := f.String("keys", "", "a marketplace_keys.json to check against (default: the keys this build trusts)")
		base := f.String("base", "https://marketplace.incentru.com", "the address the site is served at")
		public := f.String("public", "", "the incentru people can get (default: the newest public release)")
		table := f.String("table", "", "a releases.json that says what each incentru runs (default: the one of the public release)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if *out == "" {
			return errors.New("site needs -out")
		}
		keys, err := loadKeys(*keysFile)
		if err != nil {
			return err
		}
		client := &http.Client{Timeout: 2 * time.Minute}
		version, runs, err := githubPublic(client).read(context.Background(), *public, *table)
		if err != nil {
			return err
		}
		return writeSite(stdout, *out, *base, &integrations.Source{HTTP: client, URL: *index, Keys: keys}, version, runs)
	case "vendor":
		a := vendorArgs{set: setFlag{}}
		f.StringVar(&a.lock, "lock", "", "the lock file pinning each vendored integration to a signed release")
		f.StringVar(&a.modules, "modules", "", "the directory of bundled modules, one directory per key")
		f.Var(a.set, "set", "key or key@version to add or move (repeat or separate with commas); no version means the newest")
		f.BoolVar(&a.latest, "latest", false, "move every locked integration to its newest release")
		index := f.String("index", integrations.URL(getenv), "the address of the marketplace index")
		keysFile := f.String("keys", "", "a marketplace_keys.json to check against (default: the keys this build trusts)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		keys, err := loadKeys(*keysFile)
		if err != nil {
			return err
		}
		a.source = &integrations.Source{HTTP: &http.Client{Timeout: 2 * time.Minute}, URL: *index, Keys: keys}
		return vendor(context.Background(), stdout, a)
	}
	return fmt.Errorf("unknown command %q\n%s", args[0], usage)
}

// reorder moves flags before the positional arguments, so `build DIR -out F` parses.
func reorder(args []string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flags = append(flags, args[i])
			if !strings.Contains(args[i], "=") && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		rest = append(rest, args[i])
	}
	return append(flags, rest...)
}

// keygen adds a new public key to the keys file and prints only the seed, so it can be piped
// straight into a secret store without being shown or saved.
func keygen(stdout io.Writer, keysFile string) error {
	if keysFile == "" {
		return errors.New("keygen needs -keys, the marketplace_keys.json to add the public key to")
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
		return nil, errors.New("INCENTRU_MARKETPLACE_SIGNING_KEY is not a base64 Ed25519 seed")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func loadKeys(file string) (map[string]ed25519.PublicKey, error) {
	if file == "" {
		return marketplace.TrustedKeys, nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	keys, err := update.ParseKeys(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return keys, nil
}

// sign signs a release document or an index, by its schema, and writes <name>.sig once the
// signature verifies with keys.
func sign(stdout io.Writer, name string, key ed25519.PrivateKey, keys map[string]ed25519.PublicKey) error {
	doc, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var head struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(doc, &head); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if head.Schema != marketplace.ReleaseSchema && head.Schema != marketplace.IndexSchema {
		return fmt.Errorf("%s: the schema %q is neither a release nor an index", name, head.Schema)
	}
	sig, err := marketplace.Sign(key, head.Schema, doc)
	if err != nil {
		return err
	}
	if head.Schema == marketplace.ReleaseSchema {
		_, err = marketplace.VerifyRelease(doc, sig, keys)
	} else {
		_, err = marketplace.VerifyIndex(doc, sig, keys)
	}
	if err != nil {
		return fmt.Errorf("%s: the new signature does not verify with the trusted keys: %w", name, err)
	}
	if err := os.WriteFile(name+".sig", sig, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "signed %s\n", name)
	return nil
}

func verify(stdout io.Writer, release, index, sig, bundle string, keys map[string]ed25519.PublicKey) error {
	name := release
	if (release == "") == (index == "") {
		return errors.New("verify needs -release or -index")
	}
	if index != "" {
		name = index
	}
	if sig == "" {
		sig = name + ".sig"
	}
	doc, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	s, err := os.ReadFile(sig)
	if err != nil {
		return err
	}
	if index != "" {
		ix, err := marketplace.VerifyIndex(doc, s, keys)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "index %d verified: %d integrations\n", ix.Serial, len(ix.Integrations))
		return nil
	}
	r, err := marketplace.VerifyRelease(doc, s, keys)
	if err != nil {
		return err
	}
	if bundle != "" {
		b, err := os.ReadFile(bundle)
		if err != nil {
			return err
		}
		if _, err := marketplace.OpenBundle(b, r); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "%s %s verified: %d files, built from %s\n", r.Key, r.Version, len(r.Files), r.Source.Commit)
	return nil
}

// writeSite builds the marketplace site from the index src reads, into out. public is the newest
// public incentru, and runs says what it and the releases before it run.
func writeSite(stdout io.Writer, out, base string, src *integrations.Source, public string, runs releases.Table) error {
	d, err := site.Load(context.Background(), src, public, runs)
	if err != nil {
		return err
	}
	pages, err := site.Write(d, out, base)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "site: %d integrations, %d pages, for incentru %s\n", len(d.Integrations), pages, public)
	return nil
}
