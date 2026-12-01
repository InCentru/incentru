// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/history"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/values"
)

// maxSealedResult is the largest sealed Result the agent sends: the control plane accepts 4 MiB
// for the whole stream message, and the envelope around the Result needs some room.
const maxSealedResult = 4<<20 - 64<<10

const errSealedTooLarge = "the sealed output is larger than the control plane accepts"

// sealResult returns r with its run data sealed under k (see Task.seal_run_data): the output as
// markers plus blobs, the error message in message_sealed. A result that cannot be sealed becomes a
// failure with no data; it never falls back to clear.
func sealResult(t *agentv2.Task, k *rundata.Key, r *agentv2.Result) *agentv2.Result {
	out, err := sealOutcome(t, k, r)
	if err != nil || proto.Size(out) > maxSealedResult {
		f := failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, errSealedTooLarge, 0, false)
		if fr := r.GetFailed(); fr != nil {
			f.GetFailed().NoSideEffects = fr.GetNoSideEffects()
		}
		if out, err = sealOutcome(t, k, f); err != nil {
			// Not even the fixed message seals: report it in clear, it carries no run data.
			return f
		}
	}
	return out
}

func sealOutcome(t *agentv2.Task, k *rundata.Key, r *agentv2.Result) (*agentv2.Result, error) {
	switch o := r.GetOutcome().(type) {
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
			skeleton, blobs, err := sealWhole(k, f.GetOutputJson())
			if err != nil {
				return nil, err
			}
			f.OutputJson, f.Sealed = skeleton, blobs
		}
		if e := f.GetError(); e != nil && e.GetMessage() != "" {
			d, err := rundata.Seal(k, []byte(e.GetMessage()))
			if err != nil {
				return nil, err
			}
			e.Message, e.MessageSealed = "", d
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: f}}, nil
	}
	return r, nil // Released and Cancelled carry no run data
}

// sealOutput seals a Succeeded output by the task's kind: Poll seals each event on its own
// (sealPoll), Compute keeps its `value` or `outputs` shape with markers inside, any other kind
// becomes one marker.
func sealOutput(t *agentv2.Task, k *rundata.Key, raw []byte) ([]byte, map[string]*agentv2.SealedData, error) {
	if t.GetPoll() != nil {
		return sealPoll(k, raw)
	}
	c := t.GetCompute()
	if c == nil || c.GetDataOp() != nil {
		return sealWhole(k, raw)
	}
	v, err := values.Decode(raw)
	if err != nil {
		return nil, nil, err
	}
	obj, _ := v.(map[string]any)
	blobs := map[string]*agentv2.SealedData{}
	sealOne := func(v any) (any, error) {
		plain, err := values.Encode(v)
		if err != nil {
			return nil, err
		}
		d, err := rundata.Seal(k, plain)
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
