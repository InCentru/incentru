// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// SnapModules gives the integration each snapshot was read with. A connection that says itself what
// to list has that as the integration's list.
func SnapModules(registry *connector.Registry, conns []local.Connection) func(*index.Snapshot) *contract.Module {
	return func(s *index.Snapshot) *contract.Module {
		m := registry.Module(s.Connector)
		if m == nil || m.Index != nil {
			return m
		}
		if i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.ID == s.Conn }); i >= 0 && conns[i].Index != nil && conns[i].Index.Spec != nil {
			own := *m
			own.Index = conns[i].Index.Spec
			return &own
		}
		return m
	}
}
