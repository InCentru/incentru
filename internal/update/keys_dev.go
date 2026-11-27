// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !release

package update

import _ "embed"

// A build without the "release" build tag (any build of the main branch, `go build`, the
// container image built from source) also trusts the key that signs main-branch builds, so it
// keeps updating to them. Tagged releases are built with -tags=release and leave it out.

//go:embed dev_release_keys.json
var devReleaseKeys []byte

func init() {
	for id, k := range mustKeys("dev_release_keys.json", devReleaseKeys) {
		TrustedKeys[id] = k
	}
}
