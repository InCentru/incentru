// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/sessions"
)

const (
	// maxInputs is how many inputs one call may give an action that changes a target.
	maxInputs = 100

	// previewReads is how many previews of one call read the values before at the same time, and
	// previewTime how long they may take in all.
	previewReads = 4
	previewTime  = 20 * time.Second
)

// severalWait is why a call with several inputs waits when nothing else makes it wait.
const severalWait = "several changes in one call always wait until the user approves them in the app"

// recordedKey marks a result whose changes are in the activity log already, one entry each; it is
// removed before the result is sent.
const recordedKey = "incentru/recorded"

// invokeAll runs the action of t once for each of the inputs the call gives. The inputs are
// checked first, all of them, and the user then approves them together, whatever the locks say: the
// approval holds for exactly this list. The changes then run one by one, each with its own entry in
// the activity log, made from entry; one that fails does not stop the rest.
func (s *server) invokeAll(ctx context.Context, t tool, args map[string]any, entry activity.Entry) (any, error) {
	if t.readOnly {
		return nil, invalid("a read takes one input, not inputs")
	}
	if args["input"] != nil {
		return nil, invalid("give input or inputs, not both")
	}
	list, ok := args["inputs"].([]any)
	if !ok || len(list) == 0 || len(list) > maxInputs {
		return nil, invalid("inputs is a list of 1 to %d inputs", maxInputs)
	}
	dryRun, _ := args["dry_run"].(bool)
	if t.orgHeld && !dryRun {
		return refuse(sessions.WhyOrganisation, "Not run: in this organisation an approver in InCentru Cloud approves each change made by an "+
			"AI tool on "+t.conn.Name+", one at a time. Call it once for each input instead. Nothing was changed."), nil
	}
	if len(compactJSON(list)) > approval.MaxInput {
		return refuse(sessions.WhyInput, fmt.Sprintf("Not run: the inputs are longer than %d KB together. Split them over several calls. "+
			"Nothing was changed.", approval.MaxInput>>10)), nil
	}
	if answer := s.checkPlaceholders(list); answer != nil {
		return answer, nil
	}
	filled := make([]map[string]any, len(list))
	raws := make([]json.RawMessage, len(list))
	carried := make([][]activity.Carry, len(list))
	for i, v := range list {
		in, ok := v.(map[string]any)
		if !ok {
			return nil, invalid("each of inputs is an object, and number %d is not", i+1)
		}
		if err := checkInput(t, in); err != nil {
			return nil, invalid("number %d of inputs: %v", i+1, err)
		}
		revealed, refusal, c, err := s.reveal(t.conn, in)
		if err != nil {
			return nil, err
		}
		if refusal != nil {
			content := refusal["content"].([]map[string]any)
			content[0]["text"] = fmt.Sprintf("%s This is number %d of %d inputs, and none of them ran.", content[0]["text"], i+1, len(list))
			return refusal, nil
		}
		filled[i], _ = revealed.(map[string]any)
		carried[i] = c
		if raws[i], err = json.Marshal(revealed); err != nil {
			return nil, err
		}
	}
	all, err := json.Marshal(raws)
	if err != nil {
		return nil, err
	}
	pc, err := t.conn.Proto()
	if err != nil {
		return nil, err
	}
	approvalID := ""
	if !dryRun {
		fill := func(c *approval.Change) {
			title, _ := actionText(t)
			c.Title, c.Own = title, t.action.Own
			sum := i18n.F("%s: %s", i18n.M(title), i18n.P(len(list), "%d change", "%d changes"))
			c.Preview = &approval.Preview{Summary: sum.English(), SummaryMsg: &sum}
			c.Steps = s.previews(ctx, t, filled, !s.cfg.Locks.NoReveal, s.table.HideKnown)
			c.Why = whyText(args)
		}
		var needs []rules.Need
		if t.asks {
			needs = append(needs, t.need)
		}
		var answer map[string]any
		if answer, approvalID = s.hold(t.name, t.conn.Name, t.action.Key, severalWait, needs, list, all, fill); answer != nil {
			return answer, nil
		}
		var ok bool
		if ctx, ok = s.useApproval(ctx, s.callHash(t.name, t.conn.Name, t.action.Key, all), approvalID); !ok {
			return refuse(sessions.WhyApproval, "Not run: the user's approval in the app was already used or expired; "+
				"call again to ask anew. Nothing was changed."), nil
		}
	}

	read := s.readFrom(t.conn)
	type failed struct {
		Inputs  []int  `json:"inputs"`
		Message string `json:"message"`
	}
	var (
		outputs  []any
		failures []*failed
		details  []string
		last     *activity.Entry // logged once it is known what the answer hides
		ran      int
		stopped  string
	)
	for i := range raws {
		if ctx.Err() != nil {
			stopped = "the call was cancelled"
			break
		}
		if s.cfg.Paused != nil && s.cfg.Paused() {
			stopped = PausedMessage
			break
		}
		task := &agentv2.Task{DryRun: dryRun, Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
			Connector: t.conn.Connector, Action: t.action.Key, InputJson: raws[i], Connection: pc}}}
		r, detail := s.execute(ctx, task)
		s.sizes.addRead(task, r, detail)
		ran++
		done := r.GetSucceeded()
		if done == nil {
			text, held, rep := s.failure(t.conn, task.GetTaskId(), r, detail)
			addReport(&read.rep, rep)
			if held {
				details = append(details, fmt.Sprintf("%d: %s", i+1, detail))
			}
			if f := slices.IndexFunc(failures, func(f *failed) bool { return f.Message == text }); f >= 0 {
				failures[f].Inputs = append(failures[f].Inputs, i+1)
			} else {
				failures = append(failures, &failed{[]int{i + 1}, text})
			}
		} else if out, err := decode(done.GetOutputJson()); err == nil && !dryRun {
			outputs = append(outputs, out)
		}
		if dryRun {
			continue
		}
		if last != nil {
			s.log(*last)
		}
		e := entry
		e.OK, e.Carried = done != nil, carried[i]
		e.Approval, e.ApprovalID = activity.ApprovalApproved, approvalID
		last = &e
	}

	bad := 0
	for _, f := range failures {
		bad += len(f.Inputs)
	}
	out := map[string]any{"asked": len(list), "worked": ran - bad}
	if dryRun {
		out["dry_run"] = true
	}
	if len(failures) > 0 {
		out["failed"] = failures
	}
	if stopped != "" {
		out["not_run"], out["why_not_run"] = len(list)-ran, stopped
	}
	if len(outputs) > 0 {
		results, rep, err := s.maskLists(t.conn, outputs, view{})
		if err == nil {
			s.rememberIDs(t.conn.ID, results)
			out["results"] = results
			addReport(&read.rep, rep)
		}
	}
	text := compactJSON(out)
	res := approved(textResult(text, bad > 0 || stopped != ""), approvalID)
	if len(details) > 0 {
		res[detailKey] = strings.Join(details, "\n")
	}
	worked := ran - bad
	res[stepKey] = sessions.Step{Found: &worked, Of: len(list)}
	if last != nil {
		countHidden(last, text)
		s.log(*last)
		res[recordedKey] = true
	}
	if dryRun {
		return withCarried(res, sumCarried(carried)), nil
	}
	if ran > 0 {
		res[readKey] = read
	}
	return res, nil
}

// sumCarried is what several inputs carried as one call's groups: each kind from the same
// connections once.
func sumCarried(inputs [][]activity.Carry) []activity.Carry {
	var out []activity.Carry
	for _, c := range slices.Concat(inputs...) {
		i := slices.IndexFunc(out, func(o activity.Carry) bool {
			return o.Kind == c.Kind && o.Stopped == c.Stopped && slices.Equal(o.From, c.From)
		})
		if i < 0 {
			out = append(out, c)
		} else {
			out[i].N += c.N
		}
	}
	return out
}

// previews describes the change tool t makes with each of inputs, as preview does, reading the
// values before for a few of them at a time.
func (s *server) previews(ctx context.Context, t tool, inputs []map[string]any, read bool, hide func(string) string) []approval.Preview {
	type before struct {
		out    map[string]any
		failed bool
	}
	plans, befores := make([]*preview.Plan, len(inputs)), make([]before, len(inputs))
	ctx, cancel := context.WithTimeout(ctx, previewTime)
	defer cancel()
	var wg sync.WaitGroup
	slots := make(chan struct{}, previewReads)
	for i, in := range inputs {
		plan := s.plan(t, in, read)
		plans[i] = plan
		if plan.Read == "" {
			continue
		}
		s.tasks++
		id := fmt.Sprintf("mcp-%d", s.tasks)
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() != nil {
				befores[i].failed = true
				return
			}
			befores[i].out, befores[i].failed = preview.ReadBefore(rules.PreviewOf(ctx, t.action.Key), s.cfg.Run, t.c, t.conn, plan.Read, plan.ReadInput, id)
		})
	}
	wg.Wait()
	out, writers := make([]approval.Preview, len(inputs)), s.writers(ctx, t)
	for i, plan := range plans {
		if plan.Read != "" {
			s.recordPreviewRead(t.conn, plan.Read, !befores[i].failed)
		}
		out[i] = *plan.Make(befores[i].out, befores[i].failed, time.Now(), hide)
		out[i].Warnings = writtenToo(writers, t, inputs[i], hide)
	}
	return out
}
