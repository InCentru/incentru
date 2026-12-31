// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/chats"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/reveal"
)

// chatSources are the AI tools whose chat files the Client can read, and whether it may.
func (o *nodeOps) chatSources(s local.Settings) []client.ChatSource {
	out := []client.ChatSource{}
	for _, src := range chats.Sources {
		out = append(out, o.chatSource(src, s))
	}
	return out
}

func (o *nodeOps) chatSource(src chats.Source, s local.Settings) client.ChatSource {
	v := client.ChatSource{Key: src.Key(), Name: src.Name(), On: local.RevealChats(s, src.Key())}
	if where, err := src.Where(o.getenv); err == nil {
		v.Where = o.tilde(where)
	}
	return v
}

// tilde writes a path under the home folder from ~, as people read it.
func (o *nodeOps) tilde(path string) string {
	home := o.getenv("HOME")
	if home == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, strings.TrimSuffix(home, string(filepath.Separator))+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

func (o *nodeOps) SessionChat(ctx context.Context, id string) (client.SessionChat, error) {
	keep, data, env, err := o.revealState()
	if err != nil {
		return client.SessionChat{}, err
	}
	s, err := o.openSession(ctx, id)
	if err != nil {
		return client.SessionChat{}, err
	}
	v := client.SessionChat{Status: "unsupported", Files: []string{}, Messages: []client.ChatMessage{}}
	src := chats.SourceFor(s.AITool)
	if src == nil {
		return v, nil
	}
	v.Source = o.chatSource(src, data.Settings)
	if !v.Source.On {
		v.Status = "off"
		return v, nil
	}
	v.Status = chats.None
	refs, err := src.Chats(o.getenv, s.Started.Add(-chats.Near))
	if err != nil {
		o.log.Warn("the AI tool's chat files cannot be listed", "tool", src.Name(), "error", err)
		return v, nil
	}
	var found []chats.Chat
	var from, to time.Time
	for _, ref := range refs {
		chat, err := o.chats.Read(src, ref)
		if err != nil || len(chat.Calls) == 0 {
			continue
		}
		found = append(found, chat)
		for _, c := range chat.Calls {
			if from.IsZero() || c.Time.Before(from) {
				from = c.Time
			}
			if c.Time.After(to) {
				to = c.Time
			}
		}
	}
	if len(found) == 0 {
		return v, nil
	}
	// The other sessions that ran while these chats did: a chat that fits one of them as well is
	// not shown.
	sessions := []reveal.Session{s}
	list, err := reveal.List(o.directory, env, keep, o.now)
	if err != nil {
		return client.SessionChat{}, err
	}
	for _, other := range list {
		if other.ID == id || other.Last.Before(from.Add(-chats.Near)) || other.Started.After(to.Add(chats.Near)) {
			continue
		}
		full, err := reveal.Open(o.directory, other.ID, env, keep, o.now)
		if err != nil {
			continue
		}
		sessions = append(sessions, full)
	}
	matched, status := chats.Find(found, sessions, id)
	v.Status = status
	if status != chats.Matched {
		return v, nil
	}
	for _, f := range matched {
		ref := f.Chat.Ref
		ref.Path = o.tilde(ref.Path)
		v.Files = append(v.Files, ref.String())
	}
	shown := map[string]bool{}
	for _, it := range chats.Build(matched, s) {
		v.Messages = append(v.Messages, client.ChatMessage{Kind: it.Kind, Time: it.Time, Text: it.Text,
			Values: it.Values, N: it.N, Name: it.Name, Failed: it.Failed, Outside: it.Outside, File: it.File})
		for tok := range it.Values {
			shown[tok] = true
		}
	}
	v.Values = len(shown)
	o.recordReveal(ctx, "chat", "", v.Values)
	return v, nil
}

func (o *nodeOps) SetChats(ctx context.Context, source string, on bool) (client.SessionsView, error) {
	if chats.SourceByKey(source) == nil {
		return client.SessionsView{}, client.Problemf(http.StatusBadRequest, "incentru can't read the chats of %q.", source)
	}
	if _, _, _, err := o.revealState(); err != nil {
		return client.SessionsView{}, err
	}
	store, data, err := o.open()
	if err != nil {
		return client.SessionsView{}, err
	}
	data.Settings.SetRevealChats(source, on)
	if err := store.Save(data); err != nil {
		return client.SessionsView{}, err
	}
	return o.Sessions(ctx)
}
