// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/fileutil"
)

// MaxClientName is the longest a client's name may be, in characters.
const MaxClientName = 80

// The errors about clients.
var (
	ErrNoClient     = errors.New("there is no such client")
	ErrClientExists = errors.New("there is a client with that name already")
)

// Customer is somebody the owner of this incentru looks after systems for. People read "client";
// the type is called Customer because the Client is the app.
type Customer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Emails are where the client's own reports go.
	Emails []string `json:"emails,omitempty"`
}

// Client returns the client with id.
func (d Data) Client(id string) (Customer, bool) {
	if i := d.clientIndex(id); i >= 0 {
		return d.Clients[i], true
	}
	return Customer{}, false
}

func (d Data) clientIndex(id string) int {
	return slices.IndexFunc(d.Clients, func(c Customer) bool { return id != "" && c.ID == id })
}

// ClientByName returns the client called name, whatever its capitals.
func (d Data) ClientByName(name string) (Customer, bool) {
	name = cleanClientName(name)
	for _, c := range d.Clients {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return Customer{}, false
}

// ClientName is the name of the client the connection is under, or "".
func (d Data) ClientName(c Connection) string {
	k, _ := d.Client(c.Client)
	return k.Name
}

// ClientConns are the ids of the connections under the client with id.
func (d Data) ClientConns(id string) []string {
	out := []string{}
	for _, c := range d.Connections {
		if id != "" && c.Client == id {
			out = append(out, c.ID)
		}
	}
	return out
}

// AddClient adds a client called name.
func (d *Data) AddClient(name string, emails []string) (Customer, error) {
	c := Customer{ID: newClientID()}
	d.Clients = append(d.Clients, c)
	c, err := d.SetClient(c.ID, name, emails)
	if err != nil {
		d.Clients = d.Clients[:len(d.Clients)-1]
	}
	return c, err
}

// SetClient gives the client with id a name and the addresses its reports go to.
func (d *Data) SetClient(id, name string, emails []string) (Customer, error) {
	i := d.clientIndex(id)
	if i < 0 {
		return Customer{}, ErrNoClient
	}
	name = cleanClientName(name)
	if !ValidClientName(name) {
		return Customer{}, fmt.Errorf("a client's name has 1 to %d characters", MaxClientName)
	}
	if other, ok := d.ClientByName(name); ok && other.ID != id {
		return Customer{}, ErrClientExists
	}
	list, err := CleanEmails(emails)
	if err != nil {
		return Customer{}, err
	}
	d.Clients[i].Name, d.Clients[i].Emails = name, list
	return d.Clients[i], nil
}

// RemoveClient removes the client with id. Its systems stay, under no client.
func (d *Data) RemoveClient(id string) error {
	i := d.clientIndex(id)
	if i < 0 {
		return ErrNoClient
	}
	d.Clients = slices.Delete(d.Clients, i, i+1)
	for j := range d.Connections {
		if d.Connections[j].Client == id {
			d.Connections[j].Client = ""
		}
	}
	return nil
}

// ValidClientName says whether a client can have the name.
func ValidClientName(name string) bool {
	n := utf8.RuneCountInString(cleanClientName(name))
	return n > 0 && n <= MaxClientName
}

// SortedClients are the clients by name.
func (d Data) SortedClients() []Customer {
	return slices.SortedFunc(slices.Values(d.Clients), func(a, b Customer) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
}

// cleanClientName is name on one line, with single spaces.
func cleanClientName(name string) string { return strings.Join(strings.Fields(name), " ") }

// EmailError is an address that is not an email address.
type EmailError struct{ Address string }

func (e EmailError) Error() string { return fmt.Sprintf("%q is not an email address", e.Address) }

// CleanEmails returns the email addresses in list, each once and without spaces around it, or an
// EmailError for one that is not an address.
func CleanEmails(list []string) ([]string, error) {
	var out []string
	for _, a := range list {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		if p, err := mail.ParseAddress(a); err != nil || p.Address != a {
			return nil, EmailError{a}
		}
		if !slices.ContainsFunc(out, func(b string) bool { return strings.EqualFold(a, b) }) {
			out = append(out, a)
		}
	}
	return out, nil
}

func newClientID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return "client-" + hex.EncodeToString(b)
}

// Change loads the store, lets do change it and saves it, while no other Change runs. When do
// returns an error nothing is saved.
func (s *Store) Change(do func(d *Data) error) error {
	unlock, err := fileutil.Lock(filepath.Join(s.dir, LockFile))
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.Load()
	if err != nil {
		return err
	}
	if err := do(&d); err != nil {
		return err
	}
	return s.Save(d)
}
