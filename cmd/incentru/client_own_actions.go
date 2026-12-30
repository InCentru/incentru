// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/mcp"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// removeAction is how the activity log names the removal of an added action.
const removeAction = "remove_action"

// ownPlace is a system people add actions to, with its integration as it is now.
type ownPlace struct {
	conn    local.Connection
	data    local.Data
	inForce locks.Locks
	reg     *connector.Registry
	c       connector.Connector
	m       *contract.Module
}

// ownPlace finds the system called name. Its integration can be missing, or one that takes no
// actions: m is then nil.
func (o *nodeOps) ownPlace(name string) (ownPlace, error) {
	_, data, err := o.open()
	if err != nil {
		return ownPlace{}, err
	}
	i := data.Find(name)
	if i < 0 {
		return ownPlace{}, noSystem(name)
	}
	p := ownPlace{conn: data.Connections[i], data: data}
	if p.inForce, p.reg, err = nodeLocks(o.directory, o.locksFile, o.getenv); err != nil {
		return p, err
	}
	if c, ok := p.reg.Get(p.conn.Connector); ok && connector.Extendable(c) {
		p.c, p.m = c, connector.ModuleOf(c)
	}
	return p, nil
}

// plain is what an action does, with the undo's title in the person's language.
func (p ownPlace) plain(ctx context.Context, a *contract.Action) connector.Plain {
	v := connector.Describe(p.m, a, extras.Others(p.m))
	v.Undo = p.m.T(i18n.From(ctx), v.Undo)
	return v
}

func (o *nodeOps) missing() (extras.MissingStore, error) {
	store, _, err := o.open()
	if err != nil {
		return extras.MissingStore{}, err
	}
	s := extras.MissingStore{Dir: o.directory}
	if store.HasKey() {
		s.Key, err = store.Key()
	}
	return s, err
}

func (o *nodeOps) OwnActions(ctx context.Context, system string) (client.OwnActions, error) {
	p, err := o.ownPlace(system)
	if err != nil {
		return client.OwnActions{}, err
	}
	out := client.OwnActions{Integration: p.conn.Connector, Can: p.m != nil && o.mayAdd(ctx) == nil,
		Actions: []client.OwnAction{}, Undo: []client.OwnUndoChoice{}}
	if enrolled(o.directory) {
		return out, nil // none is in use there
	}
	_, broken := extras.Apply(knownConnectors(o.directory, nil), o.directory)
	for _, b := range broken {
		if b.Integration == p.conn.Connector {
			out.Broken = append(out.Broken, client.OwnBroken{Key: b.Key, Why: b.Why})
		}
	}
	if p.m == nil {
		return out, nil
	}
	if out.CanSave = out.Can && p.conn.Connector == savable; out.CanSave {
		out.KeyHeader = namesHeader(p.conn)
	}
	if u := connector.OwnBase(p.c, p.conn.Config); u != nil {
		out.Base = u.String()
	}
	for _, c := range p.data.Connections {
		if c.Connector == p.conn.Connector && c.ID != p.conn.ID {
			out.Also = append(out.Also, c.Name)
		}
	}
	lang := i18n.From(ctx)
	uses := o.ownUses(p)
	for _, key := range p.m.ActionKeys() {
		a := p.m.Actions[key]
		if !a.ReadOnly && !a.Expert {
			out.Undo = append(out.Undo, client.OwnUndoChoice{Key: key, Title: cmp.Or(p.m.T(lang, a.Title), key), Needs: slices.Concat([]string{}, connector.Needs(a))})
		}
		if !a.Own {
			continue
		}
		bare := key[len(contract.OwnPrefix):]
		v := client.OwnAction{Key: bare, Plain: p.plain(ctx, a), UsedBy: uses[key]}
		if same := connector.Same(p.m, bare, a); same != "" {
			v.Same = cmp.Or(p.m.T(lang, p.m.Official().Actions[same].Title), same)
		}
		out.Actions = append(out.Actions, v)
	}
	if !p.inForce.NoReveal {
		notes, err := o.missing()
		if err != nil {
			return out, err
		}
		list, err := notes.List(p.conn.ID)
		if err != nil {
			return out, err
		}
		for _, n := range list {
			out.Missing = append(out.Missing, client.OwnMissing{ID: n.ID, Need: n.Need, Why: n.Why, Times: n.Times, Last: n.Last, Tool: n.Tool})
		}
	}
	st, _, err := o.approvals()
	if err != nil || st == nil {
		return out, err
	}
	waiting, err := st.List()
	if err != nil {
		return out, err
	}
	for _, c := range waiting {
		var d extras.Draft
		if c.Tool != mcp.ToolAddAction || c.State != approval.Pending || c.Connection != p.conn.Name || json.Unmarshal([]byte(c.Input), &d) != nil {
			continue
		}
		if a, err := d.Check(p.reg); err == nil {
			out.Drafts = append(out.Drafts, client.OwnDraft{Approval: c.ID, Plain: p.plain(ctx, a), Need: c.Why, Tool: c.AITool, Expires: c.Expires})
		}
	}
	return out, nil
}

// ownUses are the names of the tasks, the routines and the added actions that use an added action of p,
// by its key.
func (o *nodeOps) ownUses(p ownPlace) map[string][]string {
	out := map[string][]string{}
	use := func(key, by string) {
		if a := p.m.Actions[key]; a != nil && a.Own && !slices.Contains(out[key], by) {
			out[key] = append(out[key], by)
		}
	}
	for _, f := range ownTasks(o.directory, o.locksFile).List() {
		var walk func([]contract.OwnStep)
		walk = func(steps []contract.OwnStep) {
			for _, s := range steps {
				if f.Task.Systems[s.System].Integration == p.conn.Connector {
					use(s.Action, f.Task.Name)
				}
				if s.Each != nil {
					walk(s.Each.Steps)
				}
			}
		}
		walk(f.Task.Steps)
	}
	var runs []routines.Item
	re, err := o.routineEngine()
	if err == nil {
		runs, err = re.List()
	}
	if err != nil {
		o.log.Warn("the routines that use an added action could not be read", "error", err)
	}
	for _, r := range runs {
		for _, d := range r.Do {
			if d.Task == nil {
				continue
			}
			on, key, _ := strings.Cut(strings.TrimPrefix(d.Task.ID, tasks.PrefixAction), ":")
			if i := p.data.Find(on); i >= 0 && p.data.Connections[i].Connector == p.conn.Connector {
				use(key, r.Name)
			}
		}
	}
	for _, key := range p.m.ActionKeys() {
		if a := p.m.Actions[key]; a.Own {
			use(a.Undo.Action, a.Title)
			if a.Preview != nil {
				use(a.Preview.Read, a.Title)
			}
		}
	}
	return out
}

// ownDraft makes the action of a form for the system p.
func (o *nodeOps) ownDraft(p ownPlace, f extras.Form) (extras.Draft, []extras.FormProblem, error) {
	if p.m == nil {
		return extras.Draft{}, nil, client.Problemf(http.StatusConflict, "No actions can be added to this system.")
	}
	taken := extras.Store{Dir: o.directory}.Taken(p.conn.Connector)
	key, raw, problems := extras.FromForm(p.m, extras.Others(p.m), func(k string) bool { return taken[k] }, f)
	return extras.Draft{Connection: p.conn.Name, Integration: p.conn.Connector, Key: key, Action: raw}, problems, nil
}

// formDraft is ownDraft for an action that is kept or tried now, so what is wrong with it is an error.
func (o *nodeOps) formDraft(ctx context.Context, system string, f extras.Form) (extras.Draft, ownPlace, error) {
	if err := o.mayAdd(ctx); err != nil {
		return extras.Draft{}, ownPlace{}, err
	}
	p, err := o.ownPlace(system)
	if err != nil {
		return extras.Draft{}, p, err
	}
	if p.inForce.Connectors != nil && !slices.Contains(*p.inForce.Connectors, p.conn.Connector) {
		// allowDraft says so and records it. There is no integration here to check the form with.
		_, err = o.allowDraft(ctx, extras.Draft{Integration: p.conn.Connector}, p.inForce)
		return extras.Draft{}, p, err
	}
	d, problems, err := o.ownDraft(p, f)
	if err != nil {
		return d, p, err
	}
	if len(problems) > 0 {
		return d, p, &client.Problem{Status: http.StatusBadRequest, Message: problems[0].Msg.In(i18n.From(ctx), nil)}
	}
	_, err = o.allowDraft(ctx, d, p.inForce)
	return d, p, err
}

func (o *nodeOps) CheckOwnAction(ctx context.Context, system string, f extras.Form) (client.OwnActionCheck, error) {
	if err := o.mayAdd(ctx); err != nil {
		return client.OwnActionCheck{}, err
	}
	p, err := o.ownPlace(system)
	if err != nil {
		return client.OwnActionCheck{}, err
	}
	d, problems, err := o.ownDraft(p, f)
	if err != nil {
		return client.OwnActionCheck{}, err
	}
	out := client.OwnActionCheck{Key: d.Key}
	for _, x := range problems {
		out.Problems = append(out.Problems, client.OwnProblem{Field: x.Field, Text: x.Msg.In(i18n.From(ctx), nil)})
	}
	if len(problems) == 0 {
		a, err := d.Check(p.reg)
		if err != nil {
			return out, client.Problemf(http.StatusConflict, "This action can't be added: %s", err.Error())
		}
		plain := p.plain(ctx, a)
		out.Plain = &plain
	}
	return out, nil
}

func (o *nodeOps) KeepOwnAction(ctx context.Context, system string, f extras.Form, missing string) (client.OwnActionKept, error) {
	d, p, err := o.formDraft(ctx, system, f)
	if err != nil {
		return client.OwnActionKept{}, err
	}
	if err := (extras.Store{Dir: o.directory}).Save(d.Integration, d.Key, d.Action); err != nil {
		o.log.Warn("an action could not be kept", "error", err)
		return client.OwnActionKept{}, client.Problemf(http.StatusInternalServerError, "The action could not be saved on this computer: %s", err.Error())
	}
	o.ownChanged(ctx, p.conn.Name, mcp.ToolAddAction)
	if missing != "" {
		if err := o.ForgetMissing(ctx, missing); err != nil {
			o.log.Warn("what an AI tool was missing could not be dropped", "error", err)
		}
	}
	name := contract.OwnPrefix + d.Key
	return client.OwnActionKept{Key: name, ID: tasks.PrefixAction + p.conn.Name + ":" + name}, nil
}

// ownChanged writes in the activity log that an action was added or removed in the app.
func (o *nodeOps) ownChanged(ctx context.Context, system, what string) {
	app, appKey := appBy(ctx)
	o.recordActivity(activity.Entry{Time: time.Now(), Tool: activity.ClientTool, Connection: system, Action: what,
		Change: true, OK: true, App: app, AppKey: appKey})
}

func (o *nodeOps) RemoveOwnAction(ctx context.Context, integration, key string) error {
	if !o.manages(ctx) {
		return client.Problemf(http.StatusForbidden, "Only somebody who manages this computer can remove an action.")
	}
	switch err := (extras.Store{Dir: o.directory}).Remove(integration, key); {
	case errors.Is(err, extras.ErrNone):
		return client.Problemf(http.StatusNotFound, "This action is no longer here.")
	case err != nil:
		return err
	}
	o.ownChanged(ctx, "", removeAction)
	return nil
}

func (o *nodeOps) ForgetMissing(_ context.Context, id string) error {
	notes, err := o.missing()
	if err != nil {
		return err
	}
	return notes.Remove(func(_, x string) bool { return x == id })
}

// trialTime is how long an action can be tried before the person has to ask for it again.
const trialTime = 30 * time.Minute

// actionTrial is an action that runs without being kept, on an engine of its own: no other one knows
// it. Its runs are kept with the others, where they are followed and undone.
type actionTrial struct {
	id, task string
	draft    extras.Draft
	engine   *tasks.Engine
	until    time.Time
}

func (o *nodeOps) TryOwnAction(ctx context.Context, system string, f *extras.Form, approvalID string) (client.OwnActionTrial, error) {
	d, err := o.triedDraft(ctx, system, f, approvalID)
	if err != nil {
		return client.OwnActionTrial{}, err
	}
	// The run is followed and undone through the engine of the kept actions, which finds it in the
	// store, and without a key there is no store.
	if err := ensureLocalKey(o.directory); err != nil {
		return client.OwnActionTrial{}, err
	}
	if _, err := o.taskEngine(); err != nil { // makes what both engines share
		return client.OwnActionTrial{}, err
	}
	cache, err := o.index()
	if err != nil {
		return client.OwnActionTrial{}, err
	}
	e, err := newTaskEngine(o.directory, o.locksFile, o.getenv, o.log, o.taskFinished, o.made, cache, d.Apply)
	if err != nil {
		return client.OwnActionTrial{}, err
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return client.OwnActionTrial{}, err
	}
	t := &actionTrial{id: hex.EncodeToString(id[:]), task: tasks.PrefixAction + d.Connection + ":" + contract.OwnPrefix + d.Key,
		draft: *d, engine: e, until: time.Now().Add(trialTime)}
	form, err := o.formOf(ctx, e, t.task)
	if err != nil {
		return client.OwnActionTrial{}, err
	}
	// What these need is asked of the engine of the kept actions.
	form.CanSchedule, form.Suggests = false, false
	for i := range form.Inputs {
		form.Inputs[i].Within = ""
	}
	o.trialMu.Lock()
	o.trial = t
	o.trialMu.Unlock()
	return client.OwnActionTrial{ID: t.id, Form: form}, nil
}

// triedDraft is the action to try: a form's, or the one a change waiting for approval adds.
func (o *nodeOps) triedDraft(ctx context.Context, system string, f *extras.Form, approvalID string) (*extras.Draft, error) {
	if f != nil {
		d, _, err := o.formDraft(ctx, system, *f)
		return &d, err
	}
	st, inForce, err := o.approvals()
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, errNoChange
	}
	c, err := st.Find(approvalID)
	if err != nil {
		return nil, errNoChange
	}
	d, err := o.draftFor(ctx, c, inForce)
	if err == nil && d == nil {
		err = client.Problemf(http.StatusConflict, "This change was already decided.")
	}
	return d, err
}

// trialOf is the trial with the id, held once more to what this computer allows now.
func (o *nodeOps) trialOf(ctx context.Context, id string) (*actionTrial, error) {
	o.trialMu.Lock()
	t := o.trial
	if t != nil && !time.Now().Before(t.until) {
		t, o.trial = nil, nil
	}
	o.trialMu.Unlock()
	if t == nil || t.id != id {
		return nil, client.Problemf(http.StatusGone, "This try is over. Start it again.")
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return nil, err
	}
	if _, err := o.allowDraft(ctx, t.draft, inForce); err != nil {
		return nil, err
	}
	return t, nil
}

func (o *nodeOps) PreviewTrial(ctx context.Context, id string, req client.TaskRequest) (client.TaskPlan, error) {
	t, err := o.trialOf(ctx, id)
	if err != nil {
		return client.TaskPlan{}, err
	}
	return o.previewOn(ctx, t.engine, t.task, client.TaskRequest{Inputs: req.Inputs})
}

func (o *nodeOps) RunTrial(ctx context.Context, id, plan string, overBrake bool) (client.TaskRun, error) {
	t, err := o.trialOf(ctx, id)
	if err != nil {
		return client.TaskRun{}, err
	}
	return o.startOn(ctx, t.engine, plan, time.Time{}, overBrake,
		func(context.Context, context.Context, *tasks.Engine, string, tasks.By, time.Time, []rules.Need) (*tasks.Run, error) {
			return nil, client.Problemf(http.StatusConflict, "This needs somebody else's OK, so it can't be tried before it is kept.")
		})
}
