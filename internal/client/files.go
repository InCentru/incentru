// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"
)

// FilesView is the files AI tools can work with, and the systems their values can go to.
type FilesView struct {
	Files   []GivenFile `json:"files"`
	Systems []string    `json:"systems"`
}

// GivenFile is a file AI tools can work with, without a value of it.
type GivenFile struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Rows    int       `json:"rows"`
	Expires time.Time `json:"expires"`
	// ByAI says an AI tool saved it.
	ByAI bool `json:"by_ai,omitempty"`
	// Placed says it is from a connection's folder, whose privacy settings count for it.
	Placed bool         `json:"placed,omitempty"`
	Sheets []GivenSheet `json:"sheets"`
	// Systems are the connections its hidden values may be filled in on.
	Systems []string `json:"systems"`
}

// GivenSheet is one table of a file.
type GivenSheet struct {
	Name string `json:"name"`
	Rows int    `json:"rows"`
	// NoHeader says its first row holds data, so its columns are called by their letters.
	NoHeader bool          `json:"no_header,omitempty"`
	Columns  []GivenColumn `json:"columns"`
}

// GivenColumn is what is known of a column. Kind is one of masking.Kinds, and Shown says AI tools read
// its values as they are.
type GivenColumn struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Empty     int    `json:"empty"`
	Different int    `json:"different"`
	Shown     bool   `json:"shown"`
}

// FileAdd is a file to give to AI tools, its bytes as base64. Again is the id of the same file, given
// before, that this one takes the place of.
type FileAdd struct {
	Name     string `json:"name"`
	Data     string `json:"data"`
	NoHeader bool   `json:"no_header,omitempty"`
	Again    string `json:"again,omitempty"`
}

// FileColumnAsk lets AI tools read a column of a file, or hides it from them.
type FileColumnAsk struct {
	Column string `json:"column"`
	Show   bool   `json:"show"`
}

// FileFlowAsk lets a file's values be filled in on a system, or stops that.
type FileFlowAsk struct {
	System string `json:"system"`
	Allow  bool   `json:"allow"`
}

// FileOps keep the files AI tools can work with.
type FileOps interface {
	Files(ctx context.Context) (FilesView, error)
	AddFile(ctx context.Context, add FileAdd) (GivenFile, error)
	RemoveFile(ctx context.Context, id string) error
	ShowFileColumn(ctx context.Context, id string, ask FileColumnAsk) (GivenFile, error)
	AllowFile(ctx context.Context, id string, ask FileFlowAsk) (GivenFile, error)
	SaveFile(ctx context.Context, id, format string) (CopyFile, error)
}

func (s *Server) fileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (FilesView, error) { return s.ops.Files(r.Context()) }))
	})
	mux.HandleFunc("POST /api/files", func(w http.ResponseWriter, r *http.Request) {
		var in FileAdd
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (GivenFile, error) { return s.ops.AddFile(r.Context(), in) }))
	})
	mux.HandleFunc("DELETE /api/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (map[string]bool, error) {
			return map[string]bool{"removed": true}, s.ops.RemoveFile(r.Context(), r.PathValue("id"))
		}))
	})
	mux.HandleFunc("POST /api/files/{id}/column", func(w http.ResponseWriter, r *http.Request) {
		var in FileColumnAsk
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (GivenFile, error) { return s.ops.ShowFileColumn(r.Context(), r.PathValue("id"), in) }))
	})
	mux.HandleFunc("POST /api/files/{id}/flow", func(w http.ResponseWriter, r *http.Request) {
		var in FileFlowAsk
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (GivenFile, error) { return s.ops.AllowFile(r.Context(), r.PathValue("id"), in) }))
	})
	mux.HandleFunc("POST /api/files/{id}/save", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Format string `json:"format"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (CopyFile, error) { return s.ops.SaveFile(r.Context(), r.PathValue("id"), in.Format) }))
	})
}
