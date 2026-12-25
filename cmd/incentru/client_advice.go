// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/advice"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

func (o *nodeOps) Recommendations(ctx context.Context) (client.RecommendationsView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.RecommendationsView{}, err
	}
	s, extra, err := o.adviceState(data)
	if err != nil {
		return client.RecommendationsView{}, err
	}
	s.Lang = i18n.From(ctx)
	return client.RecommendationsView{Items: advice.Evaluate(s, extra, data.Settings.Dismissed)}, nil
}

func (o *nodeOps) DismissRecommendation(ctx context.Context, id string, dismissed bool) (client.RecommendationsView, error) {
	if len(id) > 300 {
		return client.RecommendationsView{}, client.Problemf(http.StatusBadRequest, "That is not a recommendation.")
	}
	store, data, err := o.open()
	if err != nil {
		return client.RecommendationsView{}, err
	}
	d := slices.DeleteFunc(slices.Clone(data.Settings.Dismissed), func(x string) bool { return x == id })
	if dismissed {
		d = append(d, id)
	}
	data.Settings.Dismissed = d
	if err := store.Save(data); err != nil {
		return client.RecommendationsView{}, err
	}
	return o.Recommendations(ctx)
}

func (o *nodeOps) SetFirstRun(ctx context.Context, closed bool) (client.Overview, error) {
	store, data, err := o.open()
	if err != nil {
		return client.Overview{}, err
	}
	data.Settings.FirstRun = local.FirstRunOpen
	if closed {
		data.Settings.FirstRun = "closed"
	}
	if err := store.Save(data); err != nil {
		return client.Overview{}, err
	}
	return o.Overview(ctx)
}

// aiConnected says an AI tool uses this incentru, or is set up to.
func (o *nodeOps) aiConnected() bool {
	return activity.UsedByAI(o.directory) || aitools.Configured(aitoolsEnv(o.getenv), aitools.Name)
}

// adviceState gathers what the recommendations look at, and the rules of the connector modules
// the connections use.
func (o *nodeOps) adviceState(data local.Data) (advice.State, []advice.Rule, error) {
	inForce, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return advice.State{}, nil, err
	}
	s := advice.State{
		ApproveChanges: inForce.ApproveChanges, ReadOnly: inForce.ReadOnly,
		EgressLimited: len(inForce.Egress.Allow) > 0, LocalModelSet: data.Settings.LocalModel != nil,
		AIToolConfigured: aitools.Configured(aitoolsEnv(o.getenv), aitools.Name),
		UpdateLatest:     o.knownUpdate(),
		Withdrawn:        withdrawnAdvice(o.directory),
	}
	s.AIUsed = activity.UsedByAI(o.directory)
	ms := masking.Default(inForce.MaskingFloor)
	if data.Settings.Masking != nil {
		ms = masking.From(data.Settings.Masking.Proto(), inForce.MaskingFloor)
	}
	learned, err := agent.LoadFieldClasses(o.directory)
	if err != nil {
		o.log.Warn("the fields' classes cannot be read", "error", err)
	}
	o.mu.Lock()
	tests := maps.Clone(o.tests)
	o.mu.Unlock()

	var extra []advice.Rule
	seen := map[string]bool{}
	for _, c := range data.Connections {
		ac := advice.Conn{Name: c.Name, Connector: c.Connector, Config: map[string]string{}, Set: map[string]bool{}}
		if r, ok := tests[c.Name]; ok {
			ac.Tested, ac.Works = true, r.Works
			ac.Discovered = len(r.Found) > 0
		}
		l := learned[c.ID]
		ac.Discovered = ac.Discovered || len(l.Schema) > 0 || len(l.Fields) > 0 || len(c.Classes) > 0
		for _, row := range agent.Catalogue(i18n.English, o.directory, registry, c.ID, c.Connector, connectionSchema(c), ms) {
			if slices.Contains(row.From, agent.FromSchema) || slices.Contains(row.From, agent.FromResults) {
				ac.Discovered = true
			}
			if row.New {
				ac.ToReview++
			}
			if row.Class.Class == masking.FreeText && row.Rule == masking.Real {
				ac.AsWritten = append(ac.AsWritten, row.Field)
			}
			if row.Rule == masking.Summary {
				s.SummaryChosen = true
			}
		}
		for k, v := range c.Config {
			if v == nil || v == "" {
				continue
			}
			ac.Set[k] = true
			if local.IsSecret(v) || masking.SecretShaped(k) {
				continue
			}
			switch v.(type) {
			case string, bool, float64, int, int64:
				ac.Config[k] = fmt.Sprint(v)
			}
		}
		s.Connections = append(s.Connections, ac)
		if mod := registry.Module(c.Connector); mod != nil && !seen[c.Connector] {
			seen[c.Connector] = true
			for _, r := range mod.Recommendations {
				extra = append(extra, advice.ModuleRule(c.Connector, mod, r))
			}
		}
	}
	return s, extra, nil
}

// knownUpdate is the newer release the owner's last look found. An enrolled node updates as its
// organisation says, so it has none to recommend.
func (o *nodeOps) knownUpdate() string {
	if enrolled(o.directory) {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.newer
}

// noteUpdate keeps what a look for a newer release found.
func (o *nodeOps) noteUpdate(c client.UpdateCheck) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.newer = ""
	if c.Newer {
		o.newer = c.Latest
	}
}

// withdrawnAdvice lists the installed integrations whose version the marketplace index kept on
// this machine marks withdrawn. It reads no network.
func withdrawnAdvice(directory string) []advice.Withdrawn {
	src := integrations.Source{CacheDir: integrations.CacheDir(directory), Keys: integrationKeys}
	ix, err := src.Cached()
	if err != nil || ix == nil {
		return nil
	}
	installed, _ := integrations.Load(integrations.Dir(directory), integrationKeys)
	var out []advice.Withdrawn
	for _, w := range withdrawnInstalled(installed, ix) {
		out = append(out, advice.Withdrawn(w))
	}
	return out
}
