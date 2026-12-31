// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"
)

// ReachOps are how the person hears from incentru, on this computer and away from it.
type ReachOps interface {
	Reach(ctx context.Context) (ReachView, error)
	SetReach(ctx context.Context, in ReachSettings) (ReachView, error)
	// TestReach sends a message one way at once, whether the way is saved or not.
	TestReach(ctx context.Context, way ReachWay) error
	// ReachPhone gives the topic a phone follows, and makes it, with its way, the first time.
	ReachPhone(ctx context.Context) (ReachPhone, error)
}

// ReachWhen says what is told one way: what can't wait, and the rest.
type ReachWhen struct {
	Urgent bool `json:"urgent"`
	Rest   bool `json:"rest"`
}

// ReachWay is a way to reach the person: "email", "chat" or "phone", through a connection.
type ReachWay struct {
	ID         string   `json:"id,omitempty"`
	Kind       string   `json:"kind"`
	Connection string   `json:"connection"`
	Channel    string   `json:"channel,omitempty"`
	To         []string `json:"to,omitempty"`
	ReachWhen
	// Name is the connection's name, Last when a message last went this way, and Problem why the
	// last try failed. They are only answered.
	Name    string    `json:"name,omitempty"`
	Last    time.Time `json:"last,omitzero"`
	Problem string    `json:"problem,omitempty"`
	// Detail is the technical text behind Problem, or "".
	Detail string `json:"detail,omitempty"`
}

// ReachSettings are how the person wants to be reached. QuietFrom and QuietTo are empty when
// there are no quiet hours.
type ReachSettings struct {
	Here      ReachWhen  `json:"here"`
	Ways      []ReachWay `json:"ways"`
	QuietFrom string     `json:"quiet_from"`
	QuietTo   string     `json:"quiet_to"`
	SummaryAt string     `json:"summary_at"`
}

// ReachView is the settings, whether this computer can show notifications, and the connections
// a way can go through.
type ReachView struct {
	ReachSettings
	Available  bool             `json:"available"`
	Candidates []ReachCandidate `json:"candidates"`
}

// ReachCandidate is a connection messages can go through. Label, Help and Placeholder are the
// words its module has for the channel, room or topic, when it needs one.
type ReachCandidate struct {
	Connection   string `json:"connection"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	NeedsChannel bool   `json:"needs_channel,omitempty"`
	Label        string `json:"label,omitempty"`
	Help         string `json:"help,omitempty"`
	Placeholder  string `json:"placeholder,omitempty"`
}

// ReachPhone is what a phone needs to get the messages: the server and topic to follow in the
// ntfy app, and the link that does it with its QR code.
type ReachPhone struct {
	View   ReachView `json:"view"`
	ID     string    `json:"id"`
	Server string    `json:"server"`
	// Public says the server is ntfy's own, which the app uses unless told otherwise.
	Public bool   `json:"public,omitempty"`
	Topic  string `json:"topic"`
	Link   string `json:"link"`
	QR     string `json:"qr"`
}

func (s *Server) reachRoutes(mux *http.ServeMux) {
	s.emailRoutes(mux)
	mux.HandleFunc("GET /api/settings/reach", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (ReachView, error) { return s.ops.Reach(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/settings/reach", func(w http.ResponseWriter, r *http.Request) {
		var in ReachSettings
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ReachView, error) { return s.ops.SetReach(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/settings/reach/test", func(w http.ResponseWriter, r *http.Request) {
		var in ReachWay
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.TestReach(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/settings/reach/phone", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ReachPhone, error) {
			p, err := s.ops.ReachPhone(r.Context())
			if err == nil {
				p.QR, err = qrDataURL(p.Link)
			}
			return p, err
		}))
	})
}
