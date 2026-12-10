// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/orgapi"
)

// enrolledURL is the control plane an enrolled node answers to, or "".
func enrolledURL(directory string) string {
	store, err := identity.Open(directory)
	if err != nil {
		return ""
	}
	state, err := store.Load()
	if err != nil || !state.Enrolled() {
		return ""
	}
	return state.URL
}

// workflowsURL is the control plane the workflow tools call: the one set, else the enrolment's.
func workflowsURL(directory string, w *local.Workflows) string {
	if w != nil && w.URL != "" {
		return w.URL
	}
	return enrolledURL(directory)
}

// orgHTTP is the HTTP client for the control plane at base. The control plane this node enrolled
// with is reached as `incentru up` reaches it; any other address is kept to the egress locks, as
// an action is, because the API token and the run's inputs go there.
func orgHTTP(directory, base string) *http.Client {
	if sameHost(base, enrolledURL(directory)) {
		return nil
	}
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: connector.GuardedDial,
		TLSHandshakeTimeout: 15 * time.Second,
	}}
}

// sameHost reports whether a and b name the same scheme, host and port.
func sameHost(a, b string) bool {
	ua, err := url.Parse(a)
	if err != nil || a == "" {
		return false
	}
	ub, err := url.Parse(b)
	if err != nil || b == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

// keptToken reports whether the token stored for old may go to the control plane at base: only
// when it is the one the token was set for.
func keptToken(directory string, old *local.Workflows, base string) bool {
	return old != nil && old.TokenRef != "" && workflowsURL(directory, old) == base
}

// saveWorkflows checks url, seals token under the local key and stores both. url "" means the
// enrolment's; token "" keeps the stored one, when the address is the one it was set for.
func saveWorkflows(directory string, store *local.Store, url, token string) error {
	url = strings.TrimSpace(url)
	token = strings.TrimSpace(token)
	data, err := store.Load()
	if err != nil {
		return err
	}
	w := &local.Workflows{URL: url}
	base := workflowsURL(directory, w)
	if old := data.Settings.Workflows; token == "" && keptToken(directory, old, base) {
		w.TokenRef = old.TokenRef
	}
	if base == "" {
		return errors.New("give InCentru Cloud's address: this node is not enrolled")
	}
	if err := orgapi.CheckURL(base); err != nil {
		return err
	}
	if token != "" {
		if strings.ContainsAny(token, " \t\r\n") {
			return errors.New("that is not an API token")
		}
		env, err := store.Key()
		if err != nil {
			return err
		}
		if err := local.SetWorkflowsToken(env, w, token); err != nil {
			return err
		}
	}
	if w.TokenRef == "" {
		return errors.New("give an API token (create one on the console's Tokens page); a new address needs its token again")
	}
	data.Settings.Workflows = w
	return store.Save(data)
}

// removeWorkflows forgets the control plane and the token.
func removeWorkflows(store *local.Store) error {
	data, err := store.Load()
	if err != nil {
		return err
	}
	data.Settings.Workflows = nil
	return store.Save(data)
}

// workflowsClient is mcp.Config.Org: the client for what is stored, made again only when that
// changes.
func workflowsClient(directory string, store *local.Store) func() (*orgapi.Client, error) {
	var mu sync.Mutex
	var cached *orgapi.Client
	var cachedFor local.Workflows
	return func() (*orgapi.Client, error) {
		data, err := store.Load()
		if err != nil {
			return nil, err
		}
		w := data.Settings.Workflows
		if w == nil || w.TokenRef == "" {
			return nil, nil
		}
		mu.Lock()
		defer mu.Unlock()
		if cached != nil && cachedFor == *w {
			return cached, nil
		}
		c, err := openWorkflows(directory, store, w)
		if err != nil {
			return nil, err
		}
		cached, cachedFor = c, *w
		return c, nil
	}
}

func openWorkflows(directory string, store *local.Store, w *local.Workflows) (*orgapi.Client, error) {
	token, err := openToken(store, w)
	if err != nil {
		return nil, err
	}
	base := workflowsURL(directory, w)
	return orgapi.New(base, token, orgHTTP(directory, base))
}

// Workflows shows what the MCP workflow tools act as, checking the stored token with the
// control plane.
func (o *nodeOps) Workflows(ctx context.Context) (client.WorkflowsView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.WorkflowsView{}, err
	}
	w := data.Settings.Workflows
	view := client.WorkflowsView{DefaultURL: enrolledURL(o.directory)}
	if w == nil || w.TokenRef == "" {
		return view, nil
	}
	view.Set, view.URL = true, w.URL
	if _, _, err := nodeLocks(o.directory, o.locksFile, o.getenv); err != nil {
		view.Problem = err.Error()
		return view, nil
	}
	c, err := openWorkflows(o.directory, store, w)
	if err != nil {
		view.Problem = err.Error()
		return view, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	describe(ctx, c, &view)
	return view, nil
}

// describe fills in the token's person, or the problem with it.
func describe(ctx context.Context, c *orgapi.Client, view *client.WorkflowsView) error {
	me, err := c.Me(ctx)
	if err != nil {
		if orgapi.Status(err) == http.StatusUnauthorized {
			view.Problem = i18n.Tc(ctx, "InCentru Cloud did not accept this token.")
		} else {
			view.Problem = err.Error()
		}
		return err
	}
	view.Username = me.Username
	if !me.May("run:start", "workflow:read") {
		view.Problem = i18n.Tc(ctx, "The person this token belongs to may not start workflows.")
	}
	return nil
}

// SetWorkflows checks the token with the control plane, then stores it sealed.
func (o *nodeOps) SetWorkflows(ctx context.Context, edit client.WorkflowsEdit) (client.WorkflowsView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.WorkflowsView{}, err
	}
	w := &local.Workflows{URL: strings.TrimSpace(edit.URL)}
	if w.URL == enrolledURL(o.directory) {
		w.URL = ""
	}
	base := workflowsURL(o.directory, w)
	if base == "" {
		return client.WorkflowsView{}, client.Problemf(http.StatusBadRequest, "Give InCentru Cloud's address: this computer is not connected yet.")
	}
	if _, _, err := nodeLocks(o.directory, o.locksFile, o.getenv); err != nil {
		return client.WorkflowsView{}, err
	}
	token := strings.TrimSpace(edit.Token)
	if token == "" {
		old := data.Settings.Workflows
		if !keptToken(o.directory, old, base) {
			return client.WorkflowsView{}, client.Problemf(http.StatusBadRequest, "Give an API token (create one on the Tokens page of the console). A new address needs its token again.")
		}
		if token, err = openToken(store, old); err != nil {
			return client.WorkflowsView{}, client.Problemf(http.StatusBadRequest, "%v", err)
		}
	}
	c, err := orgapi.New(base, token, orgHTTP(o.directory, base))
	if err != nil {
		return client.WorkflowsView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	view := client.WorkflowsView{Set: true, URL: w.URL, DefaultURL: enrolledURL(o.directory)}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := describe(cctx, c, &view); err != nil {
		return client.WorkflowsView{}, &client.Problem{Status: http.StatusBadRequest, Message: view.Problem}
	}
	if err := saveWorkflows(o.directory, store, w.URL, token); err != nil {
		return client.WorkflowsView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	return view, nil
}

// RemoveWorkflows forgets the control plane and the token.
func (o *nodeOps) RemoveWorkflows(ctx context.Context) error {
	store, err := local.Open(o.directory)
	if err != nil {
		return err
	}
	return removeWorkflows(store)
}

func openToken(store *local.Store, w *local.Workflows) (string, error) {
	if !store.HasKey() {
		return "", errors.New("the organisation's API token cannot be opened: the local key is gone")
	}
	env, err := store.Key()
	if err != nil {
		return "", err
	}
	token, err := w.Token(env)
	if err != nil {
		return "", errors.New("the organisation's API token cannot be opened; set it again")
	}
	return token, nil
}
