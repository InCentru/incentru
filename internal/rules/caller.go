// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"context"
	"slices"
)

// Caller is who asks for something. The zero Caller is nobody.
type Caller struct {
	// Person is the id of a person of the rules document, or "".
	Person string `json:"person,omitempty"`
	// Itself is incentru's own work, such as refreshing the index: it reads every system and
	// changes none.
	Itself bool `json:"itself,omitempty"`
	// Machine is a command somebody typed on the machine. Whoever has its files has the machine,
	// so the rules don't narrow it.
	Machine bool `json:"machine,omitempty"`
}

type (
	callerKey struct{}
	okKey     struct{}
	partKey   struct{}
)

// As returns ctx for work a person asked for. An empty person is nobody.
func As(ctx context.Context, person string) context.Context {
	return context.WithValue(ctx, callerKey{}, Caller{Person: person})
}

// Itself returns ctx for incentru's own work, which nobody asked for and whose results are given to
// nobody without asking the rules again.
func Itself(ctx context.Context) context.Context {
	return context.WithValue(ctx, callerKey{}, Caller{Itself: true})
}

// OnMachine returns ctx for a command somebody typed on the machine.
func OnMachine(ctx context.Context) context.Context { return For(ctx, Caller{Machine: true}) }

// For returns ctx for work c asked for, such as a run that goes on later.
func For(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// From returns who asks in ctx: nobody when ctx doesn't say.
func From(ctx context.Context) Caller {
	c, _ := ctx.Value(callerKey{}).(Caller)
	return c
}

// WithOK returns ctx for a change these people gave their OK for. Whether they may give it is
// asked when the change runs.
func WithOK(ctx context.Context, people ...string) context.Context {
	return context.WithValue(ctx, okKey{}, slices.Concat(okFrom(ctx), people))
}

// OKs are the people who gave their OK in ctx.
func OKs(ctx context.Context) []string { return slices.Clone(okFrom(ctx)) }

func okFrom(ctx context.Context) []string {
	p, _ := ctx.Value(okKey{}).([]string)
	return p
}

// Part is why a call runs that is not itself what the person asked for.
type Part struct {
	// Action is the key of the action the call belongs to.
	Action string
	// Undo says the call undoes Action; otherwise it reads what Action is about to change.
	Undo bool
}

// PreviewOf returns ctx for a read that shows what action is about to change.
func PreviewOf(ctx context.Context, action string) context.Context {
	return context.WithValue(ctx, partKey{}, Part{Action: action})
}

// UndoOf returns ctx for a call that undoes action.
func UndoOf(ctx context.Context, action string) context.Context {
	return context.WithValue(ctx, partKey{}, Part{Action: action, Undo: true})
}

// PartFrom returns the action the call in ctx belongs to, if it belongs to one.
func PartFrom(ctx context.Context) (Part, bool) {
	p, ok := ctx.Value(partKey{}).(Part)
	return p, ok
}
