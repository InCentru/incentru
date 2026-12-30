// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed integrations.lock.json
var lockJSON []byte

var fromMarketplace = sync.OnceValue(func() map[string]bool {
	var list []struct {
		Key string `json:"key"`
	}
	out := map[string]bool{}
	if json.Unmarshal(lockJSON, &list) == nil { // a test reads it
		for _, x := range list {
			out[x.Key] = true
		}
	}
	return out
})

// InMarketplace says the marketplace has the connector key: it was installed from there, or the
// copy that ships with incentru comes from there.
func (r *Registry) InMarketplace(key string) bool {
	source := r.Source(key)
	return source == SourceMarketplace || source != "" && fromMarketplace()[key]
}
