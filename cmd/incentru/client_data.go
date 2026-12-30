// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/setupfile"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/update"
)

// The parts of the state directory the "Your data" page names, by top-level entry.
var (
	systemFiles   = []string{local.DataFile, local.KeyFile, locks.UserFile, "integrations", local.ImportsFile, extras.Dir, extras.FormsDir, extras.LockFile, extras.MissingFile}
	activityFiles = []string{activity.File, activity.File + ".1", repeats.RecordFile, repeats.OffersFile, repeats.LockFile, suggest.File, suggest.LockFile}
	downloadFiles = []string{update.Dir, "marketplace"}
)

// treeSize is the size of the files under path, and how many there are.
func treeSize(path string) (size int64, count int) {
	filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			size += info.Size()
			count++
		}
		return nil
	})
	return size, count
}

func (o *nodeOps) Data(ctx context.Context) (client.DataView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.DataView{}, err
	}
	v := client.DataView{StateDir: o.directory, Enrolled: enrolled(o.directory), SystemService: o.systemDir()}
	entries, err := os.ReadDir(o.directory)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return client.DataView{}, err
	}
	for _, e := range entries {
		name := e.Name()
		size, count := treeSize(filepath.Join(o.directory, name))
		v.Total += size
		var part *client.DataPart
		switch {
		case slices.Contains(systemFiles, name):
			part = &v.Systems
		case name == reveal.Dir || name == sessions.Dir || name == sessions.SentDir:
			part = &v.Sessions.DataPart
		case name == approval.Dir:
			part = &v.Approvals.DataPart
		case slices.Contains(activityFiles, name) || chain.IsArchive(activity.File, strings.TrimSuffix(name, ".1")):
			part = &v.Activity.DataPart
		case name == locks.RefusalsFile || name == locks.RefusalsFile+".1" || chain.IsArchive(locks.RefusalsFile, strings.TrimSuffix(name, ".1")):
			part = &v.Refusals
		case name == "history":
			part = &v.History.DataPart
		case slices.Contains(downloadFiles, name):
			part = &v.Downloads
		default:
			part = &v.Other
		}
		part.Size += size
		part.Count += count
	}
	v.Systems.Count = len(data.Connections)
	v.Sessions.KeepHours, v.Sessions.MaxKeepHours = local.RevealKeepHours(data.Settings), local.MaxRevealKeepHours
	v.Sessions.Count = sessions.Count(o.directory)
	if kept, err := os.ReadDir(filepath.Join(o.directory, reveal.Dir)); err == nil {
		for _, s := range kept {
			if s.IsDir() && !sessions.Has(o.directory, s.Name()) {
				v.Sessions.Count++
			}
		}
	}
	v.Approvals.ExpiryMinutes = int(approval.Expiry / time.Minute)
	if st, _, err := o.approvals(); err == nil && st != nil {
		if list, err := st.List(); err == nil {
			v.Approvals.Count = len(list)
			for _, c := range list {
				if c.State == approval.Pending {
					v.Approvals.Pending++
				}
			}
		}
	}
	v.Activity.MaxSize = 2 * activity.MaxSize
	if list, err := activity.Read(o.directory, time.Time{}); err == nil {
		v.Activity.Count = len(list)
		if len(list) > 0 {
			since := list[0].Time
			v.Activity.Since = &since
		}
	}
	v.History.KeepDays, v.History.MaxMB = historyLimits(data.Settings.History)
	v.History.Shown = v.Enrolled || v.History.Size > 0
	return v, nil
}

func (o *nodeOps) ExportSetup(ctx context.Context, passphrase string) (client.SetupFile, error) {
	pass := []byte(passphrase)
	defer clear(pass)
	out, err := exportSetup(o.directory, pass, time.Now())
	if errors.Is(err, setupfile.ErrShortPassphrase) {
		return client.SetupFile{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	if err != nil {
		return client.SetupFile{}, err
	}
	return client.SetupFile{Name: setupFileName(time.Now()), Text: string(out)}, nil
}

func (o *nodeOps) ImportSetup(ctx context.Context, file, passphrase string, preview, routinesOn bool) (client.ImportResult, error) {
	pass := []byte(passphrase)
	defer clear(pass)
	install := func(ctx context.Context, key, version string, chosen bool) error {
		o.installMu.Lock()
		defer o.installMu.Unlock()
		_, err := integrations.Restore(ctx, marketSource(o.directory, o.getenv), integrations.Dir(o.directory), key, version, chosen)
		return err
	}
	res, err := importSetup(ctx, o.directory, []byte(file), pass, preview, routinesOn, install)
	if err != nil {
		if errors.Is(err, setupfile.ErrPassphrase) || errors.Is(err, setupfile.ErrNotSetupFile) || errors.Is(err, setupfile.ErrNewer) {
			return client.ImportResult{}, client.Problemf(http.StatusBadRequest, "%v", err)
		}
		return client.ImportResult{}, err
	}
	return res, nil
}

func (o *nodeOps) DeleteEverything(ctx context.Context, confirm bool) (client.Overview, error) {
	if !confirm {
		return client.Overview{}, client.Problemf(http.StatusBadRequest, "Confirm that everything on this computer is to be deleted.")
	}
	if err := deleteRefusal(o.directory, o.systemDir()); err != nil {
		return client.Overview{}, client.Problemf(http.StatusConflict, "%v", err)
	}
	o.demo.stop()
	if err := deleteEverything(o.directory); err != nil {
		if errors.Is(err, errFilesInUse) {
			return client.Overview{}, client.Problemf(http.StatusConflict, "Some files are in use. Close your AI tools and try again.")
		}
		return client.Overview{}, err
	}
	o.mu.Lock()
	o.tests = nil
	o.mu.Unlock()
	return o.Overview(ctx)
}

func (o *nodeOps) ActivityCopy(ctx context.Context) ([]byte, error) {
	return activityCopy(o.directory)
}
