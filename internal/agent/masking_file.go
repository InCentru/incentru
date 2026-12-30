// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// MaskingInForceFile, in the state directory, holds the masking the control plane last sent, so
// that local clients such as MCP mask as the stream does.
const MaskingInForceFile = "masking-in-force.json"

// LoadMaskingInForce reads MaskingInForceFile from dir. It returns nil, nil when there is none.
func LoadMaskingInForce(dir string) (*agentv2.Masking, error) {
	raw, err := os.ReadFile(filepath.Join(dir, MaskingInForceFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m := &agentv2.Masking{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, m); err != nil {
		return nil, err
	}
	return m, nil
}

func saveMaskingInForce(dir string, m *agentv2.Masking) error {
	raw, err := protojson.Marshal(m)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, MaskingInForceFile, append(raw, '\n'), 0o600)
}

// Masking returns the masking the agent runs with.
func (a *Agent) Masking() masking.Settings { return a.maskingSettings() }

// SetMasking applies the settings with this machine's minimum and field classes.
func (a *Agent) SetMasking(m *agentv2.Masking) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.masking = a.maskingFrom(m)
}
