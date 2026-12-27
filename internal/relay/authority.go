// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package relay

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Grant is an authority's yes: the server may use the relay until it is asked again.
type Grant struct {
	// Recheck is how long until the relay asks again.
	Recheck time.Duration
}

// Refused is an authority's no, with words for whoever looks after the server.
type Refused struct{ Message string }

func (r *Refused) Error() string { return r.Message }

// Authority decides which servers may use a relay.
type Authority interface {
	// Allow says whether the server whose key has fingerprint fp and whose name is name may use
	// the relay with token. A *Refused error is a no; any other error is a failure to decide,
	// after which the server tries again.
	Allow(ctx context.Context, token, fp, name string) (Grant, error)
}

// errCannotCheck is what a server is told when the authority could not decide.
const errCannotCheck = "The relay can't check keys right now. This server keeps trying."

const (
	staticRecheck = 10 * time.Minute
	minRecheck    = time.Minute
	maxRecheck    = time.Hour
	keysFile      = "keys.json"
)

// Static is an authority with one relay key: any server with the key may use the relay.
type Static struct{ key Key }

type keysFileBody struct {
	Key string `json:"key"`
}

// LoadStatic reads the relay's key from keys.json in folder, a folder in stateDir, or stateDir
// itself when folder is ".". When there is none, or renew is set, it makes a new one for publicURL
// and saves it. A new key takes effect for servers already connected within ten minutes.
//
// The relay can run as root in a state folder of another user's, so no link or second name that is
// in stateDir leads it to write outside.
func LoadStatic(stateDir, folder, publicURL string, renew bool) (*Static, error) {
	name := filepath.Join(folder, keysFile)
	path := filepath.Join(stateDir, name)
	root, err := os.OpenRoot(stateDir)
	if err == nil {
		defer root.Close()
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if !renew && root != nil {
		raw, err := root.ReadFile(name)
		if err == nil {
			var f keysFileBody
			if err := json.Unmarshal(raw, &f); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			k, err := ParseKey(f.Key)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if publicURL != "" && relayHost(publicURL) != relayHost(k.URL) {
				return nil, fmt.Errorf("the relay key in %s is for %s, not %s: make a new one with `incentru relay key --new`",
					path, k.Host(), host(publicURL))
			}
			return &Static{key: k}, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if publicURL == "" {
		return nil, errors.New("give --public-url, the address servers reach this relay at, such as https://relay.example.org")
	}
	k, err := NewKey(publicURL)
	if err != nil {
		return nil, err
	}
	raw, _ := json.MarshalIndent(keysFileBody{Key: k.String()}, "", "  ")
	if root == nil {
		if err := os.MkdirAll(stateDir, 0o700); err != nil {
			return nil, err
		}
		if root, err = os.OpenRoot(stateDir); err != nil {
			return nil, err
		}
		defer root.Close()
	}
	if err := root.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	tmp := name + ".new"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = f.Write(raw)
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	if err := root.Rename(tmp, name); err != nil {
		return nil, err
	}
	return &Static{key: k}, nil
}

// Key is the relay key servers are given.
func (s *Static) Key() Key { return s.key }

// Allow lets through a server with the relay key's token.
func (s *Static) Allow(_ context.Context, token, _, _ string) (Grant, error) {
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.key.Token)) != 1 {
		return Grant{}, &Refused{Message: "This relay key is not valid. Get a new one from whoever runs the relay."}
	}
	return Grant{Recheck: staticRecheck}, nil
}

// HTTPAuthority asks a web service. It posts {"token", "server", "name"} to URL with the
// secret as a bearer token, and reads {"allowed": true, "recheck": seconds} or
// {"allowed": false, "message": "…"}. Any other answer is a failure to decide.
type HTTPAuthority struct {
	URL    string
	Secret string
	Client *http.Client
}

// Allow asks the web service.
func (a *HTTPAuthority) Allow(ctx context.Context, token, fp, name string) (Grant, error) {
	body, _ := json.Marshal(map[string]string{"token": token, "server": fp, "name": name})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.URL, bytes.NewReader(body))
	if err != nil {
		return Grant{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Secret)
	c := a.Client
	if c == nil {
		c = &http.Client{Timeout: handshakeTimeout}
	}
	resp, err := c.Do(req)
	if err != nil {
		return Grant{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Grant{}, fmt.Errorf("the authority answered %s", resp.Status)
	}
	var out struct {
		Allowed *bool  `json:"allowed"`
		Recheck int    `json:"recheck"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil || out.Allowed == nil {
		return Grant{}, errors.New("the authority's answer is not one the relay reads")
	}
	if !*out.Allowed {
		msg := out.Message
		if msg == "" {
			msg = "The relay refused this key."
		}
		return Grant{}, &Refused{Message: cleanName(msg, 300)}
	}
	recheck := min(max(time.Duration(out.Recheck)*time.Second, minRecheck), maxRecheck)
	return Grant{Recheck: recheck}, nil
}
