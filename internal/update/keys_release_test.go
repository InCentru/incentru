// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build release

package update

import (
	_ "embed"
	"testing"
)

//go:embed dev_release_keys.json
var devReleaseKeysForTest []byte

func TestReleaseBuildTrustsOnlyReleaseKeys(t *testing.T) {
	release := mustKeys("release_keys.json", releaseKeys)
	if len(TrustedKeys) != len(release) {
		t.Fatalf("trusted %d keys, release_keys.json has %d", len(TrustedKeys), len(release))
	}
	for id := range mustKeys("dev_release_keys.json", devReleaseKeysForTest) {
		if TrustedKeys[id] != nil {
			t.Errorf("dev key %s is trusted by a release build", id)
		}
	}
}
