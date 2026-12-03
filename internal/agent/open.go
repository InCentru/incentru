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

// OpenRunData opens run data sealed under an org key this node holds (current or earlier), by
// marker id, for the control socket's open operation. A value that does not open (a key the node
// does not hold, or tampered) is left out. Values are never logged.
func (a *Agent) OpenRunData(blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
	keys := a.orgKeys()
	if keys.empty() {
		return nil, ErrNoOrgKey
	}
	out := make(map[string][]byte, len(blobs))
	for id, d := range blobs {
		if v, err := keys.open(d); err == nil {
			out[id] = v
		}
	}
	a.log.Debug("opened the run's data for a local client", "asked", len(blobs), "opened", len(out))
	return out, nil
}

// SealRunData seals values under the current org key as run data, by marker id, for the control
// socket's seal operation: `incentru mcp` sends a change sealed this way to InCentru Cloud for an
// approver, and a node holding the key opens it as it opens any run data. Values are never logged.
func (a *Agent) SealRunData(values map[string][]byte) (map[string]*agentv2.SealedData, error) {
	cur := a.orgKeys().cur()
	if cur == nil {
		return nil, ErrNoOrgKey
	}
	out := make(map[string]*agentv2.SealedData, len(values))
	for id, v := range values {
		d, err := rundata.Seal(cur.run, v)
		if err != nil {
			return nil, err
		}
		out[id] = d
	}
	a.log.Debug("sealed values for a local client", "values", len(out))
	return out, nil
}
