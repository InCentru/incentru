// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/contract"
)

// MessageOps are what the Client asks of the messages tasks send.
type MessageOps interface {
	// SaveMessage changes one message of a task that is kept, or adds it. seen, when set, is the
	// Messages of the task the change was made to: it is refused when they changed meanwhile.
	SaveMessage(ctx context.Context, task, key string, m contract.OwnMessage, seen *string) (OwnTask, error)
	// MessageVersions are the earlier versions of the message, the newest first.
	MessageVersions(ctx context.Context, task, key string) ([]MessageVersion, error)
	// RestoreMessage makes the message what it was in the version of that time again.
	RestoreMessage(ctx context.Context, task, key string, at time.Time) (OwnTask, error)
	// LookMessage shows the message as the task would send it now. It only reads.
	LookMessage(ctx context.Context, ask MessageAsk) (MessageLook, error)
	// TestMessage sends what LookMessage shows to whoever with says, and to nobody else.
	TestMessage(ctx context.Context, ask MessageAsk, with map[string]any) (MessageLook, error)
	// WaitingMessages are the messages kept for the person's OK, the oldest first.
	WaitingMessages(ctx context.Context) ([]WaitingMessage, error)
	// SendMessages sends those with the ids, or all that wait when all is set. One message is sent before
	// it answers, several after. again sends one that may have been sent already.
	SendMessages(ctx context.Context, ids []string, all, again bool) ([]WaitingMessage, error)
	// DropMessages takes messages out without sending them.
	DropMessages(ctx context.Context, ids []string) ([]WaitingMessage, error)
}

// MessageVersion is a message as it was until At, when By changed it: the id of a person, the name of an AI
// tool, or "".
type MessageVersion struct {
	At      time.Time           `json:"at"`
	By      string              `json:"by,omitempty"`
	Message contract.OwnMessage `json:"message"`
}

// MessageAsk asks for a message of a task as the task would send it. The task need not be kept yet.
type MessageAsk struct {
	Task    contract.OwnTask `json:"task"`
	Message string           `json:"message"`
	// Step is the step that sends it, or "" for the first that does.
	Step string `json:"step"`
	// N is the number of the thing it is for, from 1, when the step runs for each one in a list.
	N int `json:"n"`
	// Language is the one to show, or "" for the one the task would choose.
	Language string            `json:"language"`
	Inputs   map[string]any    `json:"inputs"`
	Tables   map[string]string `json:"tables"`
}

// MessageLook is a message as the task would send it. A password in it is shown as dots.
type MessageLook struct {
	// Name is what the thing it is for is called, N its number and Of how many there are, 0 when the step
	// runs once.
	Name     string `json:"name,omitempty"`
	N        int    `json:"n"`
	Of       int    `json:"of"`
	Language string `json:"language,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Text     string `json:"text"`
	HTML     string `json:"html,omitempty"`
	// Hides says a password is shown as dots, LeftOut why this one would not be sent, and Note why there
	// is nothing to see.
	Hides   bool   `json:"hides,omitempty"`
	LeftOut string `json:"left_out,omitempty"`
	Note    string `json:"note,omitempty"`
	// Asks are the details a test needs from the person, such as the address it goes to.
	Asks []MessageDetail `json:"asks"`
	// Run is the run that sent the test.
	Run string `json:"run,omitempty"`
}

// MessageDetail is a detail of the action that sends the message, with the person's own address or
// channel as Preset when it is known.
type MessageDetail struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
	Preset   string `json:"preset,omitempty"`
}

// WaitingMessage is a message a task made that is sent only once the person says so.
type WaitingMessage struct {
	ID string `json:"id"`
	// Task, Title and Run are the task that made it, Step the title of its step, Message what the person
	// calls the message and Thing whom or what it is for.
	Task    string `json:"task"`
	Title   string `json:"title"`
	Run     string `json:"run"`
	Step    string `json:"step"`
	Message string `json:"message"`
	Thing   string `json:"thing,omitempty"`
	System  string `json:"system"`
	// Details are what is sent, as it is.
	Details []TaskDetail `json:"details"`
	At      time.Time    `json:"at"`
	// Until is when it is taken out unsent.
	Until time.Time `json:"until"`
	// State is "", "sending" or "unclear": incentru stopped while it was sent, so it may have gone. Why
	// says why it could not be sent.
	State string `json:"state,omitempty"`
	Why   string `json:"why,omitempty"`
}

func (s *Server) messageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/own-tasks/{id}/messages/{key}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Message  contract.OwnMessage `json:"message"`
			Messages *string             `json:"messages"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTask, error) {
			return s.ops.SaveMessage(r.Context(), r.PathValue("id"), r.PathValue("key"), in.Message, in.Messages)
		}))
	})
	mux.HandleFunc("GET /api/own-tasks/{id}/messages/{key}/versions", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]MessageVersion, error) {
			return s.ops.MessageVersions(r.Context(), r.PathValue("id"), r.PathValue("key"))
		}))
	})
	mux.HandleFunc("POST /api/own-tasks/{id}/messages/{key}/restore", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			At time.Time `json:"at"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTask, error) {
			return s.ops.RestoreMessage(r.Context(), r.PathValue("id"), r.PathValue("key"), in.At)
		}))
	})
	mux.HandleFunc("POST /api/messages/look", func(w http.ResponseWriter, r *http.Request) {
		var in MessageAsk
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (MessageLook, error) { return s.ops.LookMessage(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/messages/test", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			MessageAsk
			With map[string]any `json:"with"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (MessageLook, error) { return s.ops.TestMessage(r.Context(), in.MessageAsk, in.With) }))
	})
	mux.HandleFunc("GET /api/messages/waiting", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]WaitingMessage, error) { return s.ops.WaitingMessages(r.Context()) }))
	})
	mux.HandleFunc("POST /api/messages/waiting/send", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs   []string `json:"ids"`
			All   bool     `json:"all"`
			Again bool     `json:"again"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() ([]WaitingMessage, error) { return s.ops.SendMessages(r.Context(), in.IDs, in.All, in.Again) }))
	})
	mux.HandleFunc("POST /api/messages/waiting/drop", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string `json:"ids"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() ([]WaitingMessage, error) { return s.ops.DropMessages(r.Context(), in.IDs) }))
	})
}
