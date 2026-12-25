// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// binder asks the system for keys that work in every app.
type binder interface {
	// bind asks for the two shortcuts in place of the ones asked for before, and calls press with
	// copySafe or copyBack each time one is pressed. It may wait for the person to answer the
	// desktop's question.
	bind(safe, back local.Keys, press func(what string)) client.ShortcutState
	// unbind gives the keys back.
	unbind()
}

// shortcuts keeps the system's shortcuts in step with the settings. They are off, and nothing is
// asked of the system, until the person turns them on.
type shortcuts struct {
	mu    sync.Mutex
	busy  bool
	done  time.Time       // when the Client was last told
	set   local.Shortcuts // what was last asked of the system
	state client.ShortcutState
}

// syncShortcuts asks the system for the shortcuts as want has them when they changed, and tells
// the Client what came of it. asked is when the Client was asked for want: an answer from before
// it was last told is passed over. It returns at once.
func (a *app) syncShortcuts(want client.ShortcutsView, asked time.Time) {
	k := &a.keys
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.busy || !asked.After(k.done) {
		return
	}
	// The Client forgets what came of it when the person saves them again: then they are asked
	// for again too.
	again := want.On && want.State == "" && k.state.State != client.ShortcutsOn
	ask := again || want.Shortcuts.On != k.set.On || want.On && want.Shortcuts != k.set
	if !ask && want.ShortcutState == k.state {
		return
	}
	k.busy = true
	was := k.set
	go func() {
		state := k.state
		if ask {
			state = a.bindShortcuts(was, want.Shortcuts)
		}
		k.mu.Lock()
		k.set, k.state = want.Shortcuts, state
		k.mu.Unlock()
		if state != want.ShortcutState {
			if err := a.call(http.MethodPost, "/api/app/shortcuts", state, nil); err != nil {
				log.Printf("the Client was not told about the shortcuts: %v", err)
			}
		}
		k.mu.Lock()
		k.busy, k.done = false, time.Now()
		k.mu.Unlock()
	}()
}

func (a *app) bindShortcuts(was, want local.Shortcuts) client.ShortcutState {
	if a.binder == nil || a.clip == nil {
		if !want.On {
			return client.ShortcutState{}
		}
		return client.ShortcutState{State: client.ShortcutsUnsupported}
	}
	if was.On {
		a.binder.unbind()
	}
	if !want.On {
		return client.ShortcutState{}
	}
	safe, err1 := local.ParseKeys(want.Safe)
	back, err2 := local.ParseKeys(want.Back)
	if err1 != nil || err2 != nil {
		return client.ShortcutState{State: client.ShortcutsRefused}
	}
	return a.binder.bind(safe, back, func(what string) { go a.copyNow(what) })
}
