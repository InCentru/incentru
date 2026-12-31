// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/rules"
)

// fileStore is the store of the files AI tools can work with, and this machine's connections.
func (o *nodeOps) fileStore() (*files.Store, local.Data, error) {
	st, data, err := o.open()
	if err != nil {
		return nil, data, err
	}
	key, err := st.Key()
	if err != nil {
		return nil, data, err
	}
	return files.New(o.directory, key), data, nil
}

// fileProblem says what went wrong with a file in words for the person.
func fileProblem(err error) error {
	var said *files.InputError
	switch {
	case errors.Is(err, files.ErrNotFound):
		return client.Problemf(http.StatusNotFound, "This file is not in incentru any more.")
	case errors.Is(err, files.ErrNoColumn):
		return client.Problemf(http.StatusNotFound, "The file has no such column.")
	case errors.Is(err, files.ErrPlaced):
		return client.Problemf(http.StatusConflict, "This file is from the folder of a system, so the privacy settings of that system count.")
	case errors.As(err, &said):
		return client.Problemf(http.StatusBadRequest, "%s", said.Msg)
	}
	return err
}

// fileViews describes files as AI tools may use them now.
func (o *nodeOps) fileViews(store *files.Store, data local.Data) ([]client.GivenFile, error) {
	all, err := store.List()
	if err != nil {
		return nil, err
	}
	ms, err := maskingHere(o.directory, o.locksFile, o.getenv, data)
	if err != nil {
		return nil, err
	}
	ms = files.Masking(ms, all)
	out := make([]client.GivenFile, 0, len(all))
	for _, f := range all {
		v := client.GivenFile{ID: f.ID, Name: f.Name, Expires: f.Expires, ByAI: f.ByAI, Placed: f.Origin != nil, Systems: []string{}}
		for _, s := range f.Sheets {
			v.Rows += s.Rows
			sheet := client.GivenSheet{Name: s.Name, Rows: s.Rows, NoHeader: s.NoHeader, Columns: []client.GivenColumn{}}
			for _, c := range s.Columns {
				sheet.Columns = append(sheet.Columns, client.GivenColumn{Name: c.Name, Kind: ms.Kind(c.Name, f.ConnID()),
					Empty: c.Empty, Different: c.Different, Shown: c.Result || ms.Rule(c.Name, f.ConnID()) == masking.Real})
			}
			v.Sheets = append(v.Sheets, sheet)
		}
		for _, flow := range f.Flows {
			if i := data.FindID(flow.To); i >= 0 {
				v.Systems = append(v.Systems, data.Connections[i].Name)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (o *nodeOps) fileView(store *files.Store, data local.Data, id string) (client.GivenFile, error) {
	all, err := o.fileViews(store, data)
	if err != nil {
		return client.GivenFile{}, err
	}
	i := slices.IndexFunc(all, func(f client.GivenFile) bool { return f.ID == id })
	if i < 0 {
		return client.GivenFile{}, fileProblem(files.ErrNotFound)
	}
	return all[i], nil
}

func (o *nodeOps) Files(context.Context) (client.FilesView, error) {
	store, data, err := o.fileStore()
	if err != nil {
		return client.FilesView{}, err
	}
	v := client.FilesView{Systems: []string{}}
	if v.Files, err = o.fileViews(store, data); err != nil {
		return v, err
	}
	for _, c := range data.Connections {
		v.Systems = append(v.Systems, c.Name)
	}
	slices.Sort(v.Systems)
	return v, nil
}

func (o *nodeOps) AddFile(ctx context.Context, add client.FileAdd) (client.GivenFile, error) {
	b, err := base64.StdEncoding.DecodeString(add.Data)
	if err != nil {
		return client.GivenFile{}, client.Problemf(http.StatusBadRequest, "This file could not be read.")
	}
	store, data, err := o.fileStore()
	if err != nil {
		return client.GivenFile{}, err
	}
	who := rules.From(ctx)
	if set := o.rulesInForce(); set != nil {
		who = set.Asker(who)
	}
	f, err := store.Add(ctx, filepath.Base(add.Name), bytes.NewReader(b), files.Options{Replace: add.Again, NoHeader: add.NoHeader, By: who.Person})
	if err != nil {
		if errors.Is(err, doing.ErrStopped) {
			return client.GivenFile{}, stoppedProblem(ctx)
		}
		return client.GivenFile{}, fileProblem(err)
	}
	return o.fileView(store, data, f.ID)
}

func (o *nodeOps) RemoveFile(_ context.Context, id string) error {
	store, _, err := o.fileStore()
	if err != nil {
		return err
	}
	if err := store.Remove(id); err != nil && !errors.Is(err, files.ErrNotFound) {
		return err
	}
	return nil
}

func (o *nodeOps) ShowFileColumn(_ context.Context, id string, ask client.FileColumnAsk) (client.GivenFile, error) {
	store, data, err := o.fileStore()
	if err != nil {
		return client.GivenFile{}, err
	}
	if err := store.Show(id, ask.Column, ask.Show); err != nil {
		return client.GivenFile{}, fileProblem(err)
	}
	return o.fileView(store, data, id)
}

func (o *nodeOps) AllowFile(_ context.Context, id string, ask client.FileFlowAsk) (client.GivenFile, error) {
	store, data, err := o.fileStore()
	if err != nil {
		return client.GivenFile{}, err
	}
	i := data.Find(ask.System)
	if i < 0 {
		return client.GivenFile{}, client.Problemf(http.StatusNotFound, "There is no system called %s.", ask.System)
	}
	if err := store.Allow(id, data.Connections[i].ID, nil, ask.Allow); err != nil {
		return client.GivenFile{}, fileProblem(err)
	}
	return o.fileView(store, data, id)
}

func (o *nodeOps) SaveFile(_ context.Context, id, format string) (client.CopyFile, error) {
	if format != copies.CSV && format != copies.XLSX {
		return client.CopyFile{}, client.Problemf(http.StatusBadRequest, "Choose a spreadsheet or CSV.")
	}
	store, _, err := o.fileStore()
	if err != nil {
		return client.CopyFile{}, err
	}
	f, err := store.Get(id)
	if err != nil {
		return client.CopyFile{}, fileProblem(err)
	}
	b, _, err := fileBytes(store, f, format)
	if errors.Is(err, errManySheets) {
		return client.CopyFile{}, client.Problemf(http.StatusBadRequest, "The file has several sheets, which only a spreadsheet can hold.")
	}
	if err != nil {
		return client.CopyFile{}, fileProblem(err)
	}
	return client.CopyFile{Name: strings.TrimSuffix(f.Name, filepath.Ext(f.Name)) + "." + format, Type: copies.Type(format),
		Data: base64.StdEncoding.EncodeToString(b)}, nil
}
