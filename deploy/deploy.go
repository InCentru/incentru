// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package deploy holds the files that set incentru up on servers.
package deploy

import _ "embed"

// Compose is the compose file for a NAS or a small server.
//
//go:embed compose/compose.yaml
var Compose string
