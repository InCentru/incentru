// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"google.golang.org/protobuf/encoding/protojson"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// AIChangesInForceFile, in the state directory, holds the organisation's rule for changes AI tools
// make, as the control plane last sent it, so that `incentru mcp` applies it on every call.
const AIChangesInForceFile = "ai-changes-in-force.json"

// LoadAIChangesInForce reads AIChangesInForceFile from dir. It returns nil, nil when there is none.
func LoadAIChangesInForce(dir string) (*agentv2.AiChanges, error) {
	raw, err := os.ReadFile(filepath.Join(dir, AIChangesInForceFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r := &agentv2.AiChanges{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, r); err != nil {
		return nil, err
	}
	return r, nil
}

func saveAIChangesInForce(dir string, r *agentv2.AiChanges) error {
	raw, err := protojson.Marshal(r)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, AIChangesInForceFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
