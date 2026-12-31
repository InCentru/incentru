// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
)

// setupTimeoutS bounds one summary of a model set up from the Client: the first answer also
// loads the model into memory, which takes a while on a computer without a graphics card.
const setupTimeoutS = 120

// setupJob is one setup of a local model, started from the Client.
type setupJob struct {
	app    localmodel.App
	choice localmodel.Choice
	phase  string // download, test, done, failed or cancelled
	done   int64
	total  int64
	// problem says why it failed, note what to know once it is done.
	problem, note *client.Problem
	tried         any
	cancel        context.CancelFunc
}

func (j *setupJob) running() bool {
	return j != nil && (j.phase == "download" || j.phase == "test")
}

// apps are the programs the setup looks for.
func (o *nodeOps) apps() []localmodel.App {
	if o.modelApps != nil {
		return o.modelApps
	}
	return localmodel.Apps
}

// summariesOn reports whether free text is summarised on every connection by default.
func summariesOn(m *local.Masking) bool {
	if m == nil {
		return false
	}
	for _, r := range m.ClassRules {
		if r.Class == string(masking.FreeText) && r.ConnectionID == "" {
			return r.Rule == masking.Summary
		}
	}
	return false
}

// LocalModelSetup is what setting up a model would use, for the Client.
func (o *nodeOps) LocalModelSetup(ctx context.Context) (client.LocalModelSetupView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.LocalModelSetupView{}, err
	}
	mem := localmodel.TotalMemory()
	found := localmodel.Detect(ctx, o.apps())
	recommended := localmodel.Recommend(mem)
	v := client.LocalModelSetupView{
		MemoryGB:  float64(mem) / (1 << 30),
		Model:     localModelView(data.Settings.LocalModel),
		Summaries: summariesOn(data.Settings.Masking),
	}
	for _, f := range found {
		v.Apps = append(v.Apps, client.LocalModelApp{ID: f.ID, Name: f.Name, Running: f.Running, Models: f.Models, Download: f.Download})
	}
	for _, c := range localmodel.Choices {
		lc := client.LocalModelChoice{ID: c.ID, Name: c.Name, SizeGB: c.SizeGB, Recommended: c.ID == recommended.ID}
		for _, f := range found {
			if f.Running && f.Has(c.Model(f.App)) {
				lc.Installed = append(lc.Installed, f.ID)
			}
		}
		v.Choices = append(v.Choices, lc)
	}
	o.setupMu.Lock()
	defer o.setupMu.Unlock()
	if j := o.setup; j != nil {
		lang := i18n.From(ctx)
		job := &client.LocalModelJob{App: j.app.ID, AppName: j.app.Name, Choice: j.choice.ID, Name: j.choice.Name,
			Phase: j.phase, Done: j.done, Total: j.total, Tried: j.tried}
		if j.problem != nil {
			job.Problem, job.Detail = j.problem.In(lang), j.problem.Detail
		}
		if j.note != nil {
			job.Note = j.note.In(lang)
		}
		if j.tried != nil {
			job.Sample = sampleText
		}
		v.Job = job
	}
	return v, nil
}

// StartLocalModelSetup starts setting up a model, for the Client.
func (o *nodeOps) StartLocalModelSetup(ctx context.Context, edit client.LocalModelSetupEdit) (client.LocalModelSetupView, error) {
	choice, ok := localmodel.ChoiceByID(edit.Choice)
	if !ok {
		return client.LocalModelSetupView{}, client.Problemf(http.StatusBadRequest, "Choose one of the models offered.")
	}
	var app *localmodel.Found
	for _, f := range localmodel.Detect(ctx, o.apps()) {
		if f.ID == edit.App && f.Running {
			app = &f
			break
		}
	}
	if app == nil {
		return client.LocalModelSetupView{}, client.Problemf(http.StatusBadRequest,
			"That app is not open on this computer. Open it and try again.")
	}
	o.setupMu.Lock()
	if o.setup.running() {
		o.setupMu.Unlock()
		return client.LocalModelSetupView{}, client.Problemf(http.StatusConflict, "A model is already being set up.")
	}
	base := o.base
	if base == nil {
		base = context.Background()
	}
	jobCtx, cancel := context.WithCancel(base)
	job := &setupJob{app: app.App, choice: choice, phase: "download", cancel: cancel}
	o.setup = job
	o.setupMu.Unlock()
	go o.runSetup(jobCtx, job, app.Has(choice.Model(app.App)))
	return o.LocalModelSetup(ctx)
}

// CancelLocalModelSetup stops the setup that runs, for the Client.
func (o *nodeOps) CancelLocalModelSetup(ctx context.Context) (client.LocalModelSetupView, error) {
	o.setupMu.Lock()
	// Only the download can be stopped: once the model is being tried, it is saved when it works.
	if j := o.setup; j != nil && j.phase == "download" {
		j.cancel()
		j.phase = "cancelled"
	}
	o.setupMu.Unlock()
	return o.LocalModelSetup(ctx)
}

// runSetup downloads the model unless the app has it, tries and saves it, and turns summaries
// on.
func (o *nodeOps) runSetup(ctx context.Context, job *setupJob, installed bool) {
	defer job.cancel()
	update := func(f func()) bool {
		o.setupMu.Lock()
		defer o.setupMu.Unlock()
		if job.phase == "cancelled" {
			return false
		}
		f()
		return true
	}
	fail := func(p *client.Problem) {
		update(func() { job.phase, job.problem = "failed", p })
	}
	model := job.choice.Model(job.app)
	if !installed {
		var err error
		model, err = localmodel.Download(ctx, job.app, job.choice, func(done, total int64) {
			update(func() { job.done, job.total = done, total })
		})
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, localmodel.ErrNoSpace):
			fail(client.Problemf(0, "There is not enough free disk space for this model (about %.1f GB).", job.choice.SizeGB))
			return
		case errors.Is(err, localmodel.ErrNotAnswering):
			fail(client.Problemf(0, "%s stopped answering. Open it and try again.", job.app.Name))
			return
		case err != nil:
			p := client.Problemf(0, "The download did not finish. Check this computer's internet connection and try again.")
			p.Detail = err.Error()
			fail(p)
			return
		}
	}
	if !update(func() { job.phase = "test" }) {
		return
	}
	store, err := local.Open(o.directory)
	if err != nil {
		fail(client.Problemf(0, "%v", err))
		return
	}
	out, _, err := saveLocalModel(store, job.app.Base+"/v1", model, "", setupTimeoutS, false)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		fail(client.Problemf(0, "The model was downloaded but did not write a usable summary. Try again, or choose the smaller model."))
		o.log.Warn("the local model did not write a usable summary", "model", model, "err", err)
		return
	}
	var tried any
	if m, ok := out.(map[string]any); ok {
		tried = m["note"]
	}
	note, err := o.turnOnSummaries(store)
	if err != nil {
		fail(client.Problemf(0, "%v", err))
		return
	}
	update(func() { job.phase, job.note, job.tried = "done", note, tried })
}

// turnOnSummaries sets free text to be summarised on every connection, unless the owner's
// masking floor forbids it; then it returns what to tell the person.
func (o *nodeOps) turnOnSummaries(store *local.Store) (*client.Problem, error) {
	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	m := local.Masking{Level: masking.Masked}
	if data.Settings.Masking != nil {
		m = *data.Settings.Masking
		m.ClassRules = append([]local.ClassRule(nil), m.ClassRules...)
	}
	rule := local.ClassRule{Class: string(masking.FreeText), Rule: masking.Summary}
	replaced := false
	for i, r := range m.ClassRules {
		if r.Class == rule.Class && r.ConnectionID == "" {
			m.ClassRules[i], replaced = rule, true
		}
	}
	if !replaced {
		m.ClassRules = append(m.ClassRules, rule)
	}
	if _, err := checkMaskingFloor(m, o.directory, o.locksFile, o.getenv); err != nil {
		var refused lockRefusal
		if errors.As(err, &refused) {
			return client.Problemf(0, "This computer’s minimum does not allow summaries, so free text stays hidden."), nil
		}
		return nil, err
	}
	data.Settings.Masking = &m
	return nil, store.Save(data)
}
