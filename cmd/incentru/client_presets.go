// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// sampleSize and sampleTime bound what the privacy preview reads from a system.
const (
	sampleSize = 20
	sampleTime = 20 * time.Second
)

// presetView fills in the presets, the class rules and the classes of the Client's view.
func presetView(ctx context.Context, v *client.MaskingView, data local.Data, floor string) {
	s := localSettings(data.Settings.Masking)
	if key, exact, _ := s.PresetOn(""); exact {
		v.Preset = key
	}
	v.Presets = []client.PresetView{}
	for _, p := range masking.Presets {
		level, rules := p.EverySystem()
		allowed := len(masking.Settings{Level: level, ClassRules: rules, Floor: floor}.Loosened()) == 0
		pv := client.PresetView{Key: p.Key, Title: i18n.Tc(ctx, p.Title), Help: i18n.Tc(ctx, p.Help), Rules: map[string]string{}, Allowed: allowed}
		for c, r := range p.Rules {
			pv.Rules[string(c)] = r
		}
		v.Presets = append(v.Presets, pv)
	}
	v.ClassRules = []client.ClassRule{}
	if m := data.Settings.Masking; m != nil {
		for _, r := range m.ClassRules {
			v.ClassRules = append(v.ClassRules, client.ClassRule{Class: r.Class, Rule: r.Rule, Connection: connName(data, r.ConnectionID)})
		}
	}
	v.ClassInfo = []client.ClassInfo{}
	for _, c := range append(slices.Clone(masking.RuledClasses), masking.Credential) {
		t := masking.ClassTexts[c]
		rules := masking.ClassRules(c)
		if rules == nil {
			rules = []string{masking.Never}
		}
		v.ClassInfo = append(v.ClassInfo, client.ClassInfo{Class: string(c), Title: i18n.Tc(ctx, t.Title), Why: i18n.Tc(ctx, t.Why), Rules: rules})
	}
}

// connName is the name of the connection with id, the id when there is none, "" for "".
func connName(data local.Data, id string) string {
	if i := data.FindID(id); id != "" && i >= 0 {
		return data.Connections[i].Name
	}
	return id
}

// recommendedView is what mod recommends for connection c, as the Client shows it, or nil.
func recommendedView(ctx context.Context, data local.Data, c local.Connection, mod *connector.Module) *client.Recommended {
	rules, exc, ok := recommendedPrivacy(mod, c.ID)
	if !ok {
		return nil
	}
	with := data
	if m := data.Settings.Masking; m != nil {
		cp := *m
		cp.ClassRules, cp.Exceptions = slices.Clone(m.ClassRules), slices.Clone(m.Exceptions)
		with.Settings.Masking = &cp
	}
	setRecommended(&with, c, mod)
	rec := &client.Recommended{Preset: mod.Privacy.Preset, Rules: map[string]string{}, ClassRules: []client.ClassRule{},
		Exceptions: []client.Exception{}, Why: map[string]string{}}
	if rec.Preset == "" {
		rec.Preset = masking.RecommendedPreset
	}
	for _, r := range rules {
		rec.Rules[r.Class] = r.Rule
	}
	for class, d := range mod.Privacy.Defaults {
		rec.Why[class] = i18n.Tc(ctx, d.Why)
	}
	var want, have []local.ClassRule
	for _, r := range with.Settings.Masking.ClassRules {
		if r.ConnectionID == c.ID {
			want = append(want, r)
			rec.ClassRules = append(rec.ClassRules, client.ClassRule{Class: r.Class, Rule: r.Rule, Connection: c.Name})
		}
	}
	rec.InForce = true
	if m := data.Settings.Masking; m != nil {
		for _, r := range m.ClassRules {
			if r.ConnectionID == c.ID {
				have = append(have, r)
			}
		}
		for _, e := range exc {
			if !slices.Contains(m.Exceptions, e) {
				rec.InForce = false
			}
		}
	} else if len(exc) > 0 {
		rec.InForce = false
	}
	for _, e := range exc {
		rec.Exceptions = append(rec.Exceptions, client.Exception{Field: e.Field, Rule: e.Rule, Connection: c.Name})
	}
	if len(want) != len(have) || slices.ContainsFunc(want, func(r local.ClassRule) bool { return !slices.Contains(have, r) }) {
		rec.InForce = false
	}
	return rec
}

// classWords names a class for a message.
func classWords(class string) string {
	if t, ok := masking.ClassTexts[masking.Class(class)]; ok {
		return t.Title
	}
	return "That kind of field"
}

// sampleSources are the module's read-only actions whose required inputs all have a default in
// the input schema, the ones that list or search first.
func sampleSources(mod *connector.Module) []client.SampleSource {
	if mod == nil {
		return nil
	}
	var out []client.SampleSource
	for _, key := range mod.ActionKeys() {
		a := mod.Actions[key]
		if a == nil || !a.ReadOnly || len(a.Require) > 0 || len(sampleInput(a.InputSchema)) < len(required(a.InputSchema)) {
			continue
		}
		title := a.Title
		if title == "" {
			title = strings.ReplaceAll(key, "_", " ")
		}
		out = append(out, client.SampleSource{Action: key, Title: title})
	}
	first := func(s client.SampleSource) int {
		if strings.HasPrefix(s.Action, "list") || strings.HasPrefix(s.Action, "search") {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b client.SampleSource) int { return first(a) - first(b) })
	return out
}

// required lists the required inputs of an input schema.
func required(schema map[string]any) []string {
	var out []string
	list, _ := schema["required"].([]any)
	for _, r := range list {
		if s, ok := r.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// sampleInput is the input that reads records: each required input set to its default.
func sampleInput(schema map[string]any) map[string]any {
	in := map[string]any{}
	props, _ := schema["properties"].(map[string]any)
	for _, r := range required(schema) {
		if p, ok := props[r].(map[string]any); ok {
			if d, ok := p["default"]; ok {
				in[r] = d
			}
		}
	}
	return in
}

// sampleRecords finds the records in an action's output: the output itself when it is a list,
// else the list of records an object holds whose first record has the most plain values (a
// list of rows rather than of nested entries), else the object itself.
func sampleRecords(out any) []map[string]any {
	records := []map[string]any{}
	add := func(list []any) {
		for _, item := range list {
			if m, ok := item.(map[string]any); ok && len(records) < sampleSize {
				records = append(records, m)
			}
		}
	}
	switch v := out.(type) {
	case []any:
		add(v)
	case map[string]any:
		var best []any
		bestPlain := -1
		for _, k := range slices.Sorted(maps.Keys(v)) {
			l, ok := v[k].([]any)
			if !ok || len(l) == 0 {
				continue
			}
			first, ok := l[0].(map[string]any)
			if !ok {
				continue
			}
			plain := 0
			for _, x := range first {
				switch x.(type) {
				case string, float64, bool:
					plain++
				}
			}
			if plain > bestPlain {
				best, bestPlain = l, plain
			}
		}
		if best != nil {
			add(best)
		} else {
			records = append(records, v)
		}
	}
	return records
}

func (o *nodeOps) Sample(ctx context.Context, name, action string) (client.SampleView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.SampleView{}, err
	}
	i := data.Find(name)
	if i < 0 || !o.manages(ctx) && !o.sees(ctx, data.Connections[i].ID) {
		return client.SampleView{}, noSystem(name)
	}
	c := data.Connections[i]
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.SampleView{}, err
	}
	mod := registry.Module(c.Connector)
	v := client.SampleView{Sources: sampleSources(mod), Records: []map[string]any{}}
	if v.Sources == nil {
		v.Sources = []client.SampleSource{}
	}
	if len(v.Sources) == 0 {
		v.Problem = i18n.Tc(ctx, "This system has no way to read records without being told what to look for, so the preview shows an invented record.")
		return v, nil
	}
	if action == "" {
		action = v.Sources[0].Action
	}
	if !slices.ContainsFunc(v.Sources, func(s client.SampleSource) bool { return s.Action == action }) {
		return client.SampleView{}, client.Problemf(http.StatusBadRequest, "Records can't be read with %q.", action)
	}
	v.Action = action
	input, err := json.Marshal(sampleInput(mod.InputSchema(action)))
	if err != nil {
		return client.SampleView{}, err
	}
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Sample, System: c.Name})
	defer job.End()
	ctx, cancel := context.WithTimeout(ctx, sampleTime)
	defer cancel()
	r, err := runOnConnection(ctx, o.directory, o.locksFile, o.getenv, store, data, c, quietLog(), "local-sample-",
		func(conn *agentv2.Connection) *agentv2.Task {
			return &agentv2.Task{TimeoutMs: uint64(sampleTime.Milliseconds()), Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
				Connector: c.Connector, Action: action, InputJson: input, Connection: conn}}}
		})
	if ctx.Err() == context.Canceled {
		return v, stoppedProblem(ctx)
	}
	switch {
	case err != nil:
		v.Problem = problemSentence(ctx, classifyFailure(0, err.Error()))
	case r.GetFailed() != nil:
		f := r.GetFailed().GetError()
		v.Problem = problemSentence(ctx, classifyFailure(f.GetCode(), f.GetMessage()))
	default:
		var out any
		if err := json.Unmarshal(r.GetSucceeded().GetOutputJson(), &out); err != nil {
			v.Problem = i18n.Tc(ctx, "The system's answer could not be read.")
			break
		}
		if v.Records = sampleRecords(out); len(v.Records) == 0 {
			v.Problem = i18n.Tc(ctx, "The system has no records to show yet.")
		}
	}
	return v, nil
}
