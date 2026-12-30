// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/marketplace"
)

// URLEnv names the environment variable that points incentru at another copy of the
// marketplace index, such as a mirror. Its signature is at the same address plus ".sig". The
// keys that must have signed it stay the ones this build carries.
const URLEnv = "INCENTRU_INTEGRATIONS_URL"

const (
	maxIndex = 16 << 20
	maxSig   = 4 << 10
)

// URL is the address of the marketplace index.
func URL(getenv func(string) string) string {
	if u := getenv(URLEnv); u != "" {
		return u
	}
	return marketplace.IndexURL
}

// Source reads the marketplace: its index, and the bundles the index points at.
type Source struct {
	HTTP *http.Client
	URL  string
	// CacheDir keeps the last verified index, for offline use and to refuse an older one.
	CacheDir string
	Keys     map[string]ed25519.PublicKey
}

// IndexState says which index Index returned.
type IndexState struct {
	// Cached is true when the index is the copy kept on this machine rather than one just
	// fetched.
	Cached bool
	// Problem says why the marketplace's index was not used, when it was not.
	Problem string
	// Unreachable is true when the marketplace did not answer, so its releases can't be fetched
	// either.
	Unreachable bool
}

// CacheDir is where the marketplace index is kept, in the state directory.
func CacheDir(state string) string { return filepath.Join(state, "marketplace") }

// Cached returns the index kept on this machine, verified again, without the network. It
// returns nil and no error when there is none.
func (s *Source) Cached() (*marketplace.Index, error) {
	doc, err := os.ReadFile(filepath.Join(s.CacheDir, "index.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(filepath.Join(s.CacheDir, "index.json.sig"))
	if err != nil {
		return nil, err
	}
	ix, err := marketplace.VerifyIndex(doc, sig, s.Keys)
	if err != nil {
		return nil, fmt.Errorf("the marketplace index kept on this machine: %w", err)
	}
	return ix, nil
}

// KeptAt is when the index kept on this machine was fetched, or the zero time when there is none.
func (s *Source) KeptAt() time.Time {
	fi, err := os.Stat(filepath.Join(s.CacheDir, "index.json"))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// Index fetches the marketplace index and verifies it. When it cannot be fetched or verified,
// or is older than the one kept on this machine, it returns the kept one, and says why in the
// state; with no kept one, it returns the error. A fetched index that verifies and is not older
// replaces the kept one.
func (s *Source) Index(ctx context.Context) (*marketplace.Index, IndexState, error) {
	cached, cacheErr := s.Cached()
	ix, doc, sig, err := s.fetchIndex(ctx)
	if err == nil && cached != nil && ix.Serial < cached.Serial {
		err = fmt.Errorf("the marketplace served an older index (serial %d) than this machine has seen (serial %d)",
			ix.Serial, cached.Serial)
	}
	if err != nil {
		if cached != nil {
			return cached, IndexState{Cached: true, Problem: err.Error(), Unreachable: errors.Is(err, ErrUnreachable)}, nil
		}
		if cacheErr != nil {
			err = fmt.Errorf("%w; %v", err, cacheErr)
		}
		return nil, IndexState{}, err
	}
	if err := s.keep(doc, sig); err != nil {
		return ix, IndexState{Problem: "the index could not be kept on this machine: " + err.Error()}, nil
	}
	return ix, IndexState{}, nil
}

func (s *Source) fetchIndex(ctx context.Context) (*marketplace.Index, []byte, []byte, error) {
	doc, err := s.get(ctx, s.URL, maxIndex)
	if err != nil {
		return nil, nil, nil, err
	}
	sig, err := s.get(ctx, s.URL+".sig", maxSig)
	if err != nil {
		return nil, nil, nil, err
	}
	ix, err := marketplace.VerifyIndex(doc, sig, s.Keys)
	if err != nil {
		return nil, nil, nil, mark(ErrNotVerified, fmt.Errorf("the marketplace index from %s: %w", s.URL, err))
	}
	return ix, doc, sig, nil
}

func (s *Source) keep(doc, sig []byte) error {
	if s.CacheDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.CacheDir, 0o700); err != nil {
		return err
	}
	// The signature goes first: a kept index without its matching signature fails to verify
	// and is ignored, never trusted.
	for _, f := range []struct {
		name string
		b    []byte
	}{{"index.json.sig", sig}, {"index.json", doc}} {
		tmp, err := os.CreateTemp(s.CacheDir, ".index-")
		if err != nil {
			return err
		}
		_, werr := tmp.Write(f.b)
		cerr := tmp.Close()
		if werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), filepath.Join(s.CacheDir, f.name))
		}
		if werr != nil {
			os.Remove(tmp.Name())
			return werr
		}
	}
	return nil
}

// Bundle downloads the bundle of release r, which the index lists as ir, and checks it against
// r. It returns the module's files.
func (s *Source) Bundle(ctx context.Context, ir *marketplace.IndexRelease, r *marketplace.Release) (fs.FS, error) {
	base, err := url.Parse(s.URL)
	if err != nil {
		return nil, err
	}
	ref, err := url.Parse(ir.URL)
	if err != nil {
		return nil, fmt.Errorf("the bundle address %q: %w", ir.URL, err)
	}
	u := base.ResolveReference(ref)
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, fmt.Errorf("the bundle address %q is not a web address", ir.URL)
	}
	b, err := s.get(ctx, u.String(), r.Bundle.Size)
	if err != nil {
		return nil, err
	}
	fsys, err := marketplace.OpenBundle(b, r)
	if err != nil {
		return nil, mark(ErrNotVerified, fmt.Errorf("the bundle of %s %s from %s: %w", r.Key, r.Version, u, err))
	}
	return fsys, nil
}

// get fetches u, refusing a body larger than limit.
func (s *Source) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	hc := s.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, mark(ErrUnreachable, fmt.Errorf("the marketplace cannot be reached: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, mark(ErrUnreachable, fmt.Errorf("%s answered %s", u, resp.Status))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, mark(ErrUnreachable, fmt.Errorf("reading %s: %w", u, err))
	}
	if int64(len(b)) > limit {
		return nil, mark(ErrNotVerified, fmt.Errorf("%s is larger than %d bytes", u, limit))
	}
	return b, nil
}
