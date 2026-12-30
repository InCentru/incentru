// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"slices"
	"sync"

	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// resolvedRef is a connection secret a stream task opened: the reference it carried and the value
// the connector now holds for it.
type resolvedRef struct {
	connection, field string
	ref, value        string
}

// rotatedRef is the latest value this process sealed for a connection field the target replaced,
// with the reference it reported for it.
type rotatedRef struct {
	value, ref string
}

// rotatedSecrets collects, for one stream task, the connection secrets it opened and those the
// target replaced while it ran.
type rotatedSecrets struct {
	mu   sync.Mutex
	save func([]*agentv2.RotatedSecret)
	seen []*resolvedRef
	list []*agentv2.RotatedSecret
}

// saw records that the task opened ref of a connection field as value.
func (rs *rotatedSecrets) saw(connection, field, ref, value string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	for _, e := range rs.seen {
		if e.connection == connection && e.field == field {
			e.ref, e.value = ref, value
			return
		}
	}
	rs.seen = append(rs.seen, &resolvedRef{connection: connection, field: field, ref: ref, value: value})
}

// take returns the replaced secrets to report with the task's result.
func (rs *rotatedSecrets) take() []*agentv2.RotatedSecret {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.list
}

// add records that next, sealed as ref, replaced the values behind replacedRefs.
func (rs *rotatedSecrets) add(connection, field string, replacedRefs []string, ref string) {
	for _, s := range rs.list {
		if s.GetConnectionId() == connection && s.GetField() == field {
			for _, r := range replacedRefs {
				if !slices.Contains(s.ReplacedRefs, r) {
					s.ReplacedRefs = append(s.ReplacedRefs, r)
				}
			}
			s.Ref = ref
			return
		}
	}
	rs.list = append(rs.list, &agentv2.RotatedSecret{ConnectionId: connection, Field: field,
		ReplacedRefs: replacedRefs, Ref: ref})
}

// reportRotated returns ctx with the way to report a credential the target replaced while a
// stream task ran, such as a rotated refresh token: the new value is sealed under the current org
// key and goes back to the control plane with the task's result.
func (a *Agent) reportRotated(ctx context.Context, rs *rotatedSecrets) context.Context {
	return connector.WithRotation(ctx, func(replaced []string, next string) {
		keys := a.keyFor(false)
		rs.mu.Lock()
		defer rs.mu.Unlock()
		matched := false
		for _, e := range rs.seen {
			if !slices.Contains(replaced, e.value) {
				continue
			}
			matched = true
			if keys == nil {
				a.log.Warn("the credential the target replaced cannot be sealed without an org key; "+
					"the new one is used while incentru runs", "connection_id", e.connection, "field", e.field)
				continue
			}
			ref, err := keys.Put(ConnectionSecretName(e.connection, e.field), next)
			if err != nil {
				a.log.Warn("the credential the target replaced cannot be sealed; the new one is used "+
					"while incentru runs", "connection_id", e.connection, "field", e.field, "error", err)
				continue
			}
			refs := []string{e.ref}
			k := e.connection + "\x00" + e.field
			a.rotMu.Lock()
			if last, ok := a.lastRotated[k]; ok && last.ref != e.ref && slices.Contains(replaced, last.value) {
				refs = append(refs, last.ref)
			}
			a.lastRotated[k] = rotatedRef{value: next, ref: ref}
			a.rotMu.Unlock()
			rs.add(e.connection, e.field, refs, ref)
			if rs.save != nil {
				rs.save(rs.list)
			}
			e.ref, e.value = ref, next
			a.log.Info("sealed the credential the target replaced for the control plane",
				"connection_id", e.connection, "field", e.field)
		}
		if !matched {
			a.log.Warn("the credential the target replaced is not one the task opened; " +
				"the new one is used while incentru runs")
		}
	})
}
