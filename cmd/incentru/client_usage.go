// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/aiusage"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/reveal"
)

func (o *nodeOps) AIUsage(context.Context) (*client.AIUsage, error) {
	if !activity.UsedByAI(o.directory) {
		return nil, nil
	}
	te, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	re, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	runs, err := te.Runs()
	if err != nil {
		return nil, err
	}
	u := aiusage.Count(runs, re.Runs(""), time.Now())
	if u.Tasks+u.Routines == 0 {
		return nil, nil
	}
	return &client.AIUsage{Days: aiusage.Days, Tasks: u.Tasks, Routines: u.Routines, Tokens: u.Tokens,
		PerJob: aiusage.TokensPerJob}, nil
}

// sessionText is the text a session's calls read from the systems and the text that reached the AI
// tool. It is nil unless all of the session is kept with its sizes and less reached the AI tool
// than was read.
func sessionText(lines []reveal.Line) *client.SessionText {
	if len(lines) == 0 || lines[0].N != 1 || lines[0].StartChars == 0 {
		return nil
	}
	var read, sent, start int
	for i, l := range lines {
		if l.N != i+1 {
			return nil
		}
		read += l.ReadChars
		sent += l.SentChars
		start += l.StartChars
	}
	t := client.SessionText{Read: aiusage.RoundDown(read), Sent: aiusage.RoundUp(sent + start), Start: aiusage.RoundUp(start)}
	if t.Sent >= t.Read {
		return nil
	}
	return &t
}
