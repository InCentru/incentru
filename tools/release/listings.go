// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/update"
)

//go:embed listings
var listingFiles embed.FS

// Names under which the listings know incentru. The image carries registryName in its label
// io.modelcontextprotocol.server.name (.goreleaser.yaml), which the MCP registry compares.
const (
	wingetID     = "InCentru.InCentru"
	registryName = "io.github.InCentru/incentru"
	// registryDescription may have 100 characters at most.
	registryDescription = "Lets AI tools work on your systems without the model seeing their data or credentials."
)

// listing is what the templates in listings/ are filled with.
type listing struct {
	Version, Date, SHA256AMD64, SHA256ARM64 string
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// writeListings writes the files that list release v in winget and in the MCP registry into out:
// winget/manifests/i/InCentru/InCentru/<version>/ as the winget-pkgs repository lays it out, and
// server.json. The hashes of the Windows setups come from the release's checksums.txt.
func writeListings(v, checksums, date, out string) error {
	v = strings.TrimPrefix(v, "v")
	if out == "" || !update.Valid(v) {
		return errors.New("listings needs -out and a semantic -version")
	}
	if strings.ContainsAny(v, "-+") {
		return fmt.Errorf("%s is a pre-release, which is not listed", v)
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return errors.New("listings needs -date, the day of the release as YYYY-MM-DD")
	}
	sums, err := readChecksums(checksums)
	if err != nil {
		return err
	}
	l := listing{Version: v, Date: date}
	for name, sum := range map[string]*string{
		"incentru_setup_windows_amd64.exe": &l.SHA256AMD64,
		"incentru_setup_windows_arm64.exe": &l.SHA256ARM64,
	} {
		if *sum = strings.ToUpper(sums[name]); *sum == "" {
			return fmt.Errorf("%s does not list %s", checksums, name)
		}
	}

	server, err := registryEntry(v)
	if err != nil {
		return err
	}
	files := map[string][]byte{"server.json": server}
	dir := filepath.Join("winget", "manifests", "i", "InCentru", "InCentru", v)
	for _, part := range []string{"", ".installer", ".locale.en-US"} {
		name := wingetID + part + ".yaml"
		t, err := template.ParseFS(listingFiles, "listings/"+name)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err := t.Option("missingkey=error").Execute(&b, l); err != nil {
			return err
		}
		files[filepath.Join(dir, name)] = b.Bytes()
	}
	for name, b := range files {
		path := filepath.Join(out, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// registryEntry is server.json, the MCP registry's entry: the container image, run by the AI tool
// on stdin and stdout, with incentru's state in a volume of its own.
func registryEntry(v string) ([]byte, error) {
	if n := utf8.RuneCountInString(registryDescription); n > 100 {
		return nil, fmt.Errorf("the registry's description has %d characters; it takes 100", n)
	}
	type object = map[string]any
	b, err := json.MarshalIndent(object{
		"$schema":     "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
		"name":        registryName,
		"title":       "incentru",
		"description": registryDescription,
		"version":     v,
		"websiteUrl":  "https://incentru.com",
		"repository":  object{"url": "https://github.com/InCentru/incentru", "source": "github"},
		"packages": []object{{
			"registryType": "oci",
			"identifier":   "ghcr.io/incentru/incentru:" + v,
			"runtimeHint":  "docker",
			"runtimeArguments": []object{{
				"type": "named", "name": "--volume", "value": "incentru:/var/lib/incentru",
				"description": "Keeps your connections and settings in a volume named incentru",
			}},
			"packageArguments": []object{{"type": "positional", "value": "mcp"}},
			"transport":        object{"type": "stdio"},
		}},
	}, "", "  ")
	return append(b, '\n'), err
}

// readChecksums reads a file of `<sha256>  <name>` lines, as sha256sum writes it.
func readChecksums(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sums := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		sum, name, ok := strings.Cut(s.Text(), " ")
		if !ok || !sha256Hex.MatchString(sum) {
			return nil, fmt.Errorf("%s: %q is not a checksum", path, s.Text())
		}
		sums[strings.TrimLeft(name, " *")] = sum
	}
	return sums, s.Err()
}
