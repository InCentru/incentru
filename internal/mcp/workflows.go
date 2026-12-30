// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/admission"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/intake"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/orgapi"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
	valuespkg "github.com/InCentru/incentru/internal/values"
)

const (
	toolWorkflows   = aitools.WorkflowsTool
	toolRunWorkflow = "run_workflow"
	toolRunResult   = aitools.RunResultTool

	defaultWait = 30
	maxWait     = 120

	stillSealed = "[sealed]"
	sealedNote  = "This node could not open the run's results (is `incentru up` running and " +
		"holding the organisation's key?); the status is all there is. Open the run in the console."
	clearNote = "This organisation does not encrypt run inputs: they went to InCentru Cloud in " +
		"clear, as when the run is started from the console."
	trustNote = "This node has no administrators' keys pinned, so the inputs were encrypted to the node " +
		"InCentru Cloud named, on its word alone."
)

// org returns the control plane client, or nil when none is set up.
func (s *server) org() (*orgapi.Client, error) {
	if s.cfg.Org == nil {
		return nil, nil
	}
	return s.cfg.Org()
}

func (s *server) workflowTools() []tool {
	c, err := s.org()
	if err != nil {
		// A broken setup must not take the connection tools down with it.
		s.cfg.Log.Warn("the organisation's workflow tools are off", "error", err)
		return nil
	}
	if c == nil {
		return nil
	}
	tools := []tool{
		{name: toolWorkflows, title: "List the organisation's workflows", readOnly: true,
			description: "Lists the organisation's workflows the user may run, with their inputs.",
			schema:      map[string]any{"type": "object", "properties": map[string]any{}}},
	}
	if !s.cfg.Locks.ReadOnly {
		tools = append(tools, tool{name: toolRunWorkflow, title: "Run an organisation workflow",
			description: "Starts one of the organisation's workflows as the user and waits for it. " +
				"When the organisation encrypts run inputs, they are encrypted to its intake node, so " +
				"InCentru Cloud never sees them in clear; the answer says when they were not. It can write to the organisation's systems: " + askFirst(s.holds(), false, "") + " " +
				"dry_run true runs it without writing.",
			schema: map[string]any{"type": "object", "properties": map[string]any{
				"workflow_id":  map[string]any{"type": "integer", "description": "the workflow's id, from `workflows`"},
				"inputs":       map[string]any{"type": "object", "description": "the workflow's inputs, by name"},
				"dry_run":      map[string]any{"type": "boolean", "description": "run without writing"},
				"wait_seconds": map[string]any{"type": "integer", "minimum": 0, "maximum": maxWait, "description": "how long to wait for the result (default 30); read it later with `run_result`"},
			}, "required": []string{"workflow_id"}}})
	}
	tools = append(tools, tool{name: toolRunResult, title: "Read a workflow run", readOnly: true,
		description: "Shows a run of an organisation workflow: its status, output and errors.",
		schema: map[string]any{"type": "object", "properties": map[string]any{
			"run_id": map[string]any{"type": "string", "description": "the run's id, from `run_workflow`"},
		}, "required": []string{"run_id"}}})
	return tools
}

func (s *server) callWorkflow(ctx context.Context, name string, args map[string]any) (any, error) {
	c, err := s.org()
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, invalid("no organisation is set up on this node")
	}
	switch name {
	case toolWorkflows:
		return s.listWorkflows(ctx, c)
	case toolRunWorkflow:
		return s.runWorkflow(ctx, c, args)
	}
	id, _ := args["run_id"].(string)
	if n, ok := args["run_id"].(json.Number); ok {
		id = n.String()
	}
	if id == "" {
		return nil, invalid("give the run's id")
	}
	run, err := c.Run(ctx, id)
	if err != nil {
		return s.apiFailure(err), nil
	}
	return s.runView(ctx, c, run, ""), nil
}

// apiFailure is a control plane error as the client sees it: its message only.
func (s *server) apiFailure(err error) map[string]any {
	return textResult(s.table.HideKnown(err.Error()), true)
}

func (s *server) listWorkflows(ctx context.Context, c *orgapi.Client) (any, error) {
	ws, err := c.Workflows(ctx)
	if err != nil {
		return s.apiFailure(err), nil
	}
	out := make([]map[string]any, 0, len(ws))
	for _, w := range ws {
		inputs := []map[string]any{}
		for _, in := range w.Inputs {
			spec, ok := in.(map[string]any)
			if !ok {
				continue
			}
			e := map[string]any{"name": spec["name"], "type": spec["type"], "required": spec["required"] == true}
			if e["type"] == nil {
				e["type"] = "string"
			}
			for _, k := range []string{"label", "description"} {
				if v, ok := spec[k]; ok && v != nil {
					e[k] = v
				}
			}
			// A default or an option may be a value (an address, say): they are masked like run data.
			for _, k := range []string{"default", "options"} {
				if v, ok := spec[k]; ok && v != nil {
					e[k] = s.maskData(v)
				}
			}
			inputs = append(inputs, e)
		}
		out = append(out, map[string]any{"id": w.ID, "name": w.Name, "description": w.Description, "inputs": inputs})
	}
	// The definitions are the organisation's own text, which the user sees in the console.
	return textResult(compactJSON(map[string]any{"workflows": out}), false), nil
}

func (s *server) runWorkflow(ctx context.Context, c *orgapi.Client, args map[string]any) (any, error) {
	var id int64
	if n, ok := args["workflow_id"].(json.Number); ok {
		id, _ = n.Int64()
	}
	if id <= 0 {
		return nil, invalid("give the workflow's id, from `workflows`")
	}
	given := map[string]any{}
	if v, ok := args["inputs"]; ok && v != nil {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, invalid("inputs must be an object")
		}
		given = m
	}
	dryRun, _ := args["dry_run"].(bool)
	wait := defaultWait
	if n, ok := args["wait_seconds"].(json.Number); ok {
		if v, err := n.Int64(); err == nil {
			wait = int(max(0, min(v, maxWait)))
		}
	}
	// A workflow runs elsewhere in the organisation, not on a connection a value came from, so no
	// placeholder is filled in: the inputs carry only what the user gave in clear.
	_, stopped := s.table.RevealFor(given, "", nil)
	for _, tok := range s.unknownPlaceholders(masking.Tokens(compactJSON(given))) {
		stopped = append(stopped, masking.Stopped{Token: tok})
	}
	if len(stopped) > 0 {
		return s.refusedWorkflow(stopped), nil
	}
	revealed := given
	raw, err := json.Marshal(revealed)
	if err != nil {
		return nil, err
	}
	defer secrets.Wipe(raw)

	w, err := c.Workflow(ctx, id)
	if err != nil {
		return s.apiFailure(err), nil
	}
	if msg, ok := precheck(w.Inputs, raw); !ok {
		return textResult(msg, true), nil
	}

	approvalID := ""
	if s.mustHold() && !dryRun {
		shown := map[string]any{"workflow_id": id, "workflow": w.Name, "inputs": given}
		bound, err := json.Marshal(map[string]any{"workflow_id": id, "inputs": revealed})
		if err != nil {
			return nil, err
		}
		defer secrets.Wipe(bound)
		var answer map[string]any
		if answer, approvalID = s.hold(toolRunWorkflow, "", w.Name, alwaysWaits, nil, shown, bound, nil); answer != nil {
			return answer, nil
		}
		if _, ok := s.useApproval(ctx, s.callHash(toolRunWorkflow, "", w.Name, bound), approvalID); !ok {
			return refuse(sessions.WhyApproval, "Not run: the user's approval in the app was already used or expired; "+
				"call again to ask anew. Nothing was started."), nil
		}
	}
	res, err := s.startRun(ctx, c, id, dryRun, wait, revealed, raw)
	if m, ok := res.(map[string]any); ok {
		approved(m, approvalID)
		m[stepKey] = sessions.Step{Title: w.Name}
	}
	return res, err
}

// startRun starts the workflow id with the inputs revealed (raw, encoded) and waits up to wait
// seconds for its result.
func (s *server) startRun(ctx context.Context, c *orgapi.Client, id int64, dryRun bool, wait int, revealed map[string]any, raw []byte) (any, error) {
	start := orgapi.StartRun{WorkflowID: id, Inputs: map[string]any{}, DryRun: dryRun}
	var run orgapi.Run
	var err error
	inputsNote := ""
	for attempt := 0; ; attempt++ {
		if len(revealed) > 0 {
			key, err := c.InputKey(ctx)
			if err != nil {
				return s.apiFailure(err), nil
			}
			if key.Sealed {
				note, refusal := s.intakeTrust(key)
				if refusal != "" {
					r := textResult(refusal, true)
					r[refusedKey], r[whyKey] = true, sessions.WhyOrganisation
					return r, nil
				}
				inputsNote = note
				blob, err := secrets.Seal(key.SPKI, string(raw), secrets.RunInputsSealInfo)
				if err != nil {
					return textResult("the inputs could not be encrypted to the organisation's node", true), nil
				}
				start.SealedInputs, start.AgentID, start.Inputs = blob, key.AgentID, nil
			} else {
				start.Inputs, start.SealedInputs, start.AgentID = revealed, "", ""
				inputsNote = clearNote
			}
		}
		run, err = c.StartRun(ctx, start)
		if err == nil {
			break
		}
		if attempt == 0 && orgapi.Code(err) == "node_gone" && start.SealedInputs != "" {
			continue
		}
		s.cfg.Log.Warn("an MCP workflow call failed", "workflow", id)
		return s.apiFailure(err), nil
	}

	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	pause := 500 * time.Millisecond
	for !run.Done() && time.Now().Before(deadline) {
		t := time.NewTimer(min(pause, time.Until(deadline)))
		select {
		case <-ctx.Done():
			t.Stop()
			return s.runView(ctx, c, run, inputsNote), nil
		case <-t.C:
		}
		pause = min(pause*2, 2*time.Second)
		next, err := c.Run(ctx, run.ID)
		if err != nil {
			break
		}
		run = next
	}
	return s.runView(ctx, c, run, inputsNote), nil
}

// intakeTrust decides whether the inputs may be sealed to key, the organisation's intake node as
// the control plane names it. A node pinned to the administrators' keys seals only to a node an
// administrator of its verified head admitted; refusal then says why not. An unpinned node seals
// on the control plane's word, and note says so. The trust state is read on every call, so a
// change the running node made shows at once.
func (s *server) intakeTrust(key orgapi.InputKey) (note, refusal string) {
	if s.cfg.Trust == nil {
		return trustNote, ""
	}
	f, err := s.cfg.Trust()
	if err != nil {
		return "", "incentru did not start this workflow: this node's administrators' keys cannot be read (" +
			err.Error() + "), so it cannot check the organisation's intake node."
	}
	if f.Pin == "" {
		return trustNote, ""
	}
	if f.Head == nil {
		return "", "incentru did not start this workflow: this node has not verified the administrators' " +
			"keys yet, so it cannot check the organisation's intake node. Start the node " +
			"(`incentru up`) so it fetches them."
	}
	const admit = " An administrator can make a setup key for that node in the console, and its " +
		"owner admits it with `incentru admit`."
	if key.Admission.GetSetupKey() == nil {
		return "", "incentru did not start this workflow: no administrator admitted the " +
			"organisation's intake node (it enrolled without a setup key signed in the console), " +
			"so this node cannot check its key." + admit
	}
	// No expiry check: the intake node was admitted when it enrolled, and its setup key may
	// have expired since.
	if _, err := admission.Verify(f.Head, key.Admission, key.SPKI); err != nil {
		return "", "incentru did not start this workflow: the organisation's intake node was not " +
			"admitted by an administrator this node trusts: " + err.Error() + "." + admit
	}
	return "", ""
}

// refusedWorkflow is the answer to a run_workflow call whose inputs hold placeholders. It names
// the placeholders and where they came from, never a value.
func (s *server) refusedWorkflow(stopped []masking.Stopped) map[string]any {
	data, _ := s.cfg.Load()
	var tokens, from []string
	for _, st := range stopped {
		tokens = append(tokens, st.Token)
		for _, id := range st.From {
			if i := data.FindID(id); i >= 0 && !slices.Contains(from, data.Connections[i].Name) {
				from = append(from, data.Connections[i].Name)
			}
		}
	}
	sort.Strings(from)
	var b strings.Builder
	fmt.Fprintf(&b, "incentru did not start this workflow. Its inputs hold %s", strings.Join(tokens, ", "))
	if len(from) > 0 {
		fmt.Fprintf(&b, ", from %s", strings.Join(from, " and "))
	}
	b.WriteString(". incentru fills in values from a connection only on that connection, never in the " +
		"organisation's workflows: a workflow input must be a value the user gives. Ask the user for " +
		"it, or leave the input out.")
	r := textResult(b.String(), true)
	r[refusedKey], r[whyKey] = true, sessions.WhyFlow
	return r
}

// precheck applies the workflow's input contract to the inputs, so a run that cannot start is
// not created. Its messages carry no values.
func precheck(specs []any, raw []byte) (string, bool) {
	given, err := valuespkg.Decode(raw)
	if err != nil {
		return "the inputs cannot be encoded", false
	}
	specRaw, err := json.Marshal(specs)
	if err != nil {
		return "the workflow's inputs cannot be read", false
	}
	decoded, err := valuespkg.Decode(specRaw)
	if err != nil {
		return "the workflow's inputs cannot be read", false
	}
	list, _ := decoded.([]any)
	m, _ := given.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	if _, err := intake.Prepare(list, m); err != nil {
		return intake.Message(err), false
	}
	return "", true
}

// runView is a run as the client sees it: the values in its output and errors opened by the
// running node when it can, the rest left as "[sealed]", and those values masked.
// inputsNote, when set, says how the run's inputs reached the control plane.
func (s *server) runView(ctx context.Context, c *orgapi.Client, run orgapi.Run, inputsNote string) map[string]any {
	want := map[string]bool{}
	collectMarkers(run.Output, want)
	collectMarkers(run.Error, want)
	for _, st := range run.Steps {
		if st.Status == "failed" && st.ErrorSealedID != "" {
			want[st.ErrorSealedID] = true
		}
	}
	opened := map[string]any{}
	if len(want) > 0 && s.cfg.Open != nil {
		opened = s.openValues(ctx, c, run.ID, want)
	}
	view := map[string]any{"run_id": run.ID, "workflow_id": run.WorkflowID, "status": run.Status, "dry_run": run.DryRun}
	if run.Output != nil {
		view["output"] = s.maskData(rundata.Expand(run.Output, opened))
	}
	if run.Error != nil {
		view["error"] = s.maskData(rundata.Expand(run.Error, opened))
	}
	var failed []map[string]any
	for _, st := range run.Steps {
		if st.Status != "failed" {
			continue
		}
		e := st.Error
		if st.ErrorSealedID != "" {
			if v, ok := opened[st.ErrorSealedID]; ok {
				e = v
			} else {
				e = rundata.MarkerOf(st.ErrorSealedID)
			}
		}
		failed = append(failed, map[string]any{"node_id": st.NodeID, "error": s.maskData(e)})
	}
	if failed != nil {
		view["failed_steps"] = failed
	}
	if len(opened) < len(want) {
		view["note"] = sealedNote
	}
	if inputsNote != "" {
		view["inputs_note"] = inputsNote
	}
	return textResult(compactJSON(view), run.Status == "failed" || run.Status == "cancelled")
}

// maskData masks a run's value as a model may see it; markers left in it become "[sealed]".
func (s *server) maskData(v any) any {
	ms := s.cfg.Masking
	ms.Summarizer = localmodel.ForAnswer(ms.Summarizer)
	return sealRest(masking.Mask(v, s.table, ms, "", "", s.cfg.Rows))
}

// openValues fetches the run's sealed values the view shows and has the running node open them.
func (s *server) openValues(ctx context.Context, c *orgapi.Client, runID string, want map[string]bool) map[string]any {
	out := map[string]any{}
	blobs, err := c.Sealed(ctx, runID)
	if err != nil {
		return out
	}
	asked := map[string]*agentv2.SealedData{}
	for id := range want {
		if b, ok := blobs[id]; ok {
			asked[id] = b
		}
	}
	if len(asked) == 0 {
		return out
	}
	plain, err := s.cfg.Open(asked)
	if err != nil {
		return out
	}
	for id, p := range plain {
		if v, err := valuespkg.Decode(p); err == nil {
			out[id] = v
		} else {
			out[id] = string(p)
		}
		secrets.Wipe(p)
	}
	return out
}

func collectMarkers(v any, into map[string]bool) {
	if m, ok := v.(map[string]any); ok && len(m) == 1 {
		if id, ok := m[rundata.Marker].(string); ok {
			into[id] = true
			return
		}
	}
	switch t := v.(type) {
	case map[string]any:
		for _, e := range t {
			collectMarkers(e, into)
		}
	case []any:
		for _, e := range t {
			collectMarkers(e, into)
		}
	}
}

// sealRest replaces each marker left in v with "[sealed]".
func sealRest(v any) any {
	if m, ok := v.(map[string]any); ok && len(m) == 1 {
		if _, ok := m[rundata.Marker].(string); ok {
			return stillSealed
		}
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = sealRest(e)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = sealRest(e)
		}
		return out
	}
	return v
}
