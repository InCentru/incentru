// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/desktop"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/routines"
)

const (
	ntfyConnector = "ntfy"
	ntfyServer    = "https://ntfy.sh"
	// maxWays is how many ways to reach a person there may be.
	maxWays = 20
)

func (o *nodeOps) Reach(ctx context.Context) (client.ReachView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.ReachView{}, err
	}
	e, err := o.routineEngine()
	if err != nil {
		return client.ReachView{}, err
	}
	r := data.Settings.Reaching()
	out := client.ReachView{Available: desktop.Available() || o.desktop(), Candidates: o.reachCandidates(ctx, i18n.From(ctx)),
		ReachSettings: client.ReachSettings{Here: client.ReachWhen(r.Here), Ways: []client.ReachWay{},
			QuietFrom: r.QuietFrom, QuietTo: r.QuietTo, SummaryAt: r.SummaryAt}}
	for _, w := range r.Ways {
		v := client.ReachWay{ID: w.ID, Kind: w.Kind, Connection: w.Connection, Channel: w.Channel, To: w.To, ReachWhen: client.ReachWhen(w.ReachWhen)}
		for _, c := range data.Connections {
			if c.ID == w.Connection {
				v.Name = c.Name
			}
		}
		v.Last, v.Problem = e.WayState(w.ID)
		v.Problem, v.Detail = explainFailure(ctx, v.Problem)
		out.Ways = append(out.Ways, v)
	}
	return out, nil
}

// reachCandidates are the connections a message can go through: those that send email, and those
// whose module posts announcements.
func (o *nodeOps) reachCandidates(ctx context.Context, lang string) []client.ReachCandidate {
	out := []client.ReachCandidate{}
	te, err := o.taskEngine()
	if err != nil {
		return out
	}
	cs, _ := te.Conns(ctx)
	for _, c := range cs {
		m := c.Module()
		if m == nil {
			continue
		}
		if m.SendsMail(c.Config) {
			out = append(out, client.ReachCandidate{Connection: c.ID, Name: c.Name, Kind: local.ReachEmail})
			continue
		}
		p, ok := routines.PosterOf(m)
		if !ok {
			continue
		}
		v := client.ReachCandidate{Connection: c.ID, Name: c.Name, Kind: local.ReachChat, NeedsChannel: p.NeedsChannel}
		if p.NeedsChannel {
			for _, f := range m.Connection.Fields {
				if f.Key == routines.ChannelField {
					said := func(s string) string {
						if tr := m.Translations[lang][s]; tr != "" {
							return tr
						}
						return s
					}
					v.Label, v.Help, v.Placeholder = said(f.Label), said(f.Help), f.Placeholder
				}
			}
		}
		out = append(out, v)
	}
	return out
}

func (o *nodeOps) SetReach(ctx context.Context, in client.ReachSettings) (client.ReachView, error) {
	r := local.Reach{Here: local.ReachWhen(in.Here), QuietFrom: in.QuietFrom, QuietTo: in.QuietTo, SummaryAt: in.SummaryAt}
	for _, w := range in.Ways {
		r.Ways = append(r.Ways, localWay(w))
	}
	if err := o.saveReach(ctx, r); err != nil {
		return client.ReachView{}, err
	}
	return o.Reach(ctx)
}

func localWay(w client.ReachWay) local.ReachWay {
	return local.ReachWay{ID: w.ID, Kind: w.Kind, Connection: w.Connection, Channel: w.Channel, To: w.To, ReachWhen: local.ReachWhen(w.ReachWhen)}
}

// saveReach checks and keeps how the person wants to be reached.
func (o *nodeOps) saveReach(ctx context.Context, r local.Reach) error {
	clock := func(s *string) bool {
		t, err := time.Parse("15:04", *s)
		*s = t.Format("15:04")
		return err == nil
	}
	if r.SummaryAt == "" {
		r.SummaryAt = local.DefaultSummaryAt
	}
	if !clock(&r.SummaryAt) {
		return client.Problemf(http.StatusBadRequest, "Write the time like 08:30.")
	}
	if r.QuietFrom != "" || r.QuietTo != "" {
		if !clock(&r.QuietFrom) || !clock(&r.QuietTo) {
			return client.Problemf(http.StatusBadRequest, "Write when the quiet hours start and end, like 22:00 and 07:00.")
		}
		if r.QuietFrom == r.QuietTo {
			return client.Problemf(http.StatusBadRequest, "The quiet hours start and end at the same time.")
		}
	}
	if len(r.Ways) > maxWays {
		return client.Problemf(http.StatusBadRequest, "There can be at most %d ways to reach you.", maxWays)
	}
	ids := map[string]bool{}
	for i := range r.Ways {
		w, err := o.checkWay(ctx, r.Ways[i])
		if err != nil {
			return err
		}
		if w.ID == "" || w.ID == "computer" || ids[w.ID] { // "computer" names this one
			w.ID = w.Kind + "-" + strings.ToLower(rand.Text())[:6]
		}
		ids[w.ID] = true
		r.Ways[i] = w
	}
	// The routines, which send the messages, keep what they do sealed under the local key.
	if err := ensureLocalKey(o.directory); err != nil {
		return err
	}
	store, data, err := o.open()
	if err != nil {
		return err
	}
	data.Settings.SetReach(r)
	if err := store.Save(data); err != nil {
		return err
	}
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	return e.ReachChanged()
}

// checkWay checks a way the person set up, and tidies what they typed.
func (o *nodeOps) checkWay(ctx context.Context, w local.ReachWay) (local.ReachWay, error) {
	want := w.Kind
	if want == local.ReachPhone {
		want = local.ReachChat // a phone is a topic of a system that posts messages
	}
	cs := o.reachCandidates(ctx, i18n.English)
	i := slices.IndexFunc(cs, func(c client.ReachCandidate) bool {
		return c.Kind == want && (c.Connection == w.Connection || c.Name == w.Connection)
	})
	if i < 0 {
		if want == local.ReachEmail {
			return w, client.Problemf(http.StatusBadRequest, "Choose the email connection the messages go through.")
		}
		return w, client.Problemf(http.StatusBadRequest, "Choose a system that can post a message.")
	}
	w.Connection, w.Channel = cs[i].Connection, strings.TrimSpace(w.Channel)
	if want == local.ReachChat {
		w.To = nil
		if !cs[i].NeedsChannel {
			w.Channel = ""
		} else if w.Channel == "" {
			return w, client.Problemf(http.StatusBadRequest, "Say where in %s the messages go.", cs[i].Name)
		}
		return w, nil
	}
	w.Channel = ""
	var to []string
	for _, a := range w.To {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		if p, err := mail.ParseAddress(a); err != nil || p.Address != a {
			return w, client.Problemf(http.StatusBadRequest, "%q is not an email address.", a)
		}
		to = append(to, a)
	}
	// A way with neither ticked may have no address: a routine's own email goes through it.
	if len(to) == 0 && (w.Urgent || w.Rest) {
		return w, client.Problemf(http.StatusBadRequest, "Add the address the messages go to.")
	}
	w.To = to
	return w, nil
}

func (o *nodeOps) TestReach(ctx context.Context, in client.ReachWay) error {
	w, err := o.checkWay(ctx, localWay(in))
	if err != nil {
		return err
	}
	if err := ensureLocalKey(o.directory); err != nil {
		return err
	}
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	if err := e.TestWay(ctx, w); err != nil {
		return causedBy(ctx, http.StatusBadGateway, i18n.Tc(ctx, "The message was not sent."), err)
	}
	return nil
}

// ReachPhone gives the topic a phone follows. The first time it makes one nobody can guess, on
// the ntfy system there is or else on the public server, and the way that goes to it.
func (o *nodeOps) ReachPhone(ctx context.Context) (client.ReachPhone, error) {
	none := client.ReachPhone{}
	_, data, err := o.open()
	if err != nil {
		return none, err
	}
	r := data.Settings.Reaching()
	i := slices.IndexFunc(r.Ways, func(w local.ReachWay) bool { return w.Kind == local.ReachPhone })
	if i < 0 {
		at := slices.IndexFunc(data.Connections, func(c local.Connection) bool { return c.Connector == ntfyConnector })
		var id string
		if at >= 0 {
			id = data.Connections[at].ID
		} else {
			name := freeConnectionName(data, local.ReachPhone)
			c, err := o.SaveConnection(ctx, client.ConnectionEdit{Name: name, Connector: ntfyConnector, New: true,
				Set: map[string]any{"base_url": ntfyServer}})
			if err != nil {
				return none, err
			}
			id = c.ID
		}
		r.Ways = append(r.Ways, local.ReachWay{Kind: local.ReachPhone, Connection: id, Channel: newTopic(),
			ReachWhen: local.ReachWhen{Urgent: true}})
		if err := o.saveReach(ctx, r); err != nil {
			return none, err
		}
		if _, data, err = o.open(); err != nil {
			return none, err
		}
		r = data.Settings.Reaching()
		i = len(r.Ways) - 1
	}
	w := r.Ways[i]
	server := ntfyServer
	for _, c := range data.Connections {
		if s, _ := c.Config["base_url"].(string); c.ID == w.Connection && s != "" {
			server = strings.TrimRight(s, "/")
		}
	}
	link, err := phoneLink(server, w.Channel)
	if err != nil {
		return none, client.Problemf(http.StatusBadRequest, "The address of the ntfy server is not a web address.")
	}
	view, err := o.Reach(ctx)
	if err != nil {
		return none, err
	}
	return client.ReachPhone{View: view, ID: w.ID, Server: server, Public: server == ntfyServer, Topic: w.Channel, Link: link}, nil
}

// newTopic is a topic nobody can guess: whoever knows it can read what is sent to it.
func newTopic() string { return "incentru-" + strings.ToLower(rand.Text())[:24] }

// phoneLink is the link that follows the topic in the ntfy app.
func phoneLink(server, topic string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not a web address", server)
	}
	q := url.Values{"display": {"incentru"}}
	if u.Scheme == "http" {
		q.Set("secure", "false")
	}
	return (&url.URL{Scheme: "ntfy", Host: u.Host, Path: u.Path + "/" + topic, RawQuery: q.Encode()}).String(), nil
}
