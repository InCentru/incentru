// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"math"
	"unicode/utf8"
)

// Kind is a kind of text. Each kind has its own number of characters per token.
type Kind string

const (
	Notes        Kind = "notes"        // sentences: instructions, notes about the systems, messages
	Definitions  Kind = "definitions"  // tool definitions
	Guides       Kind = "guides"       // the lists of connections and tasks incentru answers with
	Calls        Kind = "calls"        // what the model writes to call a tool: arguments, commands, scripts
	Results      Kind = "results"      // what the systems answer
	Placeholders Kind = "placeholders" // what incentru answers, with placeholders
)

// charsPerToken is how many characters make one token, by kind of text. It is an estimate: measured
// on 2026-12-23 with Claude Sonnet 5.6, by sending this benchmark's own texts of each kind to the
// model and reading the token count it reported, less that of an empty session. Other models cut
// text differently. Run with -texts to get the texts and measure again; for the definitions, compare
// a session that has incentru's tools with one that has none.
var charsPerToken = map[Kind]float64{
	Notes:        2.27,
	Definitions:  2.72,
	Guides:       2.58,
	Calls:        1.92,
	Results:      2.05,
	Placeholders: 2.27,
}

// Piece is one text that enters or leaves the model.
type Piece struct {
	Kind  Kind   `json:"kind"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

// Turn is one request to the model that ends in tool calls or a question to the user: what the model
// writes, then what comes back.
type Turn struct {
	Written []Piece `json:"written"`
	Read    []Piece `json:"read"`
}

// Session is one conversation: what the model has at the start, then its turns. The request for
// the final answer follows the last turn and is counted, but the answer is not.
type Session struct {
	Start []Piece `json:"start"`
	Turns []Turn  `json:"turns"`
}

// Amount is an amount of text.
type Amount struct {
	Chars  int     `json:"chars"`
	Tokens float64 `json:"tokens"`
}

func (a Amount) plus(b Amount) Amount { return Amount{a.Chars + b.Chars, a.Tokens + b.Tokens} }

func (a Amount) times(n int) Amount { return Amount{a.Chars * n, a.Tokens * float64(n)} }

func amount(pieces ...Piece) Amount {
	var a Amount
	for _, p := range pieces {
		n := utf8.RuneCountInString(p.Text)
		a = a.plus(Amount{n, float64(n) / charsPerToken[p.Kind]})
	}
	return a
}

// Count is what a session costs.
type Count struct {
	Start    Amount `json:"start"`     // definitions, instructions and notes
	Written  Amount `json:"written"`   // calls, commands and messages
	Read     Amount `json:"read"`      // results
	New      Amount `json:"new"`       // the three together: each text once
	AllTurns Amount `json:"all_turns"` // what the model reads over every request, and what it writes
	Requests int    `json:"requests"`  // requests to the model, the final answer's included
	Calls    int    `json:"calls"`     // tool calls
}

// Count adds the session up. Every request sends the whole conversation so far again, so a text
// counts once in New, and in AllTurns once for each request that reads it.
func (s Session) Count() Count {
	c := Count{Start: amount(s.Start...), Requests: len(s.Turns) + 1}
	context := c.Start
	c.AllTurns = context
	for _, t := range s.Turns {
		written, read := amount(t.Written...), amount(t.Read...)
		c.Written, c.Read = c.Written.plus(written), c.Read.plus(read)
		for _, p := range t.Written {
			if p.Kind == Calls {
				c.Calls++
			}
		}
		context = context.plus(written).plus(read)
		c.AllTurns = c.AllTurns.plus(written).plus(context)
	}
	c.New = c.Start.plus(c.Written).plus(c.Read)
	return c
}

// times is the count of n sessions like this one, each starting afresh.
func (c Count) times(n int) Count {
	return Count{c.Start.times(n), c.Written.times(n), c.Read.times(n), c.New.times(n), c.AllTurns.times(n),
		c.Requests * n, c.Calls * n}
}

// roundTokens keeps two significant digits: an estimate has no more.
func roundTokens(t float64) int {
	if t < 1 {
		return 0
	}
	unit := math.Pow(10, math.Floor(math.Log10(t))-1)
	return int(math.Round(t/unit) * unit)
}
