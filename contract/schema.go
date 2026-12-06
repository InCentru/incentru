// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import _ "embed"

// Schema is a JSON Schema of connector.json, for editors: a module names it with "$schema".
//
//go:embed connector.schema.json
var Schema []byte
