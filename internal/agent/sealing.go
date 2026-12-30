// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/history"
	"github.com/InCentru/incentru/internal/intake"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

// maxSealedResult is the largest sealed Result the agent sends: the control plane accepts 4 MiB
// for the whole stream message, and the envelope around the Result needs some room.
const maxSealedResult = 4<<20 - 64<<10

const errSealedTooLarge = "the encrypted output is larger than InCentru Cloud accepts"

// sealResult returns r with its run data sealed under k's run key (see Task.seal_run_data): the
// output as markers plus blobs, the error message in message_sealed. A result that cannot be
// sealed becomes a failure with no data; it never falls back to clear. A task whose search fields
// the org key cannot fingerprint fails with the fixed errSearchKey message.
func sealResult(t *agentv2.Task, k *orgKey, r *agentv2.Result) *agentv2.Result {
	out, err := sealOutcome(t, k, r)
	var f *agentv2.Result
	switch {
	case errors.Is(err, errSearchKey):
		// Compute changes nothing outside the node.
		f = failed(agentv2.ErrorCode_ERROR_CODE_AGENT, errSearchKey.Error(), 0, true)
	case err != nil || proto.Size(out) > maxSealedResult:
		f = failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, errSealedTooLarge, 0, false)
		if fr := r.GetFailed(); fr != nil {
			f.GetFailed().NoSideEffects = fr.GetNoSideEffects()
		}
	}
	if f != nil {
		if out, err = sealOutcome(t, k, f); err != nil {
			// Not even the fixed message seals: report it in clear, it carries no run data.
			return f
		}
	}
	return out
}

func sealOutcome(t *agentv2.Task, k *orgKey, r *agentv2.Result) (*agentv2.Result, error) {
	switch o := r.GetOutcome().(type) {
	case *agentv2.Result_Cancelled:
		c := proto.CloneOf(o.Cancelled)
		if len(c.GetOutputJson()) > 0 {
			raw, blobs, err := sealOutput(t, k, c.OutputJson)
			if err != nil {
				return nil, err
			}
			c.OutputJson, c.Sealed = raw, blobs
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Cancelled{Cancelled: c}}, nil
	case *agentv2.Result_Succeeded:
		s := proto.CloneOf(o.Succeeded)
		if len(s.GetOutputJson()) > 0 {
			skeleton, blobs, err := sealOutput(t, k, s.GetOutputJson())
			if err != nil {
				return nil, err
			}
			s.OutputJson, s.Sealed = skeleton, blobs
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: s}}, nil
	case *agentv2.Result_Failed:
		f := proto.CloneOf(o.Failed)
		if len(f.GetOutputJson()) > 0 {
			skeleton, blobs, err := sealWhole(k.run, f.GetOutputJson())
			if err != nil {
				return nil, err
			}
			f.OutputJson, f.Sealed = skeleton, blobs
		}
		if e := f.GetError(); e != nil && e.GetMessage() != "" {
			d, err := rundata.Seal(k.run, []byte(e.GetMessage()))
			if err != nil {
				return nil, err
			}
			e.Message, e.MessageSealed = "", d
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: f}}, nil
	}
	return r, nil
}

// sealOutput seals a Succeeded output by the task's kind: Poll seals each event on its own
// (sealPoll), TaskFile seals its run data, Compute keeps its `value` or `outputs` shape with markers inside,
// and any other kind
// becomes one marker. For a Compute value_json or run_outputs_json with search fields, the
// skeleton also carries the org key's id and the run-search fingerprints of those fields'
// values (see Compute.search_fields); only the hashes leave, never a value or a search text.
func sealOutput(t *agentv2.Task, k *orgKey, raw []byte) ([]byte, map[string]*agentv2.SealedData, error) {
	if t.GetTaskFile() != nil {
		return sealFile(k, raw)
	}
	if t.GetPoll() != nil {
		return sealPoll(k.run, raw)
	}
	c := t.GetCompute()
	if c == nil || c.GetDataOp() != nil {
		return sealWhole(k.run, raw)
	}
	v, err := values.Decode(raw)
	if err != nil {
		return nil, nil, err
	}
	obj, _ := v.(map[string]any)
	var search []any
	if t.GetSealRunData() && len(c.GetSearchFields()) > 0 {
		var vals map[string]any
		searchable := true
		switch c.GetKind().(type) {
		case *agentv2.Compute_RunOutputsJson:
			vals, _ = obj["outputs"].(map[string]any)
		case *agentv2.Compute_ValueJson:
			vals, _ = obj["value"].(map[string]any)
		default:
			searchable = false
		}
		if searchable {
			if search, err = searchHashes(k.material, intake.SearchFieldPairs(c.GetSearchFields(), vals)); err != nil {
				return nil, nil, errSearchKey
			}
		}
	}
	blobs := map[string]*agentv2.SealedData{}
	sealOne := func(v any) (any, error) {
		plain, err := values.Encode(v)
		if err != nil {
			return nil, err
		}
		d, err := rundata.Seal(k.run, plain)
		if err != nil {
			return nil, err
		}
		id := rundata.NewID()
		blobs[id] = d
		return rundata.MarkerOf(id), nil
	}
	var skeleton map[string]any
	if c.GetRunOutputsJson() != nil {
		outputs, _ := obj["outputs"].(map[string]any)
		sealed := make(map[string]any, len(outputs))
		for name, v := range outputs {
			if sealed[name], err = sealOne(v); err != nil {
				return nil, nil, err
			}
		}
		skeleton = map[string]any{"outputs": sealed}
	} else {
		m, err := sealOne(obj["value"])
		if err != nil {
			return nil, nil, err
		}
		skeleton = map[string]any{"value": m}
	}
	if search != nil {
		skeleton["key_id"] = secrets.KeyID(k.material)
		skeleton["search"] = search
	}
	out, err := values.Encode(skeleton)
	return out, blobs, err
}

// sealWhole seals the exact bytes as one blob; the skeleton is its marker.
func sealWhole(k *rundata.Key, raw []byte) ([]byte, map[string]*agentv2.SealedData, error) {
	d, err := rundata.Seal(k, raw)
	if err != nil {
		return nil, nil, err
	}
	id := rundata.NewID()
	return values.MustEncode(rundata.MarkerOf(id)), map[string]*agentv2.SealedData{id: d}, nil
}

// record keeps a sealed result in the node's run history. A failure to record is logged; it never
// fails the task.
func (a *Agent) record(as *agentv2.Assign, r *agentv2.Result) {
	if a.cfg.History == nil {
		return
	}
	t := as.GetTask()
	if t.GetPoll() != nil {
		return // a Poll's events are no run's data yet; each run they start records its own steps
	}
	rec := history.Record{
		At: time.Now(), TaskID: r.GetTaskId(), Attempt: r.GetAttempt(), RunID: t.GetRunId(),
		StepID: t.GetStepId(), Kind: kindName(t), DurationMs: r.GetDurationMs(),
	}
	var sealed map[string]*agentv2.SealedData
	switch o := r.GetOutcome().(type) {
	case *agentv2.Result_Cancelled:
		rec.Outcome = "cancelled"
		rec.Output, sealed = o.Cancelled.GetOutputJson(), o.Cancelled.GetSealed()
	case *agentv2.Result_Succeeded:
		rec.Outcome, rec.Branch, rec.Count = "succeeded", o.Succeeded.GetBranch(), o.Succeeded.GetCount()
		rec.Output, sealed = o.Succeeded.GetOutputJson(), o.Succeeded.GetSealed()
	case *agentv2.Result_Failed:
		rec.Outcome, rec.ErrorCode = "failed", o.Failed.GetError().GetCode().String()
		rec.Output, sealed = o.Failed.GetOutputJson(), o.Failed.GetSealed()
		if m := o.Failed.GetError().GetMessageSealed(); m != nil {
			b, err := proto.Marshal(m)
			if err != nil {
				a.log.Error("cannot record the task in the run history", "task_id", rec.TaskID, "error", err)
				return
			}
			rec.MessageSealed = b
		}
	default:
		return
	}
	if len(sealed) > 0 {
		rec.Sealed = make(map[string][]byte, len(sealed))
		for id, d := range sealed {
			b, err := proto.Marshal(d)
			if err != nil {
				a.log.Error("cannot record the task in the run history", "task_id", rec.TaskID, "error", err)
				return
			}
			rec.Sealed[id] = b
		}
	}
	if err := a.cfg.History.Add(rec); err != nil {
		a.log.Error("cannot record the task in the run history", "task_id", rec.TaskID, "error", err)
	}
}

// kindName is the name of a task's kind as agent.proto spells it, such as "for_each".
func kindName(t *agentv2.Task) string {
	if f := t.ProtoReflect().WhichOneof(t.ProtoReflect().Descriptor().Oneofs().ByName("kind")); f != nil {
		return string(f.Name())
	}
	return ""
}
