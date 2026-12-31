// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

const (
	// DefaultTimeout bounds a task whose Task.timeout_ms is 0.
	DefaultTimeout = 10 * time.Minute
	// MaxOutputBytes is the largest output the agent reports.
	MaxOutputBytes = 4 << 20
	// MaxLocalOutputBytes is the largest output a local run may ask for with max_output_bytes:
	// its output stays on the machine, as when the index lists a large directory.
	MaxLocalOutputBytes = 64 << 20
	maxMessage          = 4 << 10

	defaultSearchLimit = 20
	maxSearchLimit     = 50
)

func (a *Agent) onAssign(as *agentv2.Assign) {
	t := as.GetTask()
	k := key{t.GetTaskId(), as.GetAttempt()}
	if k.id == "" {
		return
	}
	if k.attempt == 0 || as.GetLeaseTtlMs() == 0 {
		a.release(k, agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED)
		return
	}

	a.mu.Lock()
	var older []key
	for held := range a.tasks {
		if held.id != k.id {
			continue
		}
		switch {
		case held.attempt == k.attempt:
			a.mu.Unlock()
			return // a repeat of an assignment already held
		case held.attempt > k.attempt:
			a.mu.Unlock()
			a.release(k, agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED)
			return
		default:
			older = append(older, held)
		}
	}
	a.mu.Unlock()
	var waitFor []chan struct{}
	for _, o := range older {
		if done := a.stop(o, "a newer attempt was assigned"); done != nil {
			waitFor = append(waitFor, done)
		}
	}

	lock, what := a.lockRefusal(t)
	if lock == "" {
		lock, what = a.clearRefusal(t)
	}
	if lock != "" {
		a.refuse(k, lock, what)
		return
	}
	reason := a.check(t)
	// Sealed run data: the result is sealed under the current org key held now, so a key
	// withdrawn while the task runs cannot leave it unsealable. Blobs open under the key each names.
	seal := t.GetSealRunData() || len(t.GetScope().GetSealed()) > 0
	var keys *keyring
	if seal && reason == agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
		keys = a.orgKeys()
		if keys.cur() == nil || !keys.holds(t.GetScope().GetSealed()) {
			reason = agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
		}
	}
	a.mu.Lock()
	switch {
	case reason != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED:
	case a.draining:
		reason = agentv2.ReleaseReason_RELEASE_REASON_DRAINING
	case a.active()-len(older) >= a.slots:
		reason = agentv2.ReleaseReason_RELEASE_REASON_NO_CAPACITY
	}
	if reason != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
		a.mu.Unlock()
		a.release(k, reason)
		return
	}
	ttl := time.Duration(as.GetLeaseTtlMs()) * time.Millisecond
	timeout := DefaultTimeout
	if ms := t.GetTimeoutMs(); ms > 0 {
		timeout = time.Duration(ms) * time.Millisecond
	}
	ctx, cancel := context.WithTimeoutCause(context.Background(), timeout, errTimeout)
	held := &task{assign: as, cancel: cancel, leaseUntil: time.Now().Add(ttl), ttl: ttl, done: make(chan struct{}),
		seal: seal, keys: keys}
	a.tasks[k] = held
	a.wg.Add(1)
	a.mu.Unlock()

	go func() {
		defer a.wg.Done()
		defer close(held.done)
		defer cancel()
		for _, done := range waitFor {
			select {
			case <-done:
			case <-ctx.Done():
			}
		}
		r := a.run(ctx, held)
		if held.seal {
			r = sealResult(held.assign.GetTask(), held.keys.cur(), r)
		}
		r.RotatedSecrets = held.rotated.take()
		a.finish(k, r)
	}()
}

var errTimeout = errors.New("the task's timeout elapsed")

// check returns why the agent cannot run t, or RELEASE_REASON_UNSPECIFIED if it can. Secrets are
// resolved when the task starts; one that cannot be releases it then.
func (a *Agent) check(t *agentv2.Task) agentv2.ReleaseReason {
	if c := t.GetSlotClass(); c != "" && c != "default" {
		return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
	}
	switch k := t.GetKind().(type) {
	case *agentv2.Task_TaskFile:
		f := k.TaskFile
		switch f.GetOp() {
		case agentv2.TaskFile_OP_DESCRIBE:
			if t.GetSealRunData() || t.GetScope() != nil {
				return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
			}
		case agentv2.TaskFile_OP_CHECK, agentv2.TaskFile_OP_START, agentv2.TaskFile_OP_UNDO:
			if a.orgKeys().cur() == nil {
				return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
			}
			if t.GetDryRun() && f.Op != agentv2.TaskFile_OP_CHECK {
				return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
			}
		default:
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
	case *agentv2.Task_Invoke:
		if _, _, ok := a.cfg.Registry.Action(k.Invoke.GetConnector(), k.Invoke.GetAction()); !ok {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
	case *agentv2.Task_Chat:
		if _, _, ok := a.cfg.Registry.Action(k.Chat.GetModel().GetConnector(), k.Chat.GetModel().GetAction()); !ok {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
		if k.Chat.GetChatId() != "" {
			// A sealed chat seals its own blobs; sealed run data would seal them again.
			if t.GetSealRunData() || t.GetScope() != nil {
				return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
			}
			// Released, so the control plane can try another node that holds the chat's key.
			if keys := a.orgKeys(); keys.cur() == nil || !keys.holds(sealedChatBlobs(k.Chat)) {
				return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
			}
		}
	case *agentv2.Task_Branch, *agentv2.Task_Compute, *agentv2.Task_Preview:
	case *agentv2.Task_Fingerprint:
		// Released when it names a key this node does not hold, so the control plane can try a
		// node that holds it. Without a named key it is accepted even without the org key:
		// runFingerprint fails it with a clear message.
		if id := k.Fingerprint.GetKeyId(); id != "" && a.orgKeys().find(id) == nil {
			return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
		}
	case *agentv2.Task_View:
		// Never with sealed run data, which would seal the device's ciphertext into the result.
		if t.GetSealRunData() || t.GetScope() != nil {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
		// Released, so the control plane can try another node that holds the blobs' keys. A View
		// seals to a device, so it needs no current key.
		if !a.orgKeys().holds(k.View.GetSealed()) {
			return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
		}
	case *agentv2.Task_OpenSession:
		// Never with sealed run data, for the reason a View has.
		if t.GetSealRunData() || t.GetScope() != nil {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
	case *agentv2.Task_Intake:
		// Never with sealed run data: the result holds markers whose blobs are already sealed.
		if t.GetSealRunData() || t.GetScope() != nil {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
		// No current key to seal the result under, or an org-key source under a key this node
		// does not hold: the control plane can try a node that holds it.
		keys := a.orgKeys()
		if keys.cur() == nil {
			return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
		}
		if src := k.Intake.GetSealed(); src != nil && !keys.holds(map[string]*agentv2.SealedData{"source": src}) {
			return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
		}
		if ro := k.Intake.GetRunOutputs(); ro != nil && !keys.holds(ro.GetOutputs()) {
			return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
		}
	case *agentv2.Task_Reseal:
		// Released, so the control plane can try another node that holds the keys.
		if r := checkReseal(t, k.Reseal, a.orgKeys()); r != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
			return r
		}
	case *agentv2.Task_ForEach:
		for _, inv := range k.ForEach.GetItems() {
			if _, _, ok := a.cfg.Registry.Action(inv.GetConnector(), inv.GetAction()); !ok {
				return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
			}
		}
	case *agentv2.Task_Seal:
		if a.orgKeys().cur() == nil {
			return agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE
		}
	case *agentv2.Task_Surface:
	case *agentv2.Task_TestConnection:
		if _, ok := lookup[connector.Tester](a, "test", k.TestConnection.GetConnector()); !ok {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
	case *agentv2.Task_Discover:
		if _, ok := lookup[connector.Discoverer](a, "discover", k.Discover.GetConnector()); !ok {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
	case *agentv2.Task_Search:
		if _, ok := lookup[connector.Searcher](a, "search", k.Search.GetConnector()); !ok {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
	case *agentv2.Task_Poll:
		if _, ok := lookup[connector.Poller](a, "poll", k.Poll.GetConnector()); !ok {
			return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
		}
	default:
		return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
	}
	if !a.checkValues(t) {
		return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
	}
	return agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED
}

// lookup returns the connector for key if it does what T describes.
func lookup[T any](a *Agent, op, key string) (T, bool) {
	var zero T
	c, ok := a.cfg.Registry.Get(key)
	if !ok {
		return zero, false
	}
	if s, partial := c.(connector.Partial); partial && !s.Supports(op) {
		return zero, false
	}
	t, ok := c.(T)
	return t, ok
}

// run executes a held task and returns its Result's outcome.
func (a *Agent) run(ctx context.Context, t *task) *agentv2.Result {
	a.mu.Lock()
	if t.stop != "" { // stopped before it started
		a.mu.Unlock()
		return released(agentv2.ReleaseReason_RELEASE_REASON_NOT_STARTED)
	}
	t.started = time.Now()
	a.mu.Unlock()

	f := &filled{local: t.local, parts: t.parts}
	defer func() { t.streamed = f.streamed }()
	if t.parent != nil {
		f.rotated = &t.parent.rotated
		ctx = a.reportRotated(ctx, f.rotated)
	} else if !t.local { // a RunLocal task saves a replaced credential in the local store instead
		f.rotated = &t.rotated
		ctx = a.reportRotated(ctx, &t.rotated)
	}
	task, err := prepare(t.assign.GetTask(), t.keys)
	// say is what an error message may tell: no secret, and in clear none of the run's values.
	say := func(msg string) string { return errorText(t, task, f.scrub(msg)) }
	if errors.Is(err, rundata.ErrOpen) {
		return failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, rundata.ErrOpen.Error(), 0, true)
	}
	if err != nil {
		return failed(agentv2.ErrorCode_ERROR_CODE_RESOLUTION, say(err.Error()), 0, true)
	}
	ctx, ran := withRunning(ctx, key{task.GetTaskId(), t.assign.GetAttempt()}, a.cfg.Recorder)
	var output map[string]any
	var branch string
	var sealedOut map[string]*agentv2.SealedData
	switch k := task.GetKind().(type) {
	case *agentv2.Task_TaskFile:
		return a.runFile(ctx, t, k.TaskFile)
	case *agentv2.Task_Branch:
		branch, err = runBranch(task, k.Branch, t.keys)
	case *agentv2.Task_Compute:
		output, err = runCompute(task, k.Compute, t.keys)
	case *agentv2.Task_Preview:
		output, err = runPreview(k.Preview)
	case *agentv2.Task_Fingerprint:
		output, err = a.runFingerprint(k.Fingerprint)
	case *agentv2.Task_View:
		output, err = a.runView(task.GetTaskId(), k.View)
	case *agentv2.Task_OpenSession:
		output, err = a.runOpenSession(task.GetTaskId(), k.OpenSession)
	case *agentv2.Task_Intake:
		output, sealedOut, err = a.runIntake(task.GetTaskId(), k.Intake)
	case *agentv2.Task_Reseal:
		output, err = a.runReseal(task, k.Reseal, a.orgKeys())
	case *agentv2.Task_Invoke:
		output, err = a.runInvoke(ctx, task.GetIdempotencyKey(), task.GetDryRun(), k.Invoke, f)
	case *agentv2.Task_Chat:
		if k.Chat.GetChatId() != "" {
			output, err = a.runSealedChat(ctx, task, k.Chat, f)
		} else {
			output, err = a.runChat(ctx, task, k.Chat, f)
		}
	case *agentv2.Task_ForEach:
		output, err = a.runForEach(ctx, task, k.ForEach, f)
	case *agentv2.Task_Seal:
		output, err = a.runSeal(k.Seal)
	case *agentv2.Task_Surface:
		output, err = a.runSurface(ctx, task, k.Surface, f)
	case *agentv2.Task_TestConnection:
		output, err = a.runConnectionOp(ctx, k.TestConnection.GetConnector(), k.TestConnection.GetConnection(), f, func(conn map[string]any) (map[string]any, error) {
			t, _ := lookup[connector.Tester](a, "test", k.TestConnection.GetConnector())
			return t.Test(ctx, conn)
		})
	case *agentv2.Task_Discover:
		output, err = a.runConnectionOp(ctx, k.Discover.GetConnector(), k.Discover.GetConnection(), f, func(conn map[string]any) (map[string]any, error) {
			d, _ := lookup[connector.Discoverer](a, "discover", k.Discover.GetConnector())
			return d.Discover(ctx, conn)
		})
	case *agentv2.Task_Search:
		s := k.Search
		q := connector.Query{Entity: s.GetEntity(), Text: s.GetQuery(), Limit: int(s.GetLimit())}
		if q.Limit <= 0 || q.Limit > maxSearchLimit {
			q.Limit = defaultSearchLimit
		}
		output, err = a.runConnectionOp(ctx, s.GetConnector(), s.GetConnection(), f, func(conn map[string]any) (map[string]any, error) {
			sr, _ := lookup[connector.Searcher](a, "search", s.GetConnector())
			return sr.Search(ctx, conn, q)
		})
	case *agentv2.Task_Poll:
		p := k.Poll
		q := connector.PollQuery{Trigger: p.GetTrigger(), Cursor: p.GetCursor(), MaxEvents: int(p.GetMaxEvents()), Config: map[string]any{}}
		if raw := p.GetConfigJson(); len(raw) > 0 {
			if jerr := json.Unmarshal(raw, &q.Config); jerr != nil {
				err = invalid("the poll's config is not a JSON object")
				break
			}
		}
		output, err = a.runConnectionOp(ctx, p.GetConnector(), p.GetConnection(), f, func(conn map[string]any) (map[string]any, error) {
			pl, _ := lookup[connector.Poller](a, "poll", p.GetConnector())
			return pl.Poll(ctx, conn, q)
		})
	}
	if errors.Is(err, errSecretUnavailable) {
		return released(agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE)
	}
	if errors.Is(err, errOrgKeyUnavailable) {
		return released(agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE)
	}
	if errors.Is(err, rundata.ErrOpen) {
		return failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, rundata.ErrOpen.Error(), 0, true)
	}
	a.mu.Lock()
	stop := t.stop
	a.mu.Unlock()
	if stop != "" && (err != nil || ctx.Err() != nil) {
		return &agentv2.Result{Outcome: &agentv2.Result_Cancelled{Cancelled: &agentv2.Cancelled{}}}
	}
	var re *resolutionError
	if errors.As(err, &re) {
		return failed(agentv2.ErrorCode_ERROR_CODE_RESOLUTION, say(re.msg), 0, true)
	}
	if err != nil {
		if errors.Is(context.Cause(ctx), errTimeout) {
			return failed(agentv2.ErrorCode_ERROR_CODE_TIMEOUT, "the task did not finish within its timeout", 0, false)
		}
		var res *agentv2.Result
		var ce *connector.Error
		var egress *connector.EgressRefused
		refused := ran.wasRefused() || errors.As(err, &egress) // a lock stopped it, before any connection
		switch {
		case errors.As(err, &ce) && (t.local || t.parent != nil):
			// A local run keeps the target's text apart, for the caller to show or hold back.
			res = failed(ce.Code, say(ce.Message), ce.RetryAfter, ce.NoSideEffects)
			t.detail = f.scrub(ce.Detail)
		case errors.As(err, &ce):
			res = failed(ce.Code, say(ce.Text()), ce.RetryAfter, ce.NoSideEffects)
		case (t.local || t.parent != nil) && !refused:
			// An error the connector did not type can carry anything the target said.
			res = failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "the connector failed", 0, false)
			t.detail = f.scrub(err.Error())
		default:
			res = failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, say(err.Error()), 0, false)
		}
		if refused {
			res.GetFailed().Error.Code = agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY
			res.GetFailed().NoSideEffects = true
		}
		var partial *itemFailed
		if errors.As(err, &partial) {
			// The items that completed: their effects happened whatever the failure.
			res.GetFailed().NoSideEffects = res.GetFailed().GetNoSideEffects() && len(partial.results) == 0
			if raw, err := json.Marshal(f.scrubValue(map[string]any{"results": partial.results})); err == nil &&
				len(raw) <= MaxOutputBytes {
				res.GetFailed().OutputJson = raw
			}
		}
		var chat *chatFailed
		if errors.As(err, &chat) {
			// Only a sealed turn record: what the provider said stays readable on the node alone.
			if raw, err := json.Marshal(map[string]any{"turn": chat.turn}); err == nil && len(raw) <= MaxOutputBytes {
				res.GetFailed().OutputJson = raw
			}
		}
		return res
	}
	succeeded := &agentv2.Succeeded{}
	switch task.GetKind().(type) {
	case *agentv2.Task_Branch: // no output: the label is the result
		succeeded.Branch = branch
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: succeeded}}
	case *agentv2.Task_ForEach:
		if results, ok := output["results"].([]any); ok {
			succeeded.Count = uint64(len(results))
		}
	}
	var raw []byte
	switch task.GetKind().(type) {
	case *agentv2.Task_Compute, *agentv2.Task_Preview:
		// Computed values keep integers and floats apart, as the control plane reads them.
		raw, err = values.Encode(f.scrubValue(map[string]any(output)))
	default:
		raw, err = json.Marshal(f.scrubValue(map[string]any(output)))
	}
	if err != nil {
		return failed(agentv2.ErrorCode_ERROR_CODE_AGENT, say("the output cannot be encoded: "+err.Error()), 0, false)
	}
	limit := uint64(MaxOutputBytes)
	if m := task.GetMaxOutputBytes(); m > 0 && (m < limit || (t.local || t.parent != nil) && m <= MaxLocalOutputBytes) {
		limit = m
	}
	if uint64(len(raw)) > limit {
		return failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, fmt.Sprintf("the output is larger than %d bytes", limit), 0, false)
	}
	succeeded.OutputJson = raw
	succeeded.Sealed = sealedOut
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: succeeded}}
}

// invalid is an input the agent refuses before it sends anything to a target.
func invalid(format string, args ...any) error {
	e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, format, args...)
	e.NoSideEffects = true
	return e
}

// itemFailed is a ForEach item's failure, with the results of the items before it.
type itemFailed struct {
	index   int
	err     error
	results []any
}

func (e *itemFailed) Error() string { return fmt.Sprintf("item %d: %v", e.index, e.err) }
func (e *itemFailed) Unwrap() error { return e.err }

// runForEach runs each item in order, item n with the task's idempotency key followed by /n.
func (a *Agent) runForEach(ctx context.Context, task *agentv2.Task, fe *agentv2.ForEach, f *filled) (map[string]any, error) {
	results := []any{}
	for n, inv := range fe.GetItems() {
		if err := ctx.Err(); err != nil {
			return nil, &itemFailed{index: n, err: err, results: results}
		}
		key := ""
		if k := task.GetIdempotencyKey(); k != "" {
			key = k + "/" + strconv.Itoa(n)
		}
		out, err := a.runInvoke(ctx, key, task.GetDryRun(), inv, f)
		if err != nil {
			if errors.Is(err, errSecretUnavailable) {
				if n == 0 {
					return nil, err // nothing ran: the task is released
				}
				// Earlier items ran, so the task cannot be handed to another agent to start over.
				err = connector.Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "a secret this item needs is not available on this node")
			}
			var ce *connector.Error
			if errors.As(err, &ce) {
				msg := *ce
				msg.Message = fmt.Sprintf("item %d: %s", n, ce.Message)
				err = &msg
			}
			return nil, &itemFailed{index: n, err: err, results: results}
		}
		results = append(results, out)
	}
	return map[string]any{"results": results, "count": len(results)}, nil
}

func (a *Agent) runInvoke(ctx context.Context, idempotencyKey string, dryRun bool, inv *agentv2.Invoke, f *filled) (map[string]any, error) {
	c, action, _ := a.cfg.Registry.Action(inv.GetConnector(), inv.GetAction())
	var input any = map[string]any{}
	if raw := inv.GetInputJson(); len(raw) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, invalid("the input is not a JSON object: %v", err)
		}
		input = obj
	}
	// What a dry run reports it would send: the values the step resolved to, with each secret
	// shown as a mask. The secrets themselves are never placed in it.
	var shown any
	if dryRun && !action.ReadOnly {
		shown = input
		for _, s := range inv.GetSecrets() {
			shown, _ = setPointer(shown, s.GetPointer(), "(secret)")
		}
	}
	input, err := a.fillSlots(input, inv.GetSecrets(), f)
	if err != nil {
		if errors.Is(err, errSecretUnavailable) {
			return nil, err
		}
		return nil, invalid("%v", err)
	}
	connection, err := a.connection(inv.GetConnection(), f)
	if err != nil {
		return nil, err
	}
	obj, _ := input.(map[string]any)
	if dryRun && !action.ReadOnly {
		out := map[string]any{"dry_run": true, "skipped": true,
			"would_invoke": map[string]any{
				"connector": inv.GetConnector(), "action": inv.GetAction(), "input": shown,
			}}
		if p, ok := c.(connector.Prechecker); ok {
			if problems := p.Precheck(connector.Call{Action: inv.GetAction(), Input: obj, Connection: connection}); len(problems) > 0 {
				out["problems"] = problems
			}
		}
		return out, nil
	}
	if a.cfg.Locks.ReadOnly && !connector.IsReadOnly(c, action, obj) {
		what := "the action " + inv.GetConnector() + " " + inv.GetAction()
		if m, ok := obj["method"].(string); ok && m != "" {
			what += " with " + strings.ToUpper(m)
		}
		a.RecordRefusal(ctx, locks.ReadOnly, what)
		return nil, refusedError(locks.ReadOnly, what)
	}
	call := connector.Call{
		Action: inv.GetAction(), Input: obj, Connection: connection,
		IdempotencyKey: idempotencyKey,
	}
	for _, s := range inv.GetSecrets() {
		call.Opened = append(call.Opened, s.GetPointer())
	}
	if env := a.keyFor(f.local); env != nil {
		call.Seal = env.Put
	}
	out, err := a.streamed(ctx, c, action, call, f)
	if !f.streamed {
		out, err = invoke(ctx, c, call)
	}
	if err == nil && !dryRun {
		a.classes.learn(ctx, inv.GetConnection().GetId(), inv.GetConnector(), connection)
	}
	return out, err
}

// streamed gives the list the call reads in parts, when whoever runs the task takes them and the
// connector can. It sets f.streamed when it did.
func (a *Agent) streamed(ctx context.Context, c connector.Connector, action connector.Action, call connector.Call, f *filled) (out map[string]any, err error) {
	st, ok := c.(connector.Streamer)
	if f.parts == nil || !ok || !connector.IsReadOnly(c, action, call.Input) {
		return nil, nil
	}
	defer func() {
		if r := recover(); r != nil {
			f.streamed, err = true, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the connector failed: %v", r)
		}
	}()
	f.streamed, err = st.Stream(ctx, call, func(part map[string]any) error {
		raw, err := json.Marshal(f.scrubValue(part))
		if err != nil {
			return err
		}
		return f.parts(raw)
	})
	return map[string]any{}, err
}

// connection decodes a connection's config with its secrets resolved; nil when there is none.
func (a *Agent) connection(c *agentv2.Connection, f *filled) (map[string]any, error) {
	raw := c.GetConfigJson()
	if len(raw) == 0 {
		return nil, nil
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, invalid("the connection's config is not a JSON object")
	}
	if err := a.resolveConnection(c.GetId(), config, f); err != nil {
		return nil, err
	}
	return config, nil
}

// runConnectionOp runs a test, discovery or search against a connection, turning a panic into an
// agent fault.
// Once it worked, the connection's schema is read for what its fields hold.
func (a *Agent) runConnectionOp(ctx context.Context, key string, c *agentv2.Connection, f *filled, op func(map[string]any) (map[string]any, error)) (out map[string]any, err error) {
	config, err := a.connection(c, f)
	if err != nil {
		return nil, err
	}
	if config == nil {
		config = map[string]any{}
	}
	defer func() {
		if r := recover(); r != nil {
			err = connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the connector failed: %v", r)
		}
	}()
	out, err = op(config)
	if err == nil {
		a.classes.learn(ctx, c.GetId(), key, config)
	}
	return out, err
}

// runSeal re-encrypts values sealed to this agent's encryption key under the current org key,
// bound to the connection and field they belong to.
func (a *Agent) runSeal(s *agentv2.Seal) (map[string]any, error) {
	env := a.keyFor(false)
	if env == nil {
		return nil, errSecretUnavailable
	}
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	private, err := state.EncryptionPrivateKey()
	if err != nil {
		return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "this node's encryption key is unusable")
	}
	if s.GetConnectionId() == "" {
		return nil, invalid("encrypting a value needs a connection id")
	}
	refs := map[string]any{}
	for _, field := range s.GetFields() {
		value, err := secrets.Unseal(private, string(field.GetSealed()), secrets.SealInfo)
		if err != nil {
			return nil, invalid("the value for %q was not encrypted to this node's key", field.GetField())
		}
		ref, err := env.Put(ConnectionSecretName(s.GetConnectionId(), field.GetField()), value)
		if err != nil {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "cannot encrypt %q", field.GetField())
		}
		refs[field.GetField()] = ref
	}
	return map[string]any{"refs": refs}, nil
}

// runSurface returns a value with its secrets filled in, or masked when egress does not allow it.
func (a *Agent) runSurface(ctx context.Context, task *agentv2.Task, s *agentv2.Surface, f *filled) (map[string]any, error) {
	var value any
	if raw := s.GetValueJson(); len(raw) > 0 {
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, invalid("the value is not JSON")
		}
	}
	value, err := a.fillSlots(value, s.GetSecrets(), f)
	if err != nil {
		if errors.Is(err, errSecretUnavailable) {
			return nil, err
		}
		return nil, invalid("%v", err)
	}
	if task.GetEgress().GetAllowSurface() && a.cfg.Locks.NoSecretExposure {
		a.RecordRefusal(ctx, locks.NoSecretExposure, "revealing a secret value")
	}
	if !task.GetEgress().GetAllowSurface() || a.cfg.Locks.NoSecretExposure {
		return map[string]any{"value": f.scrubValue(value), "masked": true}, nil
	}
	// The one place a resolved secret may leave the agent: nothing to scrub.
	f.values = nil
	return map[string]any{"value": value, "masked": false}, nil
}

// invoke runs a connector call, turning a panic into an agent fault.
func invoke(ctx context.Context, c connector.Connector, call connector.Call) (out map[string]any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the connector failed: %v", r)
		}
	}()
	return c.Invoke(ctx, call)
}

func released(reason agentv2.ReleaseReason) *agentv2.Result {
	return &agentv2.Result{Outcome: &agentv2.Result_Released{Released: &agentv2.Released{Reason: reason}}}
}

func failed(code agentv2.ErrorCode, msg string, retry time.Duration, noSideEffects bool) *agentv2.Result {
	msg = cutText(msg, maxMessage)
	return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{
		Error:         &agentv2.TaskError{Code: code, Message: msg, RetryAfterMs: uint64(retry.Milliseconds())},
		NoSideEffects: noSideEffects,
	}}}
}

// release reports an assignment the agent does not take. It holds it until the Result is acked.
func (a *Agent) release(k key, reason agentv2.ReleaseReason) {
	a.mu.Lock()
	if _, held := a.tasks[k]; held {
		a.mu.Unlock()
		return
	}
	r := released(reason)
	r.TaskId, r.Attempt = k.id, k.attempt
	a.tasks[k] = &task{result: r, done: closedChan()}
	a.mu.Unlock()
	a.sendResult(k)
}

func closedChan() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// finish records a task's Result and sends it.
func (a *Agent) finish(k key, r *agentv2.Result) {
	a.mu.Lock()
	t, ok := a.tasks[k]
	if !ok {
		a.mu.Unlock()
		return
	}
	r.TaskId, r.Attempt = k.id, k.attempt
	if !t.started.IsZero() {
		r.DurationMs = uint64(time.Since(t.started).Milliseconds())
	}
	t.result = r
	a.mu.Unlock()
	if t.seal {
		a.record(t.assign, r)
	}
	a.log.Info("task finished", "task_id", k.id, "attempt", k.attempt, "outcome", outcomeName(r))
	a.sendResult(k)
}

func outcomeName(r *agentv2.Result) string {
	switch o := r.GetOutcome().(type) {
	case *agentv2.Result_Succeeded:
		return "succeeded"
	case *agentv2.Result_Failed:
		return "failed: " + o.Failed.GetError().GetCode().String()
	case *agentv2.Result_Released:
		return "released: " + o.Released.GetReason().String()
	case *agentv2.Result_Cancelled:
		return "cancelled"
	}
	return "unknown"
}

func (a *Agent) sendResult(k key) {
	a.mu.Lock()
	t, ok := a.tasks[k]
	if !ok || t.result == nil {
		a.mu.Unlock()
		return
	}
	r := t.result
	t.sentAt = time.Now()
	a.mu.Unlock()
	if !a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_Result{Result: r}}) {
		a.mu.Lock()
		t.sentAt = time.Time{}
		a.mu.Unlock()
	}
}

// resendResults sends again every Result not yet acknowledged: all of them on a new stream
// (all), and otherwise those sent more than three status intervals ago.
func (a *Agent) resendResults(all bool) {
	a.mu.Lock()
	var due []key
	for k, t := range a.tasks {
		if t.result != nil && (all || time.Since(t.sentAt) > 3*a.interval) {
			due = append(due, k)
		}
	}
	a.mu.Unlock()
	for _, k := range due {
		a.sendResult(k)
	}
}

// stop stops a held task that is still running and returns a channel closed once it has
// stopped, or nil when there was nothing to stop.
func (a *Agent) stop(k key, why string) chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.tasks[k]
	if !ok || t.result != nil || t.stop != "" {
		if ok && t.result == nil {
			return t.done
		}
		return nil
	}
	t.stop = why
	a.log.Info("stopping a task", "task_id", k.id, "attempt", k.attempt, "why", why)
	t.cancel()
	return t.done
}

func (a *Agent) stopAll(why string) {
	a.mu.Lock()
	var running []key
	for k, t := range a.tasks {
		if t.result == nil {
			running = append(running, k)
		}
	}
	a.mu.Unlock()
	for _, k := range running {
		a.stop(k, why)
	}
}

func (a *Agent) expireLeases(now time.Time) {
	a.mu.Lock()
	var expired []key
	for k, t := range a.tasks {
		if t.result == nil && now.After(t.leaseUntil) {
			expired = append(expired, k)
		}
	}
	a.mu.Unlock()
	for _, k := range expired {
		a.stop(k, "its lease ran out")
	}
}
