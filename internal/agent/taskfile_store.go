// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

// OrgTasksDir is separate from the store scanned by the local scheduler.
const OrgTasksDir = "org-tasks"

type fileRuns struct {
	mu   sync.Mutex
	runs map[string]*fileRun
}

type fileRun struct {
	mu    sync.Mutex
	users int
	timer *time.Timer
	live  *filePlan
}

type filePlan struct {
	calls  fileCalls
	engine *tasks.Engine
	given  *tasks.GivenFile
	plan   *tasks.Plan
	match  [32]byte
}

func fileID(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:8])
}

func (f *fileRuns) acquire(id string) (*fileRun, func()) {
	f.mu.Lock()
	if f.runs == nil {
		f.runs = map[string]*fileRun{}
	}
	r := f.runs[id]
	if r == nil {
		r = &fileRun{}
		f.runs[id] = r
	}
	r.users++
	f.mu.Unlock()
	r.mu.Lock()
	return r, func() {
		f.mu.Lock()
		r.users--
		if r.users == 0 && r.live == nil {
			delete(f.runs, id)
		}
		f.mu.Unlock()
		r.mu.Unlock()
	}
}

func (a *Agent) fileDir(id string) string { return filepath.Join(a.cfg.StateDir, OrgTasksDir, id) }

// Each run has one random data key. Only its wrapper has to move on retirement,
// so even an in-flight write uses the same key before and after the move.
type wrappedKey struct {
	KeyID string
	Ref   string
}

func saveFileKey(dir, id, material string, k *orgKey) error {
	ref, err := k.taskStore.Put("org-task:"+id, material)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(wrappedKey{k.id(), ref})
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, "key", raw, 0600)
}

func (w wrappedKey) open(id string, k *orgKey) (string, error) {
	if k == nil {
		return "", errOrgKeyUnavailable
	}
	name, material, err := k.taskStore.Get(w.Ref)
	if err != nil || name != "org-task:"+id {
		return "", errOrgKeyUnavailable
	}
	return material, nil
}

func (a *Agent) fileStore(id string, create bool) (*tasks.Store, error) {
	if a.cfg.StateDir == "" {
		return nil, errors.New("no state directory")
	}
	a.retireMu.Lock()
	defer a.retireMu.Unlock()
	keys := a.orgKeys()
	if keys.cur() == nil {
		return nil, errOrgKeyUnavailable
	}
	dir := a.fileDir(id)
	raw, err := os.ReadFile(filepath.Join(dir, "key"))
	var material string
	switch {
	case errors.Is(err, os.ErrNotExist) && create:
		if err = os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		material = secrets.NewOrgKey()
		err = saveFileKey(dir, id, material, keys.cur())
	case errors.Is(err, os.ErrNotExist):
		return nil, tasks.ErrNotFound
	case err == nil:
		var w wrappedKey
		if err = json.Unmarshal(raw, &w); err == nil {
			material, err = w.open(id, keys.find(w.KeyID))
		}
	}
	if err != nil {
		return nil, err
	}
	env, err := secrets.NewEnvelope(material)
	if err != nil {
		return nil, err
	}
	return tasks.NewStore(dir, env), nil
}

func (a *Agent) fileDirs() (children []os.DirEntry, err error) {
	if a.cfg.StateDir == "" {
		return nil, nil
	}
	ds, err := os.ReadDir(a.fileDir(""))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	for _, d := range ds {
		if _, bad := hex.DecodeString(d.Name()); bad == nil && len(d.Name()) == 16 && d.IsDir() {
			children = append(children, d)
		}
	}
	return children, err
}

// moveTaskKeys runs under retireMu, as do creation and opening of wrappers.
func (a *Agent) moveTaskKeys(old, cur *orgKey) error {
	ds, err := a.fileDirs()
	if err != nil {
		return err
	}
	for _, d := range ds {
		id := d.Name()
		dir := a.fileDir(id)
		raw, err := os.ReadFile(filepath.Join(dir, "key"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var w wrappedKey
		if json.Unmarshal(raw, &w) != nil {
			// No key opens it, so the run is lost already.
			if err = os.RemoveAll(dir); err != nil {
				return err
			}
			continue
		}
		if w.KeyID != old.id() {
			continue
		}
		material, err := w.open(id, old)
		if err != nil || cur == nil {
			err = os.RemoveAll(dir)
		} else {
			err = saveFileKey(dir, id, material, cur)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func expiredFile(r *tasks.Run, now time.Time) bool {
	if !r.Finished.IsZero() {
		return now.Sub(r.Finished) > tasks.UndoFor
	}
	if r.Started.IsZero() {
		return now.Sub(r.Plan.Created) > tasks.UndoFor+tasks.GoOnFor
	}
	return now.Sub(r.Started) > tasks.GoOnFor+tasks.UndoFor
}

func (a *Agent) sweepFiles(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		ds, _ := a.fileDirs()
		now := time.Now()
		for _, d := range ds {
			if ctx.Err() != nil {
				return
			}
			id := d.Name()
			a.files.mu.Lock()
			busy := a.files.runs[id] != nil
			a.files.mu.Unlock()
			if busy {
				continue
			}
			run, release := a.files.acquire(id)
			if s, err := a.fileStore(id, false); err == nil && run.live == nil {
				r, err := s.Load(id)
				info, _ := d.Info()
				if err == nil && expiredFile(r, now) || errors.Is(err, tasks.ErrNotFound) && info != nil && now.Sub(info.ModTime()) > 25*time.Hour {
					a.retireMu.Lock()
					_ = os.RemoveAll(s.State)
					a.retireMu.Unlock()
				}
			}
			release()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
