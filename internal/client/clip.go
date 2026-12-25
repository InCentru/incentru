// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
)

// Clip is what becomes of a text the person copied, for the incentru app to put in its place
// and to say. Title and Body hold counts only, never a word of the text.
type Clip struct {
	Text  string `json:"text"`
	Title string `json:"title"`
	Body  string `json:"body"`
	// Changed says Text is not the text that was sent.
	Changed bool `json:"changed"`
}

// OwnWords are the owner's own words: names of clients, projects or places that every copy
// replaces.
type OwnWords struct {
	Words []string `json:"words"`
	// Clients is how many clients the owner looks after systems for: their names are replaced too.
	Clients int `json:"clients"`
}

// The states of the shortcuts, as the incentru app reports them.
const (
	ShortcutsOn          = "on"
	ShortcutsTaken       = "taken"       // another app has the keys
	ShortcutsRefused     = "refused"     // the person or the desktop said no
	ShortcutsUnsupported = "unsupported" // this desktop has no way to do it
)

// ShortcutState is what the incentru app reports once it asked the system for the shortcuts.
type ShortcutState struct {
	State string `json:"state"`
	// Safe and Back are the keys as the desktop says them, where it chooses them itself.
	Safe string `json:"shown_safe,omitempty"`
	Back string `json:"shown_back,omitempty"`
}

// ShortcutsView is the shortcuts as set, and what came of them.
type ShortcutsView struct {
	local.Shortcuts
	// ShortcutState is empty until the app has asked the system for the shortcuts as set.
	ShortcutState
}

// ClipOps make what the person copied safe and put the names back in it, for the incentru app.
type ClipOps interface {
	ClipSafe(ctx context.Context, text string) (Clip, error)
	ClipBack(ctx context.Context, text string) (Clip, error)
	OwnWords(ctx context.Context) (OwnWords, error)
	SetOwnWords(ctx context.Context, words []string) (OwnWords, error)
	Shortcuts(ctx context.Context) (ShortcutsView, error)
	SetShortcuts(ctx context.Context, s local.Shortcuts) (ShortcutsView, error)
	// ReportShortcuts keeps what the app says came of the shortcuts.
	ReportShortcuts(ctx context.Context, s ShortcutState) error
}

// ownerLang is the language the owner chose, or English.
func (s *Server) ownerLang(ctx context.Context) string {
	if lang := s.ops.Language(ctx); i18n.IsSupported(lang) {
		return lang
	}
	return i18n.English
}

// forApp serves a route only the incentru app may use, with the launch key, in the owner's
// language.
func (s *Server) forApp(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) {
			fail(w, http.StatusUnauthorized, "This needs the link that opens the Client.")
			return
		}
		lang := s.ownerLang(r.Context())
		h(&langWriter{ResponseWriter: w, lang: lang}, r.WithContext(i18n.WithLang(r.Context(), lang)))
	}
}

func (s *Server) clipRoutes(mux *http.ServeMux) {
	clip := func(do func(context.Context, string) (Clip, error)) http.HandlerFunc {
		return s.forApp(func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Text string `json:"text"`
			}
			if !decode(w, r, &in) {
				return
			}
			if len(in.Text) > MaxCopyText {
				fail(w, http.StatusRequestEntityTooLarge, "The text is too long. Copy at most 1 MB at a time.")
				return
			}
			answer(w, s, call(func() (Clip, error) { return do(r.Context(), in.Text) }))
		})
	}
	mux.HandleFunc("POST /api/app/copy-safe", clip(s.ops.ClipSafe))
	mux.HandleFunc("POST /api/app/names-back", clip(s.ops.ClipBack))
	mux.HandleFunc("POST /api/app/shortcuts", s.forApp(func(w http.ResponseWriter, r *http.Request) {
		var in ShortcutState
		if !decode(w, r, &in) {
			return
		}
		switch in.State {
		case "", ShortcutsOn, ShortcutsTaken, ShortcutsRefused, ShortcutsUnsupported:
		default:
			fail(w, http.StatusBadRequest, "The request could not be read.")
			return
		}
		in.Safe, in.Back = CleanText(in.Safe), CleanText(in.Back)
		answer(w, s, call(func() (map[string]bool, error) {
			return map[string]bool{"kept": true}, s.ops.ReportShortcuts(r.Context(), in)
		}))
	}))
	mux.HandleFunc("GET /api/copies/words", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OwnWords, error) { return s.ops.OwnWords(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/copies/words", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Words []string `json:"words"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (OwnWords, error) { return s.ops.SetOwnWords(r.Context(), in.Words) }))
	})
	mux.HandleFunc("GET /api/machine/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (ShortcutsView, error) { return s.ops.Shortcuts(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/machine/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		var in local.Shortcuts
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ShortcutsView, error) { return s.ops.SetShortcuts(r.Context(), in) }))
	})
}
