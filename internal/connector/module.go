// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/InCentru/incentru/contract"
)

// Every connector is described by a module (package contract). The modules bundled with incentru
// are compiled in, one directory each under modules/.

// Module is a connector module; see package contract.
type Module = contract.Module

// ManifestOf is the runtime description of module m's connector.
func ManifestOf(m *Module) Manifest {
	man := Manifest{Key: m.Key, Version: m.Version, OutsideContent: m.Privacy.OutsideContent}
	for _, k := range m.ActionKeys() {
		man.Actions = append(man.Actions, Action{Key: k, ReadOnly: m.Actions[k].ReadOnly,
			AlwaysApprove: m.Actions[k].AlwaysApprove, Own: m.Actions[k].Own})
	}
	for _, f := range m.Connection.Fields {
		man.Fields = append(man.Fields, f.Key)
		if f.Required {
			man.Required = append(man.Required, f.Key)
		}
	}
	if classes := m.FieldClasses(); len(classes) > 0 {
		man.Classes = classes
		for f, c := range classes {
			if c == contract.ClassText {
				man.Text = append(man.Text, f)
			}
		}
		slices.Sort(man.Text)
	}
	if len(m.Privacy.Kinds) > 0 {
		man.Kinds = map[string]string{}
		for f, k := range m.Privacy.Kinds {
			man.Kinds[strings.ToLower(f)] = k
		}
	}
	return man
}

// Moduled is a connector described by a module.
type Moduled interface {
	Module() *Module
}

// ModuleOf returns c's module, or nil when c has none.
func ModuleOf(c Connector) *Module {
	if m, ok := c.(Moduled); ok {
		return m.Module()
	}
	return nil
}

//go:embed modules
var modulesFS embed.FS

// BundledModules is the file system holding the modules compiled into incentru, one directory
// each under "modules".
func BundledModules() fs.FS { return modulesFS }

var bundled = sync.OnceValues(func() (map[string]*Module, error) {
	ms, err := contract.LoadAll(modulesFS, "modules")
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Module, len(ms))
	for _, m := range ms {
		if out[m.Key] != nil {
			return nil, fmt.Errorf("two bundled modules have the key %q", m.Key)
		}
		out[m.Key] = m
	}
	return out, nil
})

// builtinModule returns the bundled module key. Every compiled-in connector has one, and a test
// checks it, so a missing one is a build mistake.
func builtinModule(key string) *Module {
	ms, err := bundled()
	if err != nil {
		panic(err)
	}
	m := ms[key]
	if m == nil {
		panic("no bundled module for the " + key + " connector")
	}
	return m
}

// compiled are the connectors written in Go, by key; each has a bundled module of the same key
// and kind builtin.
var compiled = map[string]func() Connector{
	"echo":        func() Connector { return Echo{} },
	"noop":        func() Connector { return Noop{} },
	"http":        func() Connector { return NewHTTP() },
	"ldap":        func() Connector { return NewLDAP() },
	"secret":      func() Connector { return Secret{} },
	"smtp":        func() Connector { return NewSMTP() },
	"website":     func() Connector { return NewWebsite() },
	"spreadsheet": func() Connector { return NewSpreadsheet() },
	"files":       func() Connector { return NewFiles() },
	"mailbox":     func() Connector { return NewMailbox() },
	"sql":         func() Connector { return NewSQL() },
}

// CompiledConnector returns the connector written in Go under key, or nil when there is none.
func CompiledConnector(key string) Connector {
	if f := compiled[key]; f != nil {
		return f()
	}
	return nil
}

// FromModule returns the connector module m describes.
func FromModule(m *Module) (Connector, error) {
	switch m.TheKind() {
	case contract.KindDeclarative:
		return newDeclarative(m)
	case contract.KindBuiltin:
		if c := CompiledConnector(m.Key); c != nil {
			return c, nil
		}
		return nil, fmt.Errorf("the module %q is builtin, and no connector of that key is compiled into incentru", m.Key)
	case contract.KindWasm:
		return newWasm(m)
	}
	return nil, fmt.Errorf("the module %q is of kind %q, which this incentru does not run", m.Key, m.TheKind())
}
