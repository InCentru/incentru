// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package extras

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
)

// Draft is an action somebody proposes to add, as it waits for the user's yes: what is kept then
// is exactly what the user was shown.
type Draft struct {
	Connection  string          `json:"connection"`
	Integration string          `json:"integration"`
	Key         string          `json:"key"`
	Action      json.RawMessage `json:"action"`
}

// ErrNotExtendable is why nothing can be added to an integration that talks to its system in
// another way than web requests.
var ErrNotExtendable = errors.New("actions can be added only to an integration that talks to its system in web requests, and this one does not")

// Others are the actions the user added beside m, by the key they go by.
func Others(m *contract.Module) map[string]*contract.Action {
	out := maps.Clone(m.Actions)
	maps.DeleteFunc(out, func(_ string, a *contract.Action) bool { return !a.Own })
	return out
}

// Check reads the draft's action and holds it to connector.CheckAction beside what reg has now.
// The error says everything that is wrong.
func (d Draft) Check(reg *connector.Registry) (*contract.Action, error) {
	c, ok := reg.Get(d.Integration)
	if !ok {
		return nil, fmt.Errorf("there is no integration %s here", d.Integration)
	}
	m := connector.ModuleOf(c)
	if m == nil || !connector.Extendable(c) {
		return nil, ErrNotExtendable
	}
	if len(d.Action) > MaxSize {
		return nil, fmt.Errorf("an added action has at most %d KiB", MaxSize>>10)
	}
	a, err := contract.ParseAction(d.Action)
	if err != nil {
		return nil, err
	}
	if problems := connector.CheckAction(m, d.Key, a, Others(m)); connector.Failed(problems) {
		return nil, errors.New(failures(problems))
	}
	return a, nil
}
