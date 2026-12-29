// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
)

// ErrNotReadOnly is the error of a Read of an action that changes something.
var ErrNotReadOnly = errors.New("the action changes something")

// Conns are the connections tasks may use, by name.
func (e *Engine) Conns(ctx context.Context) ([]Conn, error) { return e.conns(ctx) }

// Read runs one read-only action on the connection with the id, the way a task's step runs it,
// and gives its output. The activity entry names by.
func (e *Engine) Read(ctx context.Context, connID, action string, input map[string]any, by By) (any, error) {
	cs, err := e.conns(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.ID != connID {
			continue
		}
		s := &System{Conn: c.Name, ConnID: c.ID, Connector: c.Connector, conn: c}
		if m := c.Module(); m == nil || m.Actions[action] == nil || !m.Actions[action].ReadOnly {
			return nil, fmt.Errorf("%s: %w", action, ErrNotReadOnly)
		}
		out, msg := e.call(ctx, s, input, action, false, callInfo{by: by})
		e.record(callInfo{by: by}, s, action, false, msg == "", false)
		if msg != "" {
			return out, errors.New(msg)
		}
		return out, nil
	}
	return nil, fmt.Errorf("connection %q: %w", connID, ErrNotFound)
}

// Settings are the connection's settings as task expressions see them in conn: no secrets.
func Settings(c Conn) map[string]any { return settings(c) }
