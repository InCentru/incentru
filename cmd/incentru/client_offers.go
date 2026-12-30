// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/offers"
	"github.com/InCentru/incentru/internal/tasks"
)

// Offer makes the file an action or a task is offered to everybody in. Nothing is sent or kept.
func (o *nodeOps) Offer(ctx context.Context, ask client.OfferAsk) (client.Offer, error) {
	switch ask.Kind {
	case client.OfferTask:
		return o.offerTask(ctx, ask.ID, ask.Texts)
	case client.OfferAction:
		system, action, _ := strings.Cut(ask.ID, ":")
		_, data, err := o.open()
		if err != nil {
			return client.Offer{}, err
		}
		i := slices.IndexFunc(data.Connections, func(c local.Connection) bool { return c.Name == system })
		if i < 0 {
			return client.Offer{}, client.Problemf(http.StatusNotFound, "There is no system %s here.", system)
		}
		return o.offerAction(ctx, data.Connections[i].Connector, action, ask.Texts)
	}
	return client.Offer{}, client.Problemf(http.StatusBadRequest, "Only an action you added or a task you made can be offered.")
}

// offering is what every offer needs: where it goes, and the details of this computer.
type offering struct {
	registry   *connector.Registry
	words      []copies.Word
	own, watch []string
	repository string
}

func (o *nodeOps) offering() (*offering, error) {
	if enrolled(o.directory) {
		return nil, client.Problemf(http.StatusForbidden, "This computer belongs to an organisation, so nothing is offered to everybody from here.")
	}
	repository, err := offers.RepositoryFrom(o.getenv)
	if err != nil {
		return nil, err
	}
	cs, err := o.copyState(true)
	if err != nil {
		return nil, err
	}
	_, data, err := o.open()
	if err != nil {
		return nil, err
	}
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return nil, err
	}
	of := &offering{registry: registry, words: cs.words, repository: repository}
	of.own, of.watch = namesHere(data)
	return of, nil
}

// module is the integration key when others have it too.
func (of *offering) module(key string) *contract.Module {
	if m := of.registry.Module(key); m != nil && (of.registry.InMarketplace(key) || of.registry.Source(key) == connector.SourceBundled) {
		return m.Official()
	}
	return nil
}

func (of *offering) finder(modules ...*contract.Module) *offers.Finder {
	var raw [][]byte
	for _, m := range modules {
		if m != nil {
			raw = append(raw, m.Official().Raw())
		}
	}
	f := offers.NewFinder(of.words, of.own, raw...)
	f.Watch(of.watch...)
	return f
}

// namesHere are the names of this computer and of the systems connected to it: own are servers,
// which no offer may name, and watch the names that can be ordinary words too.
func namesHere(data local.Data) (own, watch []string) {
	server := func(host string) {
		host = strings.Trim(strings.ToLower(host), ".")
		if first, _, more := strings.Cut(host, "."); more {
			own = append(own, host)
			if !slices.Contains([]string{"www", "api", "mail", "app", "smtp", "imap"}, first) {
				watch = append(watch, first)
			}
		} else {
			watch = append(watch, host)
		}
	}
	for _, c := range data.Connections {
		watch = append(watch, c.Name)
		for _, v := range c.Config {
			s, ok := v.(string)
			s = strings.TrimSpace(s)
			if !ok || s == "" || len(s) > 200 {
				continue
			}
			at := s
			if !strings.Contains(at, "://") {
				at = "//" + at
			}
			u, err := url.Parse(at)
			switch {
			case err == nil && strings.Contains(u.Hostname(), ".") && !strings.ContainsAny(u.Hostname(), " ,;="):
				server(u.Hostname())
			case err == nil && strings.Contains(s, "://"):
				server(u.Hostname())
			case len(s) > 3:
				watch = append(watch, s)
			}
		}
	}
	if name, err := os.Hostname(); err == nil {
		server(name)
	}
	if u, err := user.Current(); err == nil {
		watch = append(watch, u.Username, u.Name)
	}
	return own, watch
}

// offerAction offers the action, which the person added beside integration.
func (o *nodeOps) offerAction(ctx context.Context, integration, action string, texts map[string]string) (client.Offer, error) {
	of, err := o.offering()
	if err != nil {
		return client.Offer{}, err
	}
	key := strings.TrimPrefix(action, contract.OwnPrefix)
	store := extras.Store{Dir: o.directory}
	if _, err := store.Get(integration, key); errors.Is(err, extras.ErrNone) {
		return client.Offer{}, client.Problemf(http.StatusNotFound, "You added no action %s to %s.", key, integration)
	} else if err != nil {
		return client.Offer{}, err
	}
	m := of.registry.Module(integration)
	if m == nil || !of.registry.InMarketplace(integration) {
		name := integration
		if m != nil {
			name = m.Name
		}
		return client.Offer{}, client.Problemf(http.StatusConflict, "%s isn't an integration of the marketplace, so there is nothing to add this action to. A task with it can't be offered either.", name)
	}
	added, plain := map[string]offers.Added{}, map[string]*contract.Action{}
	list, _ := store.List()
	for _, e := range list {
		if e.Integration == integration {
			added[e.Key] = offers.Added{Raw: e.Raw, Action: e.Action, Run: store.Form(&e)}
			plain[e.Name()] = e.Action
		}
	}
	made, err := offers.Action(of.finder(m), m, key, added, texts, of.module)
	if err != nil {
		return client.Offer{}, client.Problemf(http.StatusConflict, "This action can't be offered: %s", err)
	}
	out := of.answer(ctx, made, integration+"-"+key+".json")
	says := connector.Describe(m, added[key].Action, plain)
	out.Action = &says
	title := func(keys []string) []string {
		t := make([]string, len(keys))
		for i, k := range keys {
			t[i] = added[k].Action.Title
		}
		return t
	}
	out.Tested, out.Untested = title(made.Tests), title(made.Untested)
	return out, nil
}

// offerTask offers a task the person made.
func (o *nodeOps) offerTask(ctx context.Context, id string, texts map[string]string) (client.Offer, error) {
	of, err := o.offering()
	if err != nil {
		return client.Offer{}, err
	}
	e, err := o.taskEngine()
	if err != nil {
		return client.Offer{}, err
	}
	d, err := e.Def(ctx, tasks.PrefixOwn+id)
	if err != nil {
		return client.Offer{}, ownTaskProblem(ctx, err)
	}
	var used []*contract.Module
	if d.Own != nil {
		if key, uses := offers.UsesOwn(*d.Own); uses {
			return client.Offer{}, client.Problemf(http.StatusConflict, "It uses the action %s, which only you have. Offer that action first: once an integration has it, change this task to use it.", key)
		}
		for _, s := range d.Own.Systems {
			used = append(used, of.registry.Module(s.Integration))
		}
	}
	f := of.finder(used...)
	shared, err := d.Share(f.Clean)
	if err != nil {
		return client.Offer{}, ownTaskProblem(ctx, err)
	}
	made, err := offers.Task(f, shared.Task, texts, of.module)
	if err != nil {
		return client.Offer{}, err
	}
	out := of.answer(ctx, made, path.Base(path.Dir(made.Path))+".json")
	says := shared.Task
	if made.Ready() {
		if says, err = contract.ParseOwnTask(made.File); err != nil {
			return client.Offer{}, err
		}
	}
	look, err := o.lookShared(ctx, e, says)
	if err != nil {
		return client.Offer{}, err
	}
	out.Look = &look
	for _, label := range shared.Asked {
		if l := f.Clean(o.anyModule(d)(i18n.From(ctx), label)); !slices.Contains(out.Asked, l) {
			out.Asked = append(out.Asked, l)
		}
	}
	return out, nil
}

func (of *offering) answer(ctx context.Context, made *offers.Offer, name string) client.Offer {
	lang := i18n.From(ctx)
	says := func(list []i18n.Msg) []string {
		out := make([]string, len(list))
		for i, m := range list {
			out[i] = m.In(lang, nil)
		}
		return out
	}
	list := func(l []string) []string { return append([]string{}, l...) }
	out := client.Offer{Title: made.Title, Path: made.Path, Name: name, File: string(made.File), Texts: []client.OfferText{}, Values: []client.OfferValue{},
		LeftOut: list(made.LeftOut), Asked: []string{}, Tested: []string{}, Untested: []string{}, Problems: says(made.Problems)}
	out.Address, out.Paste = made.Address(of.repository)
	for _, t := range made.Texts {
		out.Texts = append(out.Texts, client.OfferText{Path: t.Path, Label: t.Label.In(lang, nil), Of: t.Of, Value: t.Value, Most: t.Most, Problems: says(t.Problems), Look: list(t.Look)})
	}
	for _, v := range made.Values {
		out.Values = append(out.Values, client.OfferValue{Path: v.Path, Value: v.Value, Look: v.Look})
	}
	return out
}

// printOffer prints the offer make makes with the texts worded as said, and writes it to the file
// out when one is named.
func (o *nodeOps) printOffer(stdout, stderr io.Writer, said []string, out string, make func(texts map[string]string) (client.Offer, error)) int {
	texts := map[string]string{}
	for _, s := range said {
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return complain(stderr, 2, "--text takes text=words, such as --text name=\"Close old tickets\"")
		}
		texts[k] = v
	}
	made, err := make(texts)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	known := func(k string) bool {
		return slices.ContainsFunc(made.Texts, func(t client.OfferText) bool { return t.Path == k })
	}
	for k := range texts {
		if !known(k) {
			return complain(stderr, 2, "there is no text %s to word", k)
		}
	}
	if made.File == "" {
		fmt.Fprintf(stdout, "%s cannot be offered yet.\n", made.Title)
		for _, p := range made.Problems {
			fmt.Fprintf(stdout, "  %s\n", p)
		}
		for _, t := range made.Texts {
			for _, p := range t.Problems {
				fmt.Fprintf(stdout, "  --text %s=…  %s\n      now: %s\n", t.Path, p, t.Value)
			}
		}
		return 1
	}
	fmt.Fprintf(stdout, "This is all that would leave this computer, as %s:\n\n%s\n", made.Path, made.File)
	if len(made.Asked) > 0 {
		fmt.Fprintf(stdout, "These hold something of yours, so whoever adds the task is asked for them: %s.\n", strings.Join(made.Asked, ", "))
	}
	if len(made.LeftOut) > 0 {
		fmt.Fprintf(stdout, "Suggested values left out, because they hold a detail: %s.\n", strings.Join(made.LeftOut, ", "))
	}
	if len(made.Untested) > 0 {
		fmt.Fprintf(stdout, "Without a test, which whoever reviews it has to write: %s.\n", strings.Join(made.Untested, ", "))
	}
	if len(made.Values) > 0 {
		fmt.Fprintln(stdout, "Look at these fixed values: only you can tell whether one says something about you.")
		for _, v := range made.Values {
			note := ""
			if v.Look {
				note = "  (also the name of somebody or something here)"
			}
			fmt.Fprintf(stdout, "  %-40s %s%s\n", v.Path, v.Value, note)
		}
	}
	for _, t := range made.Texts {
		for _, w := range t.Look {
			fmt.Fprintf(stdout, "Look at “%s” in %s: it is also the name of somebody or something here.\n", w, t.Path)
		}
	}
	if out != "" {
		if err := named.WriteFile(out, []byte(made.File), 0o600); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "\nWritten to %s.\n", out)
	}
	fmt.Fprintf(stdout, "\nTo offer it, open this page. The text reaches GitHub when the page opens, and nothing is offered until you press its buttons:\n%s\n", made.Address)
	if made.Paste {
		fmt.Fprintln(stdout, "The file is too long for an address: paste it into the page.")
	}
	return 0
}
