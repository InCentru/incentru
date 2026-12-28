// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package pairing

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// AppDir is the folder of the app's state directory where it keeps its key and the servers it
// is paired with.
const AppDir = "servers"

const serversFile = "servers.json"

// PairedServer is a server the app is paired with.
type PairedServer struct {
	// ID names the server in the app's addresses: the start of its fingerprint.
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Address     string    `json:"address"`
	Fingerprint string    `json:"fingerprint"`
	Paired      time.Time `json:"paired"`
	// LastSeen is when the server last answered, or zero.
	LastSeen time.Time `json:"last_seen,omitzero"`
	// Relay is the URL of the relay the server said it is reachable through, or "".
	Relay string `json:"relay,omitempty"`
	// Rights is what the server last said this app may do on it (RightsHeader): RightsFull ("")
	// or RightsApprove. It only shapes the app's screens; the server enforces the rights itself.
	Rights string `json:"rights,omitempty"`
}

// Servers is the app's side: its key and the servers it is paired with.
type Servers struct {
	id   Identity
	path string

	mu   sync.Mutex
	list []PairedServer
}

// OpenServers reads the app's key and paired servers from dir/servers, making a key on first
// use.
func OpenServers(dir, name string) (*Servers, error) {
	base := filepath.Join(dir, AppDir)
	id, err := LoadIdentity(filepath.Join(base, keyFile), name)
	if err != nil {
		return nil, err
	}
	s := &Servers{id: id, path: filepath.Join(base, serversFile)}
	raw, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(raw, &s.list); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
	}
	return s, nil
}

// Identity is the app's key.
func (s *Servers) Identity() Identity { return s.id }

// List is the paired servers, first paired first.
func (s *Servers) List() []PairedServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

// Get is the paired server with that id.
func (s *Servers) Get(id string) (PairedServer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if p.ID == id {
			return p, true
		}
	}
	return PairedServer{}, false
}

// ServerID names the server whose key has that fingerprint in the app's addresses and in links to
// it. It is public: it is the start of what the server shows to anyone who connects.
func ServerID(fingerprint string) string { return strings.ToLower(fingerprint[:16]) }

// Add keeps a server the app has just paired with, in place of one with the same key.
func (s *Servers) Add(p Paired, address string, now time.Time) (PairedServer, error) {
	entry := PairedServer{
		ID: ServerID(p.Fingerprint), Name: p.Name, Address: address,
		Fingerprint: p.Fingerprint, Paired: now.UTC(), LastSeen: now.UTC(), Relay: p.Relay,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(s.list), func(o PairedServer) bool { return o.ID == entry.ID })
	list = append(list, entry)
	if err := s.save(list); err != nil {
		return PairedServer{}, err
	}
	s.list = list
	return entry, nil
}

// Remove forgets the server with that id. It reports false when there is none.
func (s *Servers) Remove(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(s.list), func(o PairedServer) bool { return o.ID == id })
	if len(list) == len(s.list) {
		return false, nil
	}
	if err := s.save(list); err != nil {
		return false, err
	}
	s.list = list
	return true, nil
}

// Seen records that the server answered. It is saved at most once a minute.
func (s *Servers) Seen(id string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].ID == id {
			if now.Sub(s.list[i].LastSeen) < time.Minute {
				return
			}
			list := slices.Clone(s.list)
			list[i].LastSeen = now.UTC()
			if s.save(list) == nil {
				s.list = list
			}
			return
		}
	}
}

// SetRelay records the relay the server with that id said it is reachable through: a URL that
// RelayURL accepts, or "" for none. Anything else is ignored. It reports whether it changed.
func (s *Servers) SetRelay(id, relay string) bool {
	if relay != "" {
		var ok bool
		if relay, ok = RelayURL(relay); !ok {
			return false
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].ID == id {
			if s.list[i].Relay == relay {
				return false
			}
			list := slices.Clone(s.list)
			list[i].Relay = relay
			if s.save(list) != nil {
				return false
			}
			s.list = list
			return true
		}
	}
	return false
}

// SetRights records the rights the server with that id said this app has, as RightsHeader gives
// them: "full" or "approve". Anything else is ignored. It reports whether it changed.
func (s *Servers) SetRights(id, rights string) bool {
	switch rights {
	case "full":
		rights = RightsFull
	case RightsApprove:
	default:
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].ID == id {
			if s.list[i].Rights == rights {
				return false
			}
			list := slices.Clone(s.list)
			list[i].Rights = rights
			if s.save(list) != nil {
				return false
			}
			s.list = list
			return true
		}
	}
	return false
}

func (s *Servers) save(list []PairedServer) error {
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return writeFile(s.path, raw)
}
