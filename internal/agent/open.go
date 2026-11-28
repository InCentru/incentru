// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
)

// ErrNoOrgKey is returned when the node holds no org key to open run data with.
var ErrNoOrgKey = errors.New("this node holds no organisation key")

// OpenRunData opens run data sealed under the org key, by marker id, for the control socket's
// open operation. A value that does not open (another key, or tampered) is left out. Values are
// never logged.
func (a *Agent) OpenRunData(blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
	k := a.runDataKey()
	if k == nil {
		return nil, ErrNoOrgKey
	}
	out := make(map[string][]byte, len(blobs))
	for id, d := range blobs {
		if v, err := rundata.Open(k, d); err == nil {
			out[id] = v
		}
	}
	a.log.Debug("opened run data for a local client", "asked", len(blobs), "opened", len(out))
	return out, nil
}
