// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"unicode/utf8"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/reveal"
)

// sizes counts, in characters, a session's texts that no kept line holds yet. Requests are
// handled one at a time, so it needs no lock.
type sizes struct {
	// read is what calls read from the systems, sent what the AI tool got as answers, and start
	// what it got of the instructions and the tool list.
	read, sent, start int
	// tools is the size of the longest tool list sent. Sending the list again adds only what it
	// grew by.
	tools int
	// kept says a line has the size of the current call's answer.
	kept bool
}

func (z *sizes) addStart(text string) { z.start += utf8.RuneCountInString(text) }

// addTools counts what a model reads of a tool list: names, descriptions and inputs.
func (z *sizes) addTools(list []map[string]any) {
	n := 0
	for _, t := range list {
		n += utf8.RuneCountInString(compactJSON(map[string]any{
			"name": t["name"], "description": t["description"], "inputSchema": t["inputSchema"]}))
	}
	if n > z.tools {
		z.start += n - z.tools
		z.tools = n
	}
}

// addRead counts what task t, a call of the AI tool, read from a system. A dry run reads nothing
// the AI tool asked for.
func (z *sizes) addRead(t *agentv2.Task, r *agentv2.Result, detail string) {
	if t.GetDryRun() {
		return
	}
	if ok := r.GetSucceeded(); ok != nil {
		z.read += utf8.RuneCount(ok.GetOutputJson())
		return
	}
	z.read += utf8.RuneCountInString(detail) + utf8.RuneCount(r.GetFailed().GetOutputJson())
}

// addAnswer counts a call's answer as the AI tool gets it.
func (z *sizes) addAnswer(out any, err error) {
	if err != nil {
		z.sent += utf8.RuneCountInString(err.Error())
		return
	}
	m, _ := out.(map[string]any)
	content, _ := m["content"].([]map[string]any)
	for _, part := range content {
		text, _ := part["text"].(string)
		z.sent += utf8.RuneCountInString(text)
	}
}

// addLine keeps l with the sizes since the line before, the call's own answer and the link that
// follows it included.
func (s *server) addLine(l reveal.Line, answer map[string]any, callErr error, link string) (int, error) {
	z := s.sizes
	z.addAnswer(answer, callErr)
	l.ReadChars, l.SentChars, l.StartChars = z.read, z.sent+utf8.RuneCountInString(link), z.start
	n, err := s.cfg.Reveal.Add(l)
	if err == nil {
		s.sizes = sizes{tools: z.tools, kept: true}
	}
	return n, err
}
