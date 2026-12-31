// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"slices"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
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
