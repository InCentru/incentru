// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
)

// ReadWatches checks the watches chosen for a step, as of the time the plan was made. The warnings
// name the systems that had nothing to look at yet.
type ReadWatches func(context.Context, By, time.Time) (findings []any, warnings []i18n.Msg, err error)

// WatchTitle is what a step that checks watches is called.
func WatchTitle() i18n.Msg { return i18n.F("Check your systems") }

// WatchWords say what a step looks for, one for each topic. A topic nobody described is told by its key.
func WatchWords(words contract.Words, topics []string) []i18n.Msg {
	out := make([]i18n.Msg, len(topics))
	for i, topic := range topics {
		if title := words.WatchTitle(topic); title != "" {
			out[i] = i18n.F(title)
		} else {
			out[i] = i18n.V(preview.Humanize(topic))
		}
	}
	return out
}

func watchShape() *Shape {
	item := &Shape{Fields: map[string]*Shape{
		"watch": {}, "topic": {}, "system": {}, "says": {}, "count": {Number: true},
		"items": {Items: &Shape{Open: true}},
	}}
	return listShape(contract.OwnList{}, item, nil)
}

func (s *System) checkWatches(ctx context.Context, e *Engine, sc scope, read ReadWatches) {
	p := sc.p
	if s.judge(e, sc, p.Created) {
		s.Blocked = note(i18n.F("The condition of a check has to be known before anything changes."))
	}
	if s.LeftOut != nil {
		return
	}
	var out both
	if s.Blocked == nil {
		findings, warnings, err := read(ctx, p.req.By, p.Created)
		if err != nil {
			s.Blocked = msgOf(err)
		} else {
			rows := make([]both, len(findings))
			for i, f := range findings {
				rows[i] = both{f, findingSeen(f)}
			}
			out, s.warn = listOut(rows), warnings
		}
	}
	s.listResult(s.Steps[0], out, sc, p.Created)
}

// findingSeen is the copy of a finding that may be seen: only what it is about. Its other fields can
// combine values from several systems, so no one system's visibility settings can make them safe to show.
func findingSeen(f any) any {
	m, ok := f.(map[string]any)
	if !ok {
		return hidden{}
	}
	seen := make(map[string]any, len(m))
	for k := range m {
		seen[k] = hidden{}
	}
	seen["topic"] = m["topic"]
	return seen
}
