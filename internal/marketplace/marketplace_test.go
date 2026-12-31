// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package marketplace

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/internal/update"
)

func module(t *testing.T) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{"connector.json", "logo.svg"} {
		b, err := os.ReadFile("../connector/testdata/modules/example_helpdesk/" + name)
		if err != nil {
			t.Fatal(err)
		}
		fsys[name] = &fstest.MapFile{Data: b}
	}
	fsys["CHANGELOG.md"] = &fstest.MapFile{Data: []byte("## 1.0.0\n\nFirst release.\n")}
	fsys["tests/list.json"] = &fstest.MapFile{Data: []byte(`{"action": "list_tickets"}`)}
	fsys["tests/live/a.json"] = &fstest.MapFile{Data: []byte(`{"steps": []}`)}
	fsys["notes.txt"] = &fstest.MapFile{Data: []byte("not shipped")}
	return fsys
}

func keyPair(t *testing.T) (ed25519.PrivateKey, map[string]ed25519.PublicKey) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv, map[string]ed25519.PublicKey{update.KeyID(pub): pub}
}

func release(t *testing.T, bundle []byte, files []File) *Release {
	return &Release{Schema: ReleaseSchema, Key: "example_helpdesk", Version: "1.0.0", Name: "Example Helpdesk",
		Kind: "declarative", Contract: 1, Language: 1, Category: "helpdesk", Description: "Tickets.", Publisher: "Example Org",
		Source: Source{Repository: "https://github.com/example/integrations", Tag: "example_helpdesk/v1.0.0",
			Commit: strings.Repeat("a", 40)},
		Bundle: BundleRef{Name: "example_helpdesk-1.0.0.tar.gz", SHA256: sum(bundle), Size: int64(len(bundle))},
		Files:  files, Digest: strings.Repeat("b", 64),
		Compatibility: Compatibility{System: "Example Helpdesk", Results: []Result{
			{API: "v2", Mode: "fixtures", Result: "pass", Date: "2026-01-02", Incentru: "v0.3.0"}}},
		Released: "2026-01-02T03:04:05Z"}
}

func TestPackIsDeterministic(t *testing.T) {
	a, files, err := Pack(module(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Pack(module(t), nil)
	if err != nil || !bytes.Equal(a, b) {
		t.Fatal("packing twice gives different bytes", err)
	}
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	if got := strings.Join(paths, " "); got != "CHANGELOG.md connector.json logo.svg" {
		t.Fatalf("files %s", got)
	}
	if _, _, err := Pack(module(t), []byte("\x00asm")); err == nil {
		t.Fatal("a declarative module packed with code")
	}
}

func TestReleaseRoundTrip(t *testing.T) {
	priv, keys := keyPair(t)
	bundle, files, err := Pack(module(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := json.MarshalIndent(release(t, bundle, files), "", "  ")
	sig, err := Sign(priv, ReleaseSchema, doc)
	if err != nil {
		t.Fatal(err)
	}
	r, err := VerifyRelease(doc, sig, keys)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := OpenBundle(bundle, r)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := fs.ReadFile(dir, "connector.json"); err != nil || !bytes.Contains(b, []byte(`"example_helpdesk"`)) {
		t.Fatal(err)
	}

	t.Run("refuses", func(t *testing.T) {
		otherPriv, _ := keyPair(t)
		otherSig, _ := Sign(otherPriv, ReleaseSchema, doc)
		wrongSchema := bytes.Replace(doc, []byte(ReleaseSchema), []byte("incentru-integration-release/9"), 1)
		wrongSchemaSig, _ := Sign(priv, ReleaseSchema, wrongSchema)
		changed := bytes.Replace(doc, []byte(`"1.0.0"`), []byte(`"1.0.1"`), 1)
		for name, c := range map[string]struct{ doc, sig []byte }{
			"one changed byte":                      {changed, sig},
			"an unknown key":                        {doc, otherSig},
			"a wrong schema":                        {wrongSchema, wrongSchemaSig},
			"a schema the signature does not cover": {doc, func() []byte { s, _ := Sign(priv, IndexSchema, doc); return s }()},
		} {
			if _, err := VerifyRelease(c.doc, c.sig, keys); err == nil {
				t.Errorf("%s: verified", name)
			}
		}
		other := bytes.Clone(bundle)
		other[len(other)-9] ^= 1
		if _, err := OpenBundle(other, r); err == nil {
			t.Error("a changed bundle opened")
		}
		r2 := *r
		r2.Files = append([]File(nil), r.Files...)
		r2.Files[0].SHA256 = strings.Repeat("0", 64)
		if _, err := OpenBundle(bundle, &r2); err == nil || !strings.Contains(err.Error(), "is not the file") {
			t.Errorf("a file hash mismatch: %v", err)
		}
	})
}

// A release may list its fixtures, and lists at most MaxFiles files.
func TestReleaseWithFixtures(t *testing.T) {
	priv, keys := keyPair(t)
	verified := func(fixtures int) (fs.FS, error) {
		files := map[string][]byte{"connector.json": []byte("{}")}
		for i := range fixtures {
			files[fmt.Sprintf("tests/%d.json", i)] = []byte("{}")
		}
		bundle, list, err := pack(files)
		if err != nil {
			return nil, err
		}
		doc, _ := json.Marshal(release(t, bundle, list))
		sig, _ := Sign(priv, ReleaseSchema, doc)
		r, err := VerifyRelease(doc, sig, keys)
		if err != nil {
			return nil, err
		}
		return OpenBundle(bundle, r)
	}
	dir, err := verified(MaxFiles - 1)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := fs.Glob(dir, "tests/*.json"); len(got) != MaxFiles-1 {
		t.Fatalf("%d fixtures", len(got))
	}
	want := "at most 200 files"
	if _, err := verified(MaxFiles); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("pack over the limit: %v", err)
	}
	r := release(t, []byte("x"), make([]File, MaxFiles+1))
	if err := r.Check(); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("a document over the limit: %v", err)
	}
}

func TestIndexRoundTrip(t *testing.T) {
	priv, keys := keyPair(t)
	bundle, files, _ := Pack(module(t), nil)
	doc, _ := json.Marshal(release(t, bundle, files))
	rsig, _ := Sign(priv, ReleaseSchema, doc)
	var s Signature
	_ = json.Unmarshal(rsig, &s)
	ix := Index{Schema: IndexSchema, Serial: 3, Generated: "2026-01-02T03:04:05Z", Integrations: []IndexEntry{{
		Key: "example_helpdesk", Name: "Example Helpdesk", Latest: "1.0.0",
		Releases: []IndexRelease{{Version: "1.0.0", URL: "https://example.org/b.tar.gz", Release: doc, Signature: s}}}}}
	raw, _ := json.MarshalIndent(ix, "", "  ")
	sig, _ := Sign(priv, IndexSchema, raw)
	got, err := VerifyIndex(raw, sig, keys)
	if err != nil {
		t.Fatal(err)
	}
	if r, _, ok := got.Find("example_helpdesk", "1.0.0"); !ok || r.Bundle.SHA256 != sum(bundle) || got.Serial != 3 {
		t.Fatalf("%+v", got)
	}
	// An index whose release was signed by another key does not verify, even when the index is.
	otherPriv, _ := keyPair(t)
	osig, _ := Sign(otherPriv, ReleaseSchema, doc)
	_ = json.Unmarshal(osig, &ix.Integrations[0].Releases[0].Signature)
	raw, _ = json.Marshal(ix)
	sig, _ = Sign(priv, IndexSchema, raw)
	if _, err := VerifyIndex(raw, sig, keys); err == nil {
		t.Fatal("an index with a release of another key verified")
	}
}
