// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"
)

// Limits of the copies routes.
const (
	// MaxCopyText is the most text a safe copy or a reply is made from.
	MaxCopyText = 1 << 20
	// maxCopyFile is the largest request that carries a file to open: 20 MB, written as base64.
	maxCopyFile = 28 << 20
	// maxCopyTextBody is the largest request that carries a text.
	maxCopyTextBody = 2 << 20
	// maxWordsBody is the largest request that carries the owner's own words.
	maxWordsBody = 512 << 10
)

// CopySource names what a copy is made of: one of a person, a thing, a search or a list a
// routine wrote.
type CopySource struct {
	Person string    `json:"person,omitempty"`
	Thing  string    `json:"thing,omitempty"`
	Find   *CopyFind `json:"find,omitempty"`
	List   string    `json:"list,omitempty"`
	// Report is the plan a report's page was made from.
	Report string `json:"report,omitempty"`
	// Review is an access review, and Access the table of who has access as the query picks it.
	Review string             `json:"review,omitempty"`
	Access *PeopleAccessQuery `json:"access,omitempty"`
	// CheckUp is a check-up.
	CheckUp string `json:"check_up,omitempty"`
}

// CopyFind is a search as the Find page makes it. With People, it is those people, by id, and
// nothing else.
type CopyFind struct {
	Q       string   `json:"q"`
	Kinds   []string `json:"kinds,omitempty"`
	Systems []string `json:"systems,omitempty"`
	People  []string `json:"people,omitempty"`
}

// CopyCount is how many details of one kind a copy replaces, in words such as "2 names".
type CopyCount struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	Words string `json:"words"`
}

// CopyTable is a few rows of a copy, or a whole section of one.
type CopyTable struct {
	Title   string     `json:"title,omitempty"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

// CopyPreview tells what a copy will replace before it is saved.
type CopyPreview struct {
	// Title is the copy's title as it will read, with its stand-ins.
	Title    string      `json:"title"`
	Replaced []CopyCount `json:"replaced"`
	// LeftOut and Kept are the labels of the fields left out and of those kept as they are.
	LeftOut []string  `json:"left_out"`
	Kept    []string  `json:"kept"`
	Sample  CopyTable `json:"sample"`
}

// CopyFile is a file to save: its name, its media type and its bytes as base64.
type CopyFile struct {
	Copy string `json:"copy,omitempty"`
	Name string `json:"name"`
	Type string `json:"type"`
	Data string `json:"data"`
}

// CopySave asks for a copy of source in format.
type CopySave struct {
	Source CopySource `json:"source"`
	Format string     `json:"format"`
	// Names keeps people's names in the file. Only Review, Access and CheckUp can have them, and
	// nothing of the file is kept.
	Names bool `json:"names,omitempty"`
}

// CopySummary is a copy kept on this computer. Its title is real: it is shown only here.
type CopySummary struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	Kind     string      `json:"kind"`
	Format   string      `json:"format,omitempty"`
	Made     time.Time   `json:"made"`
	Replaced []CopyCount `json:"replaced"`
}

// SafeText is a text with people's details replaced.
type SafeText struct {
	Copy     string      `json:"copy"`
	Text     string      `json:"text"`
	Replaced []CopyCount `json:"replaced"`
}

// NamesBackAsk is a reply in which to put the names back, from copy, or else from the copy that
// holds its stand-ins.
type NamesBackAsk struct {
	Text string `json:"text"`
	Copy string `json:"copy,omitempty"`
}

// NamesBack is a reply with the names put back. Unknown lists its stand-ins the copy does not
// hold.
type NamesBack struct {
	Copy    string   `json:"copy"`
	Text    string   `json:"text"`
	Filled  int      `json:"filled"`
	Unknown []string `json:"unknown"`
}

// CopyOpenAsk is a file to open: its name and its bytes as base64. File asks for the file again
// with the names put back.
type CopyOpenAsk struct {
	Name string `json:"name"`
	Data string `json:"data"`
	File bool   `json:"file,omitempty"`
}

// CopyOpened is a file of a copy with the names put back.
type CopyOpened struct {
	Copy     string      `json:"copy"`
	Title    string      `json:"title"`
	Sections []CopyTable `json:"sections"`
	Filled   int         `json:"filled"`
	Unknown  []string    `json:"unknown"`
	// File is the file with the names put back, when asked for.
	File *CopyFile `json:"file,omitempty"`
}

// CopyOps make copies of lists, pages and texts with people's details replaced, and put the
// names back. What each stand-in stands for stays on this computer.
type CopyOps interface {
	PreviewCopy(ctx context.Context, src CopySource) (CopyPreview, error)
	SaveCopy(ctx context.Context, save CopySave) (CopyFile, error)
	Copies(ctx context.Context) ([]CopySummary, error)
	ForgetCopy(ctx context.Context, id string) error
	SafeText(ctx context.Context, text string) (SafeText, error)
	NamesBack(ctx context.Context, ask NamesBackAsk) (NamesBack, error)
	OpenCopy(ctx context.Context, ask CopyOpenAsk) (CopyOpened, error)
}

func (s *Server) copyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/copies/preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Source CopySource `json:"source"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (CopyPreview, error) { return s.ops.PreviewCopy(r.Context(), in.Source) }))
	})
	mux.HandleFunc("POST /api/copies", func(w http.ResponseWriter, r *http.Request) {
		var in CopySave
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (CopyFile, error) { return s.ops.SaveCopy(r.Context(), in) }))
	})
	mux.HandleFunc("GET /api/copies", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]CopySummary, error) { return s.ops.Copies(r.Context()) }))
	})
	mux.HandleFunc("DELETE /api/copies/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (map[string]bool, error) {
			return map[string]bool{"forgotten": true}, s.ops.ForgetCopy(r.Context(), r.PathValue("id"))
		}))
	})
	mux.HandleFunc("POST /api/copies/text", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if !decode(w, r, &in) {
			return
		}
		if len(in.Text) > MaxCopyText {
			fail(w, http.StatusRequestEntityTooLarge, "The text is too long. Paste at most 1 MB at a time.")
			return
		}
		answer(w, s, call(func() (SafeText, error) { return s.ops.SafeText(r.Context(), in.Text) }))
	})
	mux.HandleFunc("POST /api/copies/names-back", func(w http.ResponseWriter, r *http.Request) {
		var in NamesBackAsk
		if !decode(w, r, &in) {
			return
		}
		if len(in.Text) > MaxCopyText {
			fail(w, http.StatusRequestEntityTooLarge, "The text is too long. Paste at most 1 MB at a time.")
			return
		}
		answer(w, s, call(func() (NamesBack, error) { return s.ops.NamesBack(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/copies/open", func(w http.ResponseWriter, r *http.Request) {
		var in CopyOpenAsk
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (CopyOpened, error) { return s.ops.OpenCopy(r.Context(), in) }))
	})
}
