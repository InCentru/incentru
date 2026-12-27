// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/InCentru/incentru/internal/releases"
	"github.com/InCentru/incentru/internal/update"
)

// maxPublicFile is the most read of a release's manifest and of the table of releases.
const maxPublicFile = 1 << 20

var errNotFound = errors.New("not found")

// publicSource is where the newest public incentru, and what each release runs, are read from.
type publicSource struct {
	client *http.Client
	// latest is the address of the newest public release's files.
	latest string
	// source is the address of the source's files, followed by a tag and a path.
	source string
	keys   map[string]ed25519.PublicKey
}

func githubPublic(client *http.Client) publicSource {
	return publicSource{client: client, latest: "https://github.com/InCentru/incentru/releases/latest/download",
		source: "https://raw.githubusercontent.com/InCentru/incentru", keys: update.TrustedKeys}
}

// read returns the newest public version of incentru and the releases up to it. version and
// tableFile, when given, take the place of what is published.
func (p publicSource) read(ctx context.Context, version, tableFile string) (string, releases.Table, error) {
	if version == "" {
		v, err := p.version(ctx)
		if err != nil {
			return "", nil, fmt.Errorf("the newest public incentru: %w", err)
		}
		version = v
	}
	if !update.Valid(version) {
		return "", nil, fmt.Errorf("%q is not a version of incentru", version)
	}
	var table releases.Table
	var err error
	if tableFile != "" {
		var b []byte
		if b, err = os.ReadFile(tableFile); err == nil {
			table, err = releases.Parse(b)
		}
	} else {
		table, err = p.table(ctx, version)
	}
	if err != nil {
		return "", nil, err
	}
	public, err := table.Public(version)
	if err != nil {
		return "", nil, err
	}
	return public[0].Version, public, nil
}

// version is the version in the newest public release's signed manifest, which is also what
// incentru reads to look for an update.
func (p publicSource) version(ctx context.Context) (string, error) {
	manifest, err := p.get(ctx, p.latest+"/"+update.ManifestFile)
	if err != nil {
		return "", err
	}
	sig, err := p.get(ctx, p.latest+"/"+update.SignatureFile)
	if err != nil {
		return "", err
	}
	m, err := update.Verify(manifest, sig, p.keys)
	if err != nil {
		return "", err
	}
	return m.Version, nil
}

// table is the table of releases at the tag of version, which can be newer than this program,
// or the one this program was built with when that release has none.
func (p publicSource) table(ctx context.Context, version string) (releases.Table, error) {
	tag := "v" + strings.TrimPrefix(version, "v")
	b, err := p.get(ctx, p.source+"/"+tag+"/internal/releases/releases.json")
	if errors.Is(err, errNotFound) {
		return releases.Built(), nil
	}
	if err != nil {
		return nil, err
	}
	return releases.Parse(b)
}

func (p publicSource) get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: %w", u, errNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", u, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPublicFile+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", u, err)
	}
	if len(b) > maxPublicFile {
		return nil, fmt.Errorf("%s is larger than %d bytes", u, maxPublicFile)
	}
	return b, nil
}
