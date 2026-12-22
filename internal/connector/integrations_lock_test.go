// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"slices"
	"sort"
	"testing"

	"github.com/InCentru/incentru/internal/marketplace"
)

// coreModules belong to incentru itself. Every other bundled module is a copy of an
// integration's signed release, pinned in integrations.lock.json.
var coreModules = []string{"echo", "http", "ldap", "llm", "noop", "scim", "secret", "smtp", "sql", "website", "spreadsheet", "files", "mailbox"}

// The integrations bundled with incentru, as the integrations repository releases them.
var vendoredModules = []string{"bamboohr", "confluence", "discord", "entra_id", "freshdesk", "gitea", "github", "gitlab",
	"google_workspace", "grafana", "jira", "keycloak", "matrix", "mattermost", "microsoft_teams", "nextcloud", "ntfy", "okta",
	"pagerduty", "redmine", "servicenow", "slack", "snipe_it", "woocommerce", "wordpress", "zendesk"}

// Every bundled integration is the module of a release signed with a key this build trusts, file
// for file, and every bundled module that is not part of incentru is pinned in the lock.
func TestIntegrationsLock(t *testing.T) {
	b, err := os.ReadFile("integrations.lock.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock []struct {
		Key       string                `json:"key"`
		Version   string                `json:"version"`
		Release   json.RawMessage       `json:"release"`
		Signature marketplace.Signature `json:"signature"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		t.Fatal(err)
	}
	var locked []string
	for _, e := range lock {
		locked = append(locked, e.Key)
	}
	if !sort.StringsAreSorted(locked) || len(slices.Compact(slices.Clone(locked))) != len(locked) {
		t.Fatalf("the lock's keys are not sorted and unique: %v", locked)
	}
	if !slices.Equal(locked, vendoredModules) {
		t.Errorf("the lock holds %v, want %v", locked, vendoredModules)
	}

	ms, err := bundled()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range lock {
		sig, _ := json.Marshal(e.Signature)
		r, err := marketplace.VerifyRelease(e.Release, sig, marketplace.TrustedKeys)
		if err != nil {
			t.Errorf("%s: %v", e.Key, err)
			continue
		}
		if r.Key != e.Key || r.Version != e.Version {
			t.Errorf("the lock pins %s %s to the release of %s %s", e.Key, e.Version, r.Key, r.Version)
		}
		want := map[string]marketplace.File{}
		for _, f := range r.Files {
			want[f.Path] = f
		}
		dir := "modules/" + e.Key
		entries, err := fs.ReadDir(modulesFS, dir)
		if err != nil {
			t.Errorf("%s: %v", e.Key, err)
			continue
		}
		for _, de := range entries {
			data, err := fs.ReadFile(modulesFS, dir+"/"+de.Name())
			if err != nil {
				t.Fatal(err)
			}
			h := sha256.Sum256(data)
			f, ok := want[de.Name()]
			switch {
			case !ok:
				t.Errorf("%s/%s is not in the release", dir, de.Name())
			case f.SHA256 != hex.EncodeToString(h[:]) || f.Size != int64(len(data)):
				t.Errorf("%s/%s differs from the release; update it with go run ./tools/integrations vendor", dir, de.Name())
			}
		}
		m := ms[e.Key]
		if m == nil {
			t.Errorf("%s is locked but not bundled", e.Key)
			continue
		}
		if m.Version != r.Version {
			t.Errorf("the bundled %s is version %s, the release %s", e.Key, m.Version, r.Version)
		}
		c, err := FromModule(m)
		if err != nil {
			t.Fatal(err)
		}
		if d := hex.EncodeToString(NewRegistry(c).Declared()[0].GetDigest()); d != r.Digest {
			t.Errorf("the bundled %s declares digest %s, the release %s", e.Key, d, r.Digest)
		}
	}
	for key := range ms {
		if !slices.Contains(coreModules, key) && !slices.Contains(locked, key) {
			t.Errorf("the bundled module %s is not in integrations.lock.json; vendor it from a signed release", key)
		}
	}
	for _, key := range coreModules {
		if ms[key] == nil {
			t.Errorf("the core module %s is not bundled", key)
		}
	}
}
