// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !release

package update

import "testing"

func TestDevBuildTrustsBothKeyFiles(t *testing.T) {
	for _, keys := range [][]byte{releaseKeys, devReleaseKeys} {
		for id := range mustKeys("keys", keys) {
			if TrustedKeys[id] == nil {
				t.Errorf("key %s is not trusted", id)
			}
		}
	}
}
