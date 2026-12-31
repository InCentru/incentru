// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// messageProblem turns the engine's errors about a message into what the person reads.
func messageProblem(ctx context.Context, err error) error {
	var held *tasks.HeldError
	switch {
	case errors.As(err, &held):
		return client.Problemf(http.StatusConflict, "%s", held.Msg.In(i18n.From(ctx), nil))
	case errors.Is(err, tasks.ErrUnclear):
		return client.Problemf(http.StatusConflict, "It is not clear whether this message was sent. Look in the system it goes through before you send it again.")
	case errors.Is(err, tasks.ErrBusy):
		return client.Problemf(http.StatusConflict, "This message is being sent now.")
	}
	return ownTaskProblem(ctx, err)
}

func (o *nodeOps) SaveMessage(ctx context.Context, task, key string, m contract.OwnMessage, seen *string) (client.OwnTask, error) {
	return o.changeMessage(ctx, task, func(e *tasks.Engine) error {
		_, err := e.SaveMessage(ctx, task, key, m, rules.From(ctx).Person, seen)
		return err
	})
}

func (o *nodeOps) RestoreMessage(ctx context.Context, task, key string, at time.Time) (client.OwnTask, error) {
	return o.changeMessage(ctx, task, func(e *tasks.Engine) error {
		_, err := e.RestoreMessage(ctx, task, key, at, rules.From(ctx).Person)
		return err
	})
}

func (o *nodeOps) changeMessage(ctx context.Context, task string, change func(*tasks.Engine) error) (client.OwnTask, error) {
	if err := ensureLocalKey(o.directory); err != nil {
		return client.OwnTask{}, err
	}
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTask{}, err
	}
	if err := change(e); err != nil {
		return client.OwnTask{}, messageProblem(ctx, err)
	}
	return o.OwnTask(ctx, task)
}

func (o *nodeOps) MessageVersions(ctx context.Context, task, key string) ([]client.MessageVersion, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	all, err := e.MessageVersions(task, key)
	if err != nil {
		return nil, messageProblem(ctx, err)
	}
	out := []client.MessageVersion{}
	for _, v := range all {
		out = append(out, client.MessageVersion{At: v.At, By: v.By, Message: v.Message})
	}
	return out, nil
}

func (o *nodeOps) LookMessage(ctx context.Context, ask client.MessageAsk) (client.MessageLook, error) {
	return o.lookMessage(ctx, ask, func(e *tasks.Engine, of tasks.MessageAsk) (tasks.MessageLook, *tasks.Run, error) {
		x, err := e.LookMessage(ctx, ask.Task, of)
		return x, nil, err
	})
}

func (o *nodeOps) TestMessage(ctx context.Context, ask client.MessageAsk, with map[string]any) (client.MessageLook, error) {
	return o.lookMessage(ctx, ask, func(e *tasks.Engine, of tasks.MessageAsk) (tasks.MessageLook, *tasks.Run, error) {
		return e.TestMessage(o.runCtx(ctx), ask.Task, of, with, listBy(ctx))
	})
}

func (o *nodeOps) lookMessage(ctx context.Context, ask client.MessageAsk, look func(*tasks.Engine, tasks.MessageAsk) (tasks.MessageLook, *tasks.Run, error)) (client.MessageLook, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.MessageLook{}, err
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return client.MessageLook{}, err
	}
	systemsByName(ask.Task, conns)
	x, r, err := look(e, tasks.MessageAsk{Message: ask.Message, Step: ask.Step, N: ask.N, Language: ask.Language, Inputs: ask.Inputs, Tables: ask.Tables})
	if err != nil {
		return client.MessageLook{}, messageProblem(ctx, err)
	}
	lang := i18n.From(ctx)
	v := client.MessageLook{Name: x.Name, N: x.N, Of: x.Of, Language: x.Language, Subject: x.Subject, Text: x.Text, HTML: x.HTML, Hides: x.Hides, Asks: []client.MessageDetail{}}
	if x.LeftOut != nil {
		v.LeftOut = x.LeftOut.In(lang, nil)
	}
	if x.Note != nil {
		v.Note = x.Note.In(lang, nil)
	}
	if r != nil {
		v.Run = r.ID
	}
	tx := texts{lang: lang, module: o.moduleOf(x.Conn.Connector)}
	to, channel := o.reachThrough(x.Conn.ID)
	for _, in := range x.Asks {
		d := client.MessageDetail{Key: in.Key, Label: detailLabel(tx, in, in.Key), Type: in.Type, Required: in.Required}
		switch in.Key {
		case "to":
			d.Preset = to
		case "channel":
			d.Preset = channel
		}
		v.Asks = append(v.Asks, d)
	}
	return v, nil
}

// reachThrough is where the person is reached over the connection: their addresses, or a channel.
func (o *nodeOps) reachThrough(conn string) (to, channel string) {
	_, data, err := o.open()
	if err != nil || conn == "" {
		return "", ""
	}
	for _, w := range data.Settings.Reaching().Ways {
		if w.Connection == conn {
			return strings.Join(w.To, ", "), w.Channel
		}
	}
	return "", ""
}

func (o *nodeOps) WaitingMessages(ctx context.Context) ([]client.WaitingMessage, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	all, err := e.Held()
	if err != nil {
		return nil, err
	}
	lang, out := i18n.From(ctx), []client.WaitingMessage{}
	for _, m := range all {
		v := client.WaitingMessage{ID: m.ID, Task: m.Task, Run: m.Run, Message: m.Message, Thing: m.Thing, System: m.Conn,
			Details: []client.TaskDetail{}, At: m.At, Until: m.At.Add(tasks.HeldFor), State: m.State}
		tx := texts{lang: lang, module: o.moduleOf(m.Connector)}
		v.Title, v.Step = tx.of(m.Title), tx.of(m.Step)
		var form []contract.TaskInput
		if d, err := e.Def(ctx, tasks.PrefixAction+m.Conn+":"+m.Action); err == nil {
			form = d.Inputs
		}
		for _, k := range slices.Sorted(maps.Keys(m.Input)) {
			in := contract.TaskInput{Key: k}
			if i := slices.IndexFunc(form, func(x contract.TaskInput) bool { return x.Key == k }); i >= 0 {
				in = form[i]
			}
			v.Details = append(v.Details, client.TaskDetail{Label: detailLabel(tx, in, k), Kind: "always", Says: sayInput(lang, in.Type, m.Input[k])})
		}
		if m.Why != nil {
			v.Why = m.Why.In(lang, nil)
		}
		out = append(out, v)
	}
	return out, nil
}

func (o *nodeOps) SendMessages(ctx context.Context, ids []string, all, again bool) ([]client.WaitingMessage, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	switch {
	case all == (len(ids) > 0):
		return nil, client.Problemf(http.StatusBadRequest, "Say which messages to send, or all of them.")
	case len(ids) == 1:
		if _, err := e.SendHeld(o.runCtx(ctx), ids[0], listBy(ctx), again); err != nil {
			return nil, messageProblem(ctx, err)
		}
	default:
		by, runCtx := listBy(ctx), o.runCtx(ctx)
		go func() {
			if _, err := e.SendAllHeld(runCtx, ids, by, nil); err != nil {
				o.log.Warn("the messages that wait could not all be sent", "error", err)
			}
		}()
	}
	return o.WaitingMessages(ctx)
}

func (o *nodeOps) DropMessages(ctx context.Context, ids []string) ([]client.WaitingMessage, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := e.DropHeld(id, listBy(ctx)); err != nil && !errors.Is(err, tasks.ErrNotFound) {
			return nil, messageProblem(ctx, err)
		}
	}
	return o.WaitingMessages(ctx)
}
