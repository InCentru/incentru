// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"net/http"

	"github.com/InCentru/incentru/internal/aisignin"
	"github.com/InCentru/incentru/internal/pairing"
)

type aiProvider interface {
	AIAddress() (string, *aisignin.Server)
	AppsChanged()
}

func (s *Server) aiRoutes(mux *http.ServeMux) {
	handle := func(w http.ResponseWriter, r *http.Request) {
		app, ok := pairing.AppOf(r)
		service, has := s.ops.(aiProvider)
		if !ok || app.ApprovesOnly() || !has {
			w.WriteHeader(403)
			return
		}
		url, owner := service.AIAddress()
		if r.Method == "GET" {
			v := map[string]any{"url": url, "owner": owner != nil}
			if owner != nil {
				v["tools"] = owner.Tools()
			}
			reply(w, v)
			return
		}
		if owner == nil {
			w.WriteHeader(403)
			return
		}
		if r.Method == "POST" {
			code := owner.Code(app.Fingerprint)
			if code == "" {
				w.WriteHeader(403)
				return
			}
			reply(w, map[string]string{"code": code})
			return
		}
		if err := owner.Disconnect(r.PathValue("id")); err != nil {
			w.WriteHeader(500)
			return
		}
		reply(w, struct{}{})
	}
	mux.HandleFunc("GET /api/ai-address", handle)
	mux.HandleFunc("POST /api/ai-address/code", handle)
	mux.HandleFunc("DELETE /api/ai-address/tools/{id}", handle)
}
