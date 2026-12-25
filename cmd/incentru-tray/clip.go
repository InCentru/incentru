// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"errors"
	"log"
	"net/http"

	"github.com/InCentru/incentru/internal/client"
)

// Copying safely from anywhere: the person copies a text in any app, asks here for it to be made
// safe, or for the names to be put back, and pastes. The clipboard is read once each time the
// person asks, and never watched. The Client does the replacing.

// What the person can ask for a text they copied, as --copy names it.
const (
	copySafe = "safe"
	copyBack = "back"
)

var (
	errNoText  = errors.New("the clipboard holds no text")
	errChanged = errors.New("something else was copied meanwhile")
)

// clipboard is the system's clipboard. Only plain text is ever put there: the other forms a
// copy has, such as a web page's, hold the names too.
type clipboard interface {
	// take gives the text the person copied and a mark of that copy. Unless holding is empty,
	// it leaves holding there in the same step, so the text cannot be pasted meanwhile. It fails
	// with errNoText, and then leaves the clipboard as it is.
	take(holding string) (text string, mark uint64, err error)
	// put leaves text in place of the copy with that mark. It fails with errChanged, and changes
	// nothing, when something else was copied since.
	put(mark uint64, text string) error
	// say shows what came of it where the system needs a window for the clipboard, and is false
	// where a notification is to say it.
	say(title, body string) bool
}

// copyNow makes the text the person copied safe, or puts the names back in it, and says what
// it did. A second ask while one is under way does nothing.
func (a *app) copyNow(what string) {
	if a.clip == nil || !a.copying.TryLock() {
		return
	}
	defer a.copying.Unlock()
	title, body := a.copyWith(a.clip, what)
	if !a.clip.say(title, body) {
		a.notify(client.Notice{ID: "copied", Title: title, Body: body, Route: "copy"})
	}
}

// copyWith is copyNow on clip. It gives the words that say what came of it, which never hold
// a word of the text.
func (a *app) copyWith(clip clipboard, what string) (title, body string) {
	holding, path, failed := "", "/api/app/names-back", "back_failed"
	if what == copySafe {
		holding, path, failed = a.text("clip_holding"), "/api/app/copy-safe", "safe_failed"
	}
	text, mark, err := clip.take(holding)
	switch {
	case errors.Is(err, errNoText):
		return "incentru", a.text("clip_no_text")
	case errors.Is(err, errChanged):
		return "incentru", a.text("clip_changed")
	case err != nil:
		log.Printf("the clipboard could not be read: %v", err)
		return "incentru", a.text("clip_unread")
	}
	var out client.Clip
	a.start()
	if _, err = a.waitClient(clientWait); err == nil {
		err = a.ask(http.MethodPost, path, map[string]string{"text": text[:min(len(text), client.MaxCopyText+1)]}, &out, textCall)
	}
	if err == nil && out.Text == "" {
		err = errors.New("the Client gave no text")
	}
	if err == nil && (out.Changed || holding != "") {
		err = clip.put(mark, out.Text)
	}
	if err == nil {
		return out.Title, out.Body
	}
	if errors.Is(err, errChanged) {
		return "incentru", a.text("clip_changed")
	}
	log.Printf("copying safely did not work: %v", err)
	why := ""
	var said clientError
	if errors.As(err, &said) {
		why = said.message
	}
	if holding != "" {
		// What the person copied goes back, and they are told it still holds the names.
		switch err := clip.put(mark, text); {
		case errors.Is(err, errChanged):
			return "incentru", a.text("clip_changed")
		case err != nil:
			return a.text("safe_lost"), why
		}
	}
	return a.text(failed), why
}

// text is one of the app's texts in the owner's language.
func (a *app) text(key string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return label(a.st, key)
}
