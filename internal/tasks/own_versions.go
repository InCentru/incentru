// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

const (
	versionsDir = "messages"
	// MaxVersions is how many earlier versions of a message are kept.
	MaxVersions = 20
)

// MessageVersion is a message as it was until At, when By changed it.
type MessageVersion struct {
	Message contract.OwnMessage `json:"message"`
	At      time.Time           `json:"at"`
	By      string              `json:"by"`
}

// ErrMessagesChanged is the error of saving a task whose messages somebody else changed meanwhile.
var ErrMessagesChanged = errors.New("a message of the task was changed meanwhile")

// MessagesDigest stands for the messages of the task as they are, and is "" when it has none.
func MessagesDigest(t contract.OwnTask) string {
	if len(t.Messages) == 0 {
		return ""
	}
	b, _ := json.Marshal(t.Messages)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// SaveOwn keeps a task made in the app, new or changed, and the versions of the messages it replaces.
// who changed it is shown beside them. seen, when set, is the MessagesDigest of the task the change was
// made to: when the messages are not those any more, nothing is saved.
func (e *Engine) SaveOwn(t contract.OwnTask, who string, seen *string) (contract.OwnTask, error) {
	own := e.cfg.Own
	if own == nil {
		return t, ErrNotFound
	}
	var old contract.OwnTask
	saved, err := t, error(nil)
	save := func() bool {
		old = contract.OwnTask{}
		if t.ID != "" {
			if f, err := own.Get(t.ID); err == nil {
				old = f.Task
			}
		}
		if seen != nil && *seen != MessagesDigest(old) {
			err = ErrMessagesChanged
			return false
		}
		saved, err = own.Save(t)
		return err == nil
	}
	had := false
	if t.ID != "" {
		if f, err := own.Get(t.ID); err == nil {
			had = len(f.Task.Messages) > 0
		}
	}
	if e.cfg.Store == nil || !had {
		save()
		return saved, err
	}
	kept, tried := map[string][]MessageVersion{}, false
	noteErr := e.cfg.Store.editNote(versionsDir, noteName(t.ID), &kept, func() {
		tried = true
		if !save() {
			return
		}
		for k, m := range old.Messages {
			if now, there := t.Messages[k]; there && reflect.DeepEqual(now, m) {
				continue
			}
			kept[k] = append(kept[k], MessageVersion{Message: m, At: e.cfg.Now(), By: who})
			kept[k] = kept[k][max(0, len(kept[k])-MaxVersions):]
		}
	})
	switch {
	case !tried:
		return t, noteErr
	case err == nil && noteErr != nil:
		e.cfg.Log.Warn("the earlier version of a message could not be kept", "err", noteErr)
	}
	return saved, err
}

// MessageVersions are the earlier versions of the task's message, the newest first.
func (e *Engine) MessageVersions(id, key string) ([]MessageVersion, error) {
	if _, err := e.cfg.Own.Get(id); err != nil {
		return nil, err
	}
	if e.cfg.Store == nil {
		return nil, nil
	}
	kept := map[string][]MessageVersion{}
	if err := e.cfg.Store.readNote(versionsDir, noteName(id), &kept); err != nil {
		return nil, err
	}
	out := slices.Clone(kept[key])
	slices.Reverse(out)
	return out, nil
}

// SaveMessage changes one message of the task that is kept, or adds it. It is refused when the task could
// not run with it any more.
func (e *Engine) SaveMessage(ctx context.Context, id, key string, m contract.OwnMessage, who string, seen *string) (contract.OwnTask, error) {
	f, err := e.cfg.Own.Get(id)
	if err != nil {
		return contract.OwnTask{}, err
	}
	if f.Problem != "" {
		return f.Task, &ProblemError{i18n.V(f.Problem)}
	}
	t := f.Task
	if seen != nil && *seen != MessagesDigest(t) {
		return t, ErrMessagesChanged
	}
	had := MessagesDigest(t)
	before, err := e.OwnDef(ctx, t)
	if err != nil {
		return t, err
	}
	t.Messages = maps.Clone(t.Messages)
	if t.Messages == nil {
		t.Messages = map[string]contract.OwnMessage{}
	}
	t.Messages[key] = m
	d, err := e.OwnDef(ctx, t)
	if err != nil {
		return t, err
	}
	// A task that cannot run for another reason, such as a system that is gone, can still get its words right.
	if d.Problem != nil && (before.Problem == nil || before.Problem.English() != d.Problem.English()) {
		return t, &ProblemError{*d.Problem}
	}
	return e.SaveOwn(t, who, &had)
}

// RestoreMessage makes the message what it was until at again.
func (e *Engine) RestoreMessage(ctx context.Context, id, key string, at time.Time, who string) (contract.OwnTask, error) {
	all, err := e.MessageVersions(id, key)
	if err != nil {
		return contract.OwnTask{}, err
	}
	i := slices.IndexFunc(all, func(v MessageVersion) bool { return v.At.Equal(at) })
	if i < 0 {
		return contract.OwnTask{}, fmt.Errorf("this version of the message: %w", ErrNotFound)
	}
	return e.SaveMessage(ctx, id, key, all[i].Message, who, nil)
}

// dropOldVersions removes the versions of messages whose task is gone.
func (e *Engine) dropOldVersions(now time.Time) {
	entries, _ := os.ReadDir(filepath.Join(e.cfg.Store.State, Dir, versionsDir))
	if len(entries) == 0 || e.cfg.Own == nil {
		return
	}
	used := map[string]bool{}
	for _, f := range e.cfg.Own.List() {
		used[noteName(f.Task.ID)] = true
	}
	for _, x := range entries {
		if i, err := x.Info(); err == nil && !used[x.Name()] && now.Sub(i.ModTime()) > 24*time.Hour {
			_ = os.Remove(e.cfg.Store.notePath(versionsDir, x.Name()))
		}
	}
}
