// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/scripts"
	"github.com/InCentru/incentru/internal/tasks"
)

func (o *nodeOps) ReadScript(ctx context.Context, src scripts.Source, keep bool) (client.ScriptView, error) {
	var view client.ScriptView
	reader, err := o.scriptReader(ctx)
	if err != nil {
		return view, err
	}
	p, err := reader.Clean(src)
	if err != nil {
		return view, client.Problemf(http.StatusBadRequest, "%s", i18n.T(i18n.From(ctx), err.Error()))
	}
	if keep {
		store, err := o.scriptStore()
		if err != nil {
			return view, err
		}
		x, err := store.Save(p)
		if err != nil {
			return view, err
		}
		p = scripts.Preview{Script: x}
		view.Request = x.Request()
	}
	p.Original = nil
	view.Preview = p
	return view, nil
}

func (o *nodeOps) Script(ctx context.Context, id string) (client.ScriptView, error) {
	var view client.ScriptView
	store, err := o.scriptStore()
	if err != nil {
		return view, err
	}
	for _, x := range store.List() {
		if x.ID != id {
			continue
		}
		x.Original = nil
		view.Preview.Script = x
		view.Request = x.Request()
		for _, w := range store.WrittenStore.List() {
			if w.Task.Script != nil && w.Task.Script.ID == id && !w.Dismissed {
				view.Task = tasks.PrefixWritten + w.ID
				if w.SavedAs != "" {
					view.Task = "own:" + w.SavedAs
				}
				break
			}
		}
		return view, nil
	}
	return view, client.Problemf(http.StatusNotFound, "This script is no longer here.")
}

func (o *nodeOps) ForgetScript(ctx context.Context, id string) error {
	store, err := o.scriptStore()
	if err != nil {
		return err
	}
	if err := store.Delete(id); errors.Is(err, os.ErrNotExist) {
		return client.Problemf(http.StatusNotFound, "This script is no longer here.")
	} else if err != nil {
		return err
	}
	return nil
}
