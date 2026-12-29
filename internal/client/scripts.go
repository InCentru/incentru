// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"

	"github.com/InCentru/incentru/internal/scripts"
)

// ScriptView is for the local owner. Only Request may go on the clipboard.
type ScriptView struct {
	scripts.Preview
	Request string
	Task    string
}

type ScriptOps interface {
	ReadScript(context.Context, scripts.Source, bool) (ScriptView, error)
	Script(context.Context, string) (ScriptView, error)
	ForgetScript(context.Context, string) error
}

func (s *Server) scriptRoutes(mux *http.ServeMux) {
	read := func(w http.ResponseWriter, r *http.Request, keep bool) {
		var src scripts.Source
		if !decode(w, r, &src) {
			return
		}
		answer(w, s, call(func() (ScriptView, error) { return s.ops.ReadScript(r.Context(), src, keep) }))
	}
	mux.HandleFunc("POST /api/scripts/read", func(w http.ResponseWriter, r *http.Request) { read(w, r, false) })
	mux.HandleFunc("POST /api/scripts", func(w http.ResponseWriter, r *http.Request) { read(w, r, true) })
	mux.HandleFunc("GET /api/scripts/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (ScriptView, error) { return s.ops.Script(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("DELETE /api/scripts/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (map[string]bool, error) {
			return map[string]bool{"forgotten": true}, s.ops.ForgetScript(r.Context(), r.PathValue("id"))
		}))
	})
}
