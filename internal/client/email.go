// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"sync"

	"github.com/InCentru/incentru/internal/mailfind"
)

// EmailOps set up email from an address and its password.
type EmailOps interface {
	// FindEmail says which servers send and read the mail of an address, and what its provider
	// asks of programs.
	FindEmail(ctx context.Context, address string) (EmailFound, error)
	// CheckEmail signs in as in asks, and saves nothing.
	CheckEmail(ctx context.Context, in EmailEdit) (EmailChecked, error)
	// AddEmail saves the connections in asks for and sends a test email to the address. When
	// that email cannot be sent, nothing stays saved.
	AddEmail(ctx context.Context, in EmailEdit) (EmailAdded, error)
}

// EmailFound is what is known of an address.
type EmailFound struct {
	Address string `json:"address"`
	// Way is how a program gets in: one of mailfind's ways.
	Way      string           `json:"way"`
	Provider string           `json:"provider,omitempty"`
	Send     *mailfind.Server `json:"send,omitempty"`
	Read     *mailfind.Server `json:"read,omitempty"`
	// Elsewhere says that the person must confirm the provider before typing a password.
	Elsewhere bool     `json:"elsewhere,omitempty"`
	Page      string   `json:"page,omitempty"`
	Steps     []string `json:"steps,omitempty"`
	Note      string   `json:"note,omitempty"`
	// Through is the connection there is that can send the address's mail without a password, and
	// Connect the system to add for that.
	Through *ReachCandidate `json:"through,omitempty"`
	Connect *EmailConnect   `json:"connect,omitempty"`
	// Have and HaveRead name the connections that already send and read this address.
	Have     string `json:"have,omitempty"`
	HaveRead string `json:"have_read,omitempty"`
	// Told says that messages reach the person by email already.
	Told bool `json:"told,omitempty"`
}

// EmailConnect is a system that can send mail once it is added.
type EmailConnect struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	// Here says that its integration is on this computer.
	Here bool `json:"here,omitempty"`
}

// EmailEdit is an address to set up. The servers are the ones the person was shown.
type EmailEdit struct {
	Address  string `json:"address"`
	Password string `json:"password"`
	// Send and Read are the servers to set up; nil leaves that out.
	Send *mailfind.Server `json:"send"`
	Read *mailfind.Server `json:"read"`
	// Tell also sends the person incentru's messages at this address.
	Tell bool `json:"tell"`
}

// EmailProblem is why something did not work and what to do, with the provider's page for it.
type EmailProblem struct {
	Title string `json:"title"`
	Fix   string `json:"fix,omitempty"`
	Page  string `json:"page,omitempty"`
	// Detail is the technical text behind it, or "".
	Detail string `json:"detail,omitempty"`
}

// EmailChecked is how signing in went. ReadProblem is set when sending works and reading does not.
type EmailChecked struct {
	Problem, ReadProblem *EmailProblem
}

// EmailAdded is what was set up: the names of the connections and where the test email went.
// Nothing was when Problem is set.
type EmailAdded struct {
	Send        string        `json:"send,omitempty"`
	Read        string        `json:"read,omitempty"`
	SentTo      string        `json:"sent_to,omitempty"`
	Told        bool          `json:"told,omitempty"`
	Problem     *EmailProblem `json:"problem,omitempty"`
	ReadProblem *EmailProblem `json:"read_problem,omitempty"`
}

// SetUpEmail signs in, and then saves and tests what works while it holds saving. Signing in can
// take long, so it does not hold up other changes.
func SetUpEmail(ctx context.Context, ops EmailOps, saving sync.Locker, in EmailEdit) (EmailAdded, error) {
	checked, err := ops.CheckEmail(ctx, in)
	if err != nil || checked.Problem != nil {
		return EmailAdded{Problem: checked.Problem}, err
	}
	if checked.ReadProblem != nil {
		in.Read = nil
	}
	saving.Lock()
	defer saving.Unlock()
	out, err := ops.AddEmail(ctx, in)
	if err == nil && out.Problem == nil && checked.ReadProblem != nil {
		out.ReadProblem = checked.ReadProblem
	}
	return out, err
}

func (s *Server) emailRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/email/find", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Address string `json:"address"`
		}
		if decode(w, r, &in) {
			answer(w, s, call(func() (EmailFound, error) { return s.ops.FindEmail(r.Context(), in.Address) }))
		}
	})
	mux.HandleFunc("POST /api/email/add", func(w http.ResponseWriter, r *http.Request) {
		var in EmailEdit
		if decode(w, r, &in) {
			answer(w, s, call(func() (EmailAdded, error) { return SetUpEmail(r.Context(), s.ops, &s.write, in) }))
		}
	})
}
