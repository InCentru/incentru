// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/scripts"
	"github.com/InCentru/incentru/internal/tasks"
)

// scriptReader consults only local declarations and the cached marketplace.
// Neither the script nor a host found in it is sent to a discovery service.
func (o *nodeOps) scriptReader(ctx context.Context) (scripts.Reader, error) {
	var r scripts.Reader
	locks, reg, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return r, err
	}
	store, data, err := o.open()
	if err != nil {
		return r, err
	}
	allowed := func(k string) bool { return locks.Connectors == nil || slices.Contains(*locks.Connectors, k) }
	for _, c := range data.Connections {
		if allowed(c.Connector) {
			r.Connections = append(r.Connections, c)
		}
	}
	words := copies.OwnWords(data)
	if store.HasKey() {
		if cache, err := o.index(); err == nil && cache != nil {
			words = append(words, copies.KnownPeople(cache.Store)...)
		}
	}
	r.NoValues = locks.NoReveal
	r.Scanner = copies.NewScanner(words)
	r.Signs = map[string][]marketplace.IndexScriptSign{}
	ix, _ := marketSource(o.directory, o.getenv).Cached()
	if ix != nil {
		for _, e := range ix.Integrations {
			if !allowed(e.Key) || len(e.ScriptSigns) == 0 {
				continue
			}
			if _, _, _, err := integrations.Pick(ix, e.Key, ""); err == nil {
				r.Signs[e.Key] = slices.Clone(e.ScriptSigns)
			}
		}
	}
	for _, d := range reg.Declared() {
		key := d.GetKey()
		if !allowed(key) {
			continue
		}
		c, ok := reg.Get(key)
		if !ok {
			continue
		}
		if m := connector.ModuleOf(c); m != nil && len(m.ScriptSigns) > 0 {
			var e marketplace.IndexEntry
			e.Describe(m)
			r.Signs[key] = e.ScriptSigns
		}
	}
	for _, signs := range r.Signs {
		for i, sign := range signs {
			if name := sign.Names[i18n.From(ctx)]; name != "" {
				signs[i].Is = name
			}
		}
	}
	return r, nil
}

func (o *nodeOps) scriptStore() (scripts.Store, error) {
	var s scripts.Store
	store, _, err := o.open()
	if err != nil {
		return s, err
	}
	env, err := store.Key()
	if err != nil {
		return s, err
	}
	locks, _, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return s, err
	}
	s.WrittenStore = tasks.NewWrittenStore(o.directory, env)
	s.NoValues = func() bool { return locks.NoReveal }
	return s, nil
}

func (o *nodeOps) tasksScript(ctx context.Context, path string, hide, show []string, hand, keep bool, stdout, stderr io.Writer) int {
	f, err := named.Open(path)
	if err != nil {
		return complain(stderr, 1, "Cannot open the script.")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, scripts.MaxBytes+1))
	if err != nil {
		return complain(stderr, 1, "Cannot read the script.")
	}
	r, err := o.scriptReader(ctx)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	src := scripts.Source{Name: filepath.Base(path), Raw: raw, Hide: map[string]string{}, Show: show, KeepOriginal: keep}
	for _, v := range hide {
		src.Hide[v] = "key"
	}
	p, err := r.Clean(src)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if hand {
		store, err := o.scriptStore()
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		x, err := store.Save(p)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintln(stdout, x.Request())
		return 0
	}
	fmt.Fprintln(stdout, p.Numbered())
	for _, m := range p.Marks {
		fmt.Fprintf(stdout, "%s on lines %v\n", m.Token, m.Lines)
	}
	for _, sys := range p.Systems {
		fmt.Fprintf(stdout, "%s: %s %s (lines %v)", sys.Is, sys.State, sys.Name, sys.Lines)
		if sys.Suggest != "" && sys.Connection == "" {
			fmt.Fprintf(stdout, " — perhaps %s", sys.Suggest)
		}
		fmt.Fprintln(stdout)
	}
	fmt.Fprintln(stdout, "Read the copy before handing it to your AI. Rules can miss secrets.")
	return 0
}
