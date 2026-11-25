// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/values"
)

// The node resolves values and conditions itself: a task may carry a node's
// configuration unresolved, with Task.scope, in place of values the control plane resolved. The
// agent turns the unresolved forms into the resolved ones before it runs anything, so the code
// that fills secret slots, refuses connection secrets and scrubs outputs runs unchanged.

// maxReceiveBytes is the largest message the agent accepts: a scope can exceed 4 MiB.
const maxReceiveBytes = 64 << 20

// resolutionError is a value or condition that did not resolve. Its message names references,
// keys, paths and expressions, never a value from the run.
type resolutionError struct{ msg string }

func (e *resolutionError) Error() string { return e.msg }

func unresolved(err error) error {
	var re *values.ResolutionError
	var de values.DataOpError
	switch {
	case errors.As(err, &re):
		return &resolutionError{re.Msg}
	case errors.As(err, &de):
		return &resolutionError{de.Msg}
	}
	return &resolutionError{"the value does not resolve"}
}

// unresolvedForm reports whether a task carries anything the agent resolves itself.
func unresolvedForm(t *agentv2.Task) bool {
	switch k := t.GetKind().(type) {
	case *agentv2.Task_Invoke:
		return len(k.Invoke.GetConfigJson()) > 0
	case *agentv2.Task_Surface:
		return len(k.Surface.GetConfigJson()) > 0
	case *agentv2.Task_ForEach:
		return k.ForEach.GetInvoke() != nil || len(k.ForEach.GetItemsJson()) > 0
	}
	return false
}

// checkValues releases the shapes the agent cannot run: an Invoke or Surface in both forms, a
// ForEach in both forms or half of the unresolved one, and a data operation it does not know.
func (a *Agent) checkValues(t *agentv2.Task) bool {
	both := func(inv *agentv2.Invoke) bool {
		return len(inv.GetInputJson()) > 0 && len(inv.GetConfigJson()) > 0
	}
	switch k := t.GetKind().(type) {
	case *agentv2.Task_Invoke:
		return !both(k.Invoke)
	case *agentv2.Task_Surface:
		return !(len(k.Surface.GetValueJson()) > 0 && len(k.Surface.GetConfigJson()) > 0)
	case *agentv2.Task_ForEach:
		fe := k.ForEach
		if fe.GetInvoke() == nil && len(fe.GetItemsJson()) == 0 {
			return true
		}
		if fe.GetInvoke() == nil || len(fe.GetItemsJson()) == 0 || len(fe.GetItems()) > 0 || both(fe.GetInvoke()) {
			return false
		}
		_, _, ok := a.cfg.Registry.Action(fe.GetInvoke().GetConnector(), fe.GetInvoke().GetAction())
		return ok
	case *agentv2.Task_Compute:
		if op := k.Compute.GetDataOp(); op != nil {
			for _, known := range values.DataOps() {
				if known == op.GetOp() {
					return true
				}
			}
			return false
		}
		return k.Compute.GetKind() != nil
	}
	return true
}

// scopeOf decodes the task's scope. Each step's output becomes `{"output": <value>}`. The
// sealed blobs open under key and replace their markers first (rundata.Expand); one that does not
// open fails with rundata.ErrOpen.
func scopeOf(t *agentv2.Task, key *rundata.Key) (*values.Scope, error) {
	sc := t.GetScope()
	s := &values.Scope{Inputs: map[string]any{}, Vars: map[string]any{}, Steps: map[string]any{}}
	blobs, err := openSealed(sc.GetSealed(), key)
	if err != nil {
		return nil, err
	}
	if raw := sc.GetInputsJson(); len(raw) > 0 {
		v, err := values.Decode(raw)
		v = rundata.Expand(v, blobs)
		inputs, ok := v.(map[string]any)
		if err != nil || !ok {
			return nil, &resolutionError{"the scope's inputs are not a JSON object"}
		}
		s.Inputs = inputs
	}
	for name, raw := range sc.GetVarsJson() {
		v, err := values.Decode(raw)
		if err != nil {
			return nil, &resolutionError{fmt.Sprintf("the scope's variable %q is not JSON", name)}
		}
		s.Vars[name] = rundata.Expand(v, blobs)
	}
	for node, raw := range sc.GetStepsJson() {
		v, err := values.Decode(raw)
		if err != nil {
			return nil, &resolutionError{fmt.Sprintf("the scope's output of step %q is not JSON", node)}
		}
		s.Steps[node] = map[string]any{"output": rundata.Expand(v, blobs)}
	}
	return s, nil
}

// openSealed opens each blob of a scope: marker id → its value.
func openSealed(sealed map[string]*agentv2.SealedData, key *rundata.Key) (map[string]any, error) {
	if len(sealed) == 0 {
		return nil, nil
	}
	blobs := make(map[string]any, len(sealed))
	for id, d := range sealed {
		plain, err := rundata.Open(key, d)
		if err != nil {
			return nil, rundata.ErrOpen
		}
		v, err := values.Decode(plain)
		if err != nil {
			return nil, rundata.ErrOpen
		}
		blobs[id] = v
	}
	return blobs, nil
}

func decodeJSON(raw []byte, what string) (any, error) {
	v, err := values.Decode(raw)
	if err != nil {
		return nil, &resolutionError{what + " is not JSON"}
	}
	return v, nil
}

// prepare returns the task in the resolved form: a copy whose Invoke, Surface or ForEach values
// are resolved against its scope, secrets left as slots. A task already resolved is returned as
// it is.
func prepare(t *agentv2.Task, key *rundata.Key) (*agentv2.Task, error) {
	if !unresolvedForm(t) {
		return t, nil
	}
	s, err := scopeOf(t, key)
	if err != nil {
		return nil, err
	}
	t = proto.Clone(t).(*agentv2.Task)
	switch k := t.GetKind().(type) {
	case *agentv2.Task_Invoke:
		return t, resolveInvoke(k.Invoke, s)
	case *agentv2.Task_Surface:
		raw, err := decodeJSON(k.Surface.GetConfigJson(), "the value")
		if err != nil {
			return nil, err
		}
		v, slots, err := values.ResolveForAgent(raw, s)
		if err != nil {
			return nil, unresolved(err)
		}
		k.Surface.ValueJson, k.Surface.Secrets, k.Surface.ConfigJson = values.MustEncode(v), slotsOf(slots), nil
	case *agentv2.Task_ForEach:
		fe := k.ForEach
		raw, err := decodeJSON(fe.GetItemsJson(), "the items")
		if err != nil {
			return nil, err
		}
		items, err := values.ResolveItems(raw, s, int(fe.GetMaxItems()))
		if err != nil {
			return nil, unresolved(err)
		}
		// Every item resolves before any runs.
		body := fe.GetInvoke()
		fe.Items = make([]*agentv2.Invoke, len(items))
		for i, item := range items {
			inv := proto.Clone(body).(*agentv2.Invoke)
			if err := resolveInvoke(inv, s.WithLoop(item, int64(i))); err != nil {
				return nil, err
			}
			fe.Items[i] = inv
		}
		fe.Invoke, fe.ItemsJson, fe.MaxItems = nil, nil, 0
	}
	return t, nil
}

func resolveInvoke(inv *agentv2.Invoke, s *values.Scope) error {
	raw, err := decodeJSON(inv.GetConfigJson(), "the action's configuration")
	if err != nil {
		return err
	}
	v, slots, err := values.ResolveForAgent(raw, s)
	if err != nil {
		return unresolved(err)
	}
	inv.InputJson, inv.Secrets, inv.ConfigJson = values.MustEncode(v), slotsOf(slots), nil
	return nil
}

func slotsOf(slots []values.SecretSlot) []*agentv2.SecretSlot {
	out := make([]*agentv2.SecretSlot, len(slots))
	for i, s := range slots {
		slot := &agentv2.SecretSlot{Pointer: s.Pointer}
		for _, p := range s.Parts {
			part := &agentv2.SecretPart{}
			switch p.Kind {
			case "secret_name":
				part.Kind = &agentv2.SecretPart_SecretName{SecretName: p.Value}
			case "sealed":
				part.Kind = &agentv2.SecretPart_Sealed{Sealed: p.Value}
			default:
				part.Kind = &agentv2.SecretPart_Text{Text: p.Value}
			}
			slot.Parts = append(slot.Parts, part)
		}
		out[i] = slot
	}
	return out
}

// runBranch evaluates an if or switch condition and returns the label it took.
func runBranch(t *agentv2.Task, b *agentv2.Branch, key *rundata.Key) (string, error) {
	s, err := scopeOf(t, key)
	if err != nil {
		return "", err
	}
	raw, err := decodeJSON(b.GetValueJson(), "the condition")
	if err != nil {
		return "", err
	}
	v, err := values.ResolveValue(raw, s)
	if err != nil {
		return "", unresolved(err)
	}
	if !b.GetSwitch() {
		return values.BranchLabel(values.Truthy(v)), nil
	}
	return values.SwitchLabel(v, b.GetCases()), nil
}

// runCompute computes a value, a run's outputs or a data operation from the scope.
func runCompute(t *agentv2.Task, c *agentv2.Compute, key *rundata.Key) (map[string]any, error) {
	s, err := scopeOf(t, key)
	if err != nil {
		return nil, err
	}
	switch k := c.GetKind().(type) {
	case *agentv2.Compute_ValueJson:
		raw, err := decodeJSON(k.ValueJson, "the value")
		if err != nil {
			return nil, err
		}
		v, err := values.ResolveValue(raw, s)
		if err != nil {
			return nil, unresolved(err)
		}
		return map[string]any{"value": v}, nil
	case *agentv2.Compute_OutputRefJson:
		raw, err := decodeJSON(k.OutputRefJson, "the value")
		if err != nil {
			return nil, err
		}
		v, err := values.ResolveOutputRef(raw, s.Inputs, s.Steps)
		if err != nil {
			return nil, unresolved(err)
		}
		return map[string]any{"value": v}, nil
	case *agentv2.Compute_RunOutputsJson:
		raw, err := decodeJSON(k.RunOutputsJson, "the outputs")
		if err != nil {
			return nil, err
		}
		list, ok := raw.([]any)
		if !ok {
			return nil, &resolutionError{"the outputs are not a list"}
		}
		out, err := values.ResolveRunOutputs(list, s.Inputs, s.Steps)
		if err != nil {
			return nil, unresolved(err)
		}
		return map[string]any{"outputs": out}, nil
	case *agentv2.Compute_DataOp:
		raw, err := decodeJSON(k.DataOp.GetConfigJson(), "the operation's configuration")
		if err != nil {
			return nil, err
		}
		cfg, ok := raw.(map[string]any)
		if !ok {
			return nil, &resolutionError{"the operation's configuration is not an object"}
		}
		resolved := make(map[string]any, len(cfg))
		for key, ref := range cfg {
			v, err := values.ResolveOutputRef(ref, s.Inputs, s.Steps)
			if err != nil {
				return nil, unresolved(err)
			}
			resolved[key] = v
		}
		out, err := values.ApplyDataOp(k.DataOp.GetOp(), resolved)
		if err != nil {
			return nil, unresolved(err)
		}
		return out, nil
	}
	return nil, &resolutionError{"the computation is empty"}
}

// runPreview resolves a value against sample data, masking secrets. It ignores the scope.
func runPreview(p *agentv2.Preview) (map[string]any, error) {
	raw, err := decodeJSON(p.GetValueJson(), "the value")
	if err != nil {
		return nil, err
	}
	sample := map[string]any{}
	if len(p.GetSampleJson()) > 0 {
		v, err := decodeJSON(p.GetSampleJson(), "the sample")
		if err != nil {
			return nil, err
		}
		if m, ok := v.(map[string]any); ok {
			sample = m
		}
	}
	out, err := values.Preview(raw, sample)
	if err != nil {
		return nil, unresolved(err)
	}
	return out, nil
}
