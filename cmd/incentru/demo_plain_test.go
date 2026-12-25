// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"slices"

	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

// startPlainDemo is startDemo with the helpdesk reached through the generic http connector, as a
// web API that no integration knows is, and without the equipment list, the chat and the shared
// files.
func startPlainDemo(ctx context.Context, store *local.Store, directory, locksFile string, getenv func(string) string,
	addrs demoAddresses, install demoInstall, log func(string)) (*demoSystems, error) {
	s, err := startDemo(ctx, store, directory, locksFile, getenv, addrs, install, log)
	if err != nil {
		return nil, err
	}
	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	for _, role := range []string{"devices", "chat", "files"} {
		removeConnection(&data, data.Find(demoName(data, role)))
	}
	c := &data.Connections[data.Find(demoName(data, "helpdesk"))]
	c.Connector, c.Description, c.Config = "http", demo.APIDescription, nil
	if err := applyChanges(store, c, fieldChanges{
		plain:   map[string]any{"base_url": "http://" + s.apiAddress, "auth_type": "api_key"},
		secrets: []secretValue{{"api_key", s.api.Key}}}); err != nil {
		return nil, err
	}
	m := data.Settings.Masking
	m.Exceptions = slices.DeleteFunc(m.Exceptions, func(e local.Exception) bool { return e.ConnectionID == c.ID })
	m.ClassRules = slices.DeleteFunc(m.ClassRules, func(r local.ClassRule) bool { return r.ConnectionID == c.ID })
	for _, f := range articleFields {
		m.Exceptions = append(m.Exceptions, local.Exception{Field: f, Rule: masking.Record, ConnectionID: c.ID})
	}
	return s, store.Save(data)
}
