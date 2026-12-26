// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/InCentru/incentru/deploy"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/pairing"
)

// ServerSetUp is what the steps to put incentru on a server give the person to copy or open.
type ServerSetUp struct {
	// Guide is the page with the steps for every kind of machine.
	Guide string `json:"guide"`
	// Compose is the compose file for a NAS.
	Compose string `json:"compose"`
	// Install installs incentru on Linux and macOS for the whole machine.
	Install string `json:"install"`
	// Unraid saves the Unraid template on the NAS it runs on.
	Unraid string `json:"unraid"`
}

var serverSetUp = ServerSetUp{
	Guide:   "https://github.com/InCentru/incentru/blob/main/docs/home-server.md",
	Compose: deploy.Compose,
	Install: "curl -fsSL https://get.incentru.com | sudo sh",
	Unraid: "curl -fsSL -o /boot/config/plugins/dockerMan/templates-user/my-incentru.xml \\\n" +
		"  https://raw.githubusercontent.com/InCentru/incentru/main/deploy/unraid/incentru.xml",
}

// CopySetupResult is what copying this computer's setup to a paired server did.
type CopySetupResult struct {
	ImportResult
	// Stopped are the names of the routines turned off on this computer, which the server now runs.
	Stopped []string `json:"stopped"`
	// NotStopped are those that could not be turned off here and now run in both places.
	NotStopped []string `json:"not_stopped"`
}

// MySetup is what of this computer's setup a server could take over.
type MySetup struct {
	Systems  int `json:"systems"`
	Routines int `json:"routines"`
	// RoutinesOn are how many of the routines are on.
	RoutinesOn int `json:"routines_on"`
}

func (s *Server) mySetup(ctx context.Context) (MySetup, error) {
	o, err := s.ops.Overview(ctx)
	if err != nil {
		return MySetup{}, err
	}
	rs, err := s.ops.Routines(ctx)
	if err != nil {
		return MySetup{}, err
	}
	out := MySetup{Systems: o.Connections}
	for _, r := range rs {
		if r.Problem != "" {
			continue
		}
		out.Routines++
		if r.On {
			out.RoutinesOn++
		}
	}
	return out, nil
}

// copySetup copies this computer's setup to a paired server, as a setup file that never leaves
// the two: made here, sent over the connection with the server's pinned key and opened there with
// a passphrase made for this one copy. The page that asks sees neither. The server only adds what
// it does not have, and turns on the routines that are on here; with stop_here, those are then
// turned off on this computer. When the server does not take the file, nothing changes here.
func (s *Server) copySetup(w http.ResponseWriter, r *http.Request) {
	if !s.fullSession(w, r) {
		return
	}
	var in struct {
		StopHere bool `json:"stop_here"`
	}
	if !decode(w, r, &in) {
		return
	}
	p, ok := s.servers.Get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, i18n.Tc(r.Context(), "There is no such server."))
		return
	}
	if p.Rights != "" {
		fail(w, http.StatusForbidden, i18n.Tc(r.Context(), "%s lets this app only see and decide changes.", p.Name))
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(importTimeout + 30*time.Second))
	answer(w, s, call(func() (CopySetupResult, error) {
		// It goes on when the page that asked is gone: the server may already run the routines, and
		// they would then run here too.
		ctx := context.WithoutCancel(r.Context())
		res, err := s.sendSetup(ctx, p, r.Header.Get("Accept-Language"))
		if err != nil {
			return CopySetupResult{}, err
		}
		out := CopySetupResult{ImportResult: res, Stopped: []string{}, NotStopped: []string{}}
		if !in.StopHere {
			return out, nil
		}
		s.write.Lock()
		defer s.write.Unlock()
		for _, x := range res.RoutinesAdded {
			if !x.On {
				continue
			}
			if _, err := s.ops.SetRoutineOn(ctx, x.ID, false); err != nil {
				s.log.Warn("a routine copied to a server could not be turned off here", "routine", x.ID, "error", err)
				out.NotStopped = append(out.NotStopped, x.Name)
				continue
			}
			out.Stopped = append(out.Stopped, x.Name)
		}
		return out, nil
	}))
}

// sendSetup sends this computer's setup to p and returns what p did with it.
func (s *Server) sendSetup(ctx context.Context, p pairing.PairedServer, lang string) (ImportResult, error) {
	passphrase := rand.Text() + rand.Text()
	file, err := s.ops.ExportSetup(ctx, passphrase)
	if err != nil {
		return ImportResult{}, err
	}
	body, err := json.Marshal(map[string]any{"file": file.Text, "passphrase": passphrase, "routines_on": true})
	if err != nil {
		return ImportResult{}, err
	}
	if len(body) > maxImportBody {
		return ImportResult{}, Problemf(http.StatusRequestEntityTooLarge, "Your setup is too large to copy to a server.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+p.Address+"/api/data/import", bytes.NewReader(body))
	if err != nil {
		return ImportResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	c := *s.serverClient(p)
	c.Timeout = importTimeout
	resp, err := c.Do(req)
	if err != nil {
		return ImportResult{}, &Problem{Status: http.StatusBadGateway, Message: unreachable(ctx, p)}
	}
	defer resp.Body.Close()
	s.servers.Seen(p.ID, s.now())
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxImportBody))
	if err != nil {
		return ImportResult{}, &Problem{Status: http.StatusBadGateway, Message: unreachable(ctx, p)}
	}
	switch resp.StatusCode {
	case http.StatusOK:
		var res ImportResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return ImportResult{}, errors.New("the server's answer could not be read")
		}
		return res, nil
	case http.StatusForbidden:
		// A server of an earlier release takes no setup from an app.
		return ImportResult{}, Problemf(http.StatusConflict, "Update incentru on %s first: this version can't take a setup from the app.", p.Name)
	}
	var said struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &said)
	if said.Error == "" {
		said.Error = resp.Status
	}
	return ImportResult{}, Problemf(http.StatusBadGateway, "%s could not take the setup: %s", p.Name, said.Error)
}
