// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/fileutil"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

// Only the assignment in hand supplies credentials. A cached plan retains
// connector definitions and connection ids, never the message or its secrets.
type fileCalls struct {
	a       *Agent
	t       *task
	systems map[string]*agentv2.TaskSystem
}

func (c *fileCalls) call(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	r, d, _ := c.parts(ctx, t, nil)
	return r, d
}

func (c *fileCalls) parts(ctx context.Context, t *agentv2.Task, each func([]byte) error) (*agentv2.Result, string, bool) {
	inv := t.GetInvoke()
	sys := c.systems[inv.GetConnection().GetId()]
	if sys == nil || sys.Connector != inv.Connector || c.a.check(t) != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
		return fileBad("This action is not available on the node."), "", false
	}
	if lock, what := c.a.lockRefusal(t); lock != "" {
		return refusedResult(lock, what), "", false
	}
	inv.Connection = c.t.rotated.latest(sys.Connection)
	timeout := DefaultTimeout
	if t.TimeoutMs != 0 {
		timeout = time.Duration(t.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeoutCause(ctx, timeout, errTimeout)
	defer cancel()
	inner := &task{assign: &agentv2.Assign{Task: t, Attempt: 1, Limits: sys.Limits}, parts: each, parent: c.t, seal: c.t.seal}
	r := c.a.run(ctx, inner)
	return r, inner.detail, inner.streamed
}

func (rs *rotatedSecrets) latest(conn *agentv2.Connection) *agentv2.Connection {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	var cfg fileObject
	if len(rs.list) == 0 || json.Unmarshal(conn.ConfigJson, &cfg) != nil {
		return conn
	}
	for _, r := range rs.list {
		if r.ConnectionId != conn.Id {
			continue
		}
		v, _ := cfg[r.Field].(fileObject)
		old, _ := v["secret_ref"].(string)
		if old != "" && slices.Contains(r.ReplacedRefs, old) {
			v["secret_ref"] = r.Ref
		}
	}
	raw, _ := json.Marshal(cfg)
	return &agentv2.Connection{Id: conn.Id, ConfigJson: raw}
}

func (a *Agent) keepFileRotations(t *task, s *tasks.Store, id string) error {
	path := filepath.Join(s.State, "rotations")
	name := "rotations:" + id
	raw, err := os.ReadFile(path)
	if err == nil {
		n, plain, err := s.Env.Get(string(raw))
		if err != nil || n != name || json.Unmarshal([]byte(plain), &t.rotated.list) != nil {
			return errors.New("cannot open replaced credentials")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	t.rotated.save = func(list []*agentv2.RotatedSecret) {
		raw, err := json.Marshal(list)
		if err == nil {
			var ref string
			ref, err = s.Env.Put(name, string(raw))
			if err == nil {
				err = fileutil.WriteAtomic(s.State, "rotations", []byte(ref), 0600)
			}
		}
		if err != nil {
			a.log.Warn("cannot save the replaced credentials of a task run", "run", id)
		}
	}
	// A later assignment with a new reference confirms the replacement
	// or supersedes it. Never send an old rotation for another target.
	n := len(t.rotated.list)
	t.rotated.list = slices.DeleteFunc(t.rotated.list, func(r *agentv2.RotatedSecret) bool {
		for _, sys := range t.assign.Task.GetTaskFile().Systems {
			var cfg fileObject
			if sys.Connection.Id == r.ConnectionId && json.Unmarshal(sys.Connection.ConfigJson, &cfg) == nil {
				field, _ := cfg[r.Field].(fileObject)
				ref, _ := field["secret_ref"].(string)
				if slices.Contains(r.ReplacedRefs, ref) {
					return false
				}
			}
		}
		return true
	})
	if n != len(t.rotated.list) {
		t.rotated.save(t.rotated.list)
	}
	return nil
}

func jsonHash(parts ...any) string {
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func fileBad(s string) *agentv2.Result {
	return failed(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, cutText(s, maxMessage), 0, true)
}
func fileOK(out fileObject) *agentv2.Result {
	raw, err := json.Marshal(out)
	if err != nil {
		return fileFault(err)
	}
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}
}
func fileFault(err error) *agentv2.Result {
	switch {
	case errors.Is(err, errOrgKeyUnavailable):
		return released(agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE)
	case errors.Is(err, tasks.ErrNotFound), errors.Is(err, tasks.ErrTooLate):
		return failed(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "This node no longer holds the run.", 0, true)
	}
	return failed(agentv2.ErrorCode_ERROR_CODE_AGENT, "The node could not keep or read the task run.", 0, false)
}

func (p *filePlan) binding(k *orgKey, settings fileObject) string {
	changes, _ := p.plan.Changes()
	if changes == 0 && p.plan.AllKinds().Any == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, k.binding)
	mac.Write([]byte(p.plan.Bound()))
	raw, _ := json.Marshal(settings)
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *filePlan) approved(keys *keyring, want string, settings fileObject) bool {
	matches := func(k *orgKey) bool { return hmac.Equal([]byte(want), []byte(p.binding(k, settings))) }
	if matches(keys.cur()) {
		return true
	}
	for _, k := range keys.earlier {
		if matches(k) {
			return true
		}
	}
	return false
}

func (a *Agent) newFilePlan(in *fileInput, s *tasks.Store, id string) *filePlan {
	p := &filePlan{given: &tasks.GivenFile{ID: id, File: in.file}}
	conns := in.conns
	name := in.file.Name
	p.engine = tasks.New(tasks.Config{
		Given: p.given, Store: s, Made: tasks.NewMadePasswords(),
		Conns: func() ([]tasks.Conn, error) { return slices.Clone(conns), nil },
		Run:   p.calls.call, RunParts: p.calls.parts,
		Activity: func(entry activity.Entry) {
			if a.cfg.Activity != nil {
				entry.Task, entry.Run, entry.Tool = name, id, "task-file"
				a.cfg.Activity(entry)
			}
		},
	})
	return p
}

func (a *Agent) runFile(ctx context.Context, t *task, f *agentv2.TaskFile) *agentv2.Result {
	in, err := a.fileInput(ctx, f)
	if err != nil {
		return fileBad(err.Error())
	}
	description, problems := in.describe()
	if f.Op == agentv2.TaskFile_OP_DESCRIBE {
		return fileOK(description)
	}
	if len(problems) > 0 {
		return fileBad(problems[0]["text"].(string))
	}
	if f.RunKey == "" {
		return fileBad("Give this run a key.")
	}
	keys := a.orgKeys()
	if keys.cur() == nil {
		return fileFault(errOrgKeyUnavailable)
	}
	id := fileID(f.RunKey)
	slot, release := a.files.acquire(id)
	defer release()
	s, err := a.fileStore(id, f.Op != agentv2.TaskFile_OP_UNDO)
	if err != nil {
		return fileFault(err)
	}
	r, err := s.Load(id)
	if err != nil && !errors.Is(err, tasks.ErrNotFound) {
		return fileFault(err)
	}
	if r != nil && expiredFile(r, time.Now()) {
		return fileFault(tasks.ErrTooLate)
	}
	if r == nil && f.Op == agentv2.TaskFile_OP_UNDO {
		return fileFault(tasks.ErrNotFound)
	}
	if r != nil && f.Op == agentv2.TaskFile_OP_CHECK {
		return failed(agentv2.ErrorCode_ERROR_CODE_CONFLICT, "This run already started.", 0, true)
	}
	// A run that started keeps its connections, also when an integration no longer has the word.
	if name := in.unused(); r == nil && name != "" {
		return fileBad(fmt.Sprintf("No step of this task runs on %s.", name))
	}
	req := tasks.Request{}
	if f.Op != agentv2.TaskFile_OP_UNDO && (r == nil || !r.Over() && len(r.Plan.Passwords) > 0) {
		req, err = in.request(t.assign.Task, keys)
		if err != nil {
			return fileBad(err.Error())
		}
	}
	// Never attach a saved change or undo to a different target. The settings of a connection may
	// have been edited since, which matters for what is still to be changed but not for an undo.
	target, exact := jsonHash(f.File, in.targets), jsonHash(f.File, in.settings)
	if r != nil && (r.Plan.GivenTarget != target || !r.Over() && f.Op == agentv2.TaskFile_OP_START && r.Plan.GivenSettings != exact) {
		return fileBad("Use the file and connections this run started with.")
	}
	if err = a.keepFileRotations(t, s, id); err != nil {
		return fileFault(err)
	}
	// Check every credential before the first change. Once a run is
	// finished, replaying its answer needs no access to the systems.
	if r == nil || !r.Over() || f.Op == agentv2.TaskFile_OP_UNDO {
		for _, sys := range f.Systems {
			if _, err := a.connection(t.rotated.latest(sys.Connection), &filled{}); err != nil {
				if errors.Is(err, errSecretUnavailable) {
					return released(agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE)
				}
				return fileBad(err.Error())
			}
		}
	}
	hash := sha256.New()
	hash.Write([]byte(exact))
	enc := json.NewEncoder(hash)
	_ = enc.Encode(req.Inputs)
	_ = enc.Encode(req.StopIf)
	for _, table := range in.file.Tables {
		_ = enc.Encode(table.Key)
		hash.Write(req.Tables[table.Key].Rows)
	}
	match := [32]byte(hash.Sum(nil))
	p := slot.live
	if p == nil || r != nil || f.Op == agentv2.TaskFile_OP_CHECK || p.match != match || time.Now().After(p.plan.Expires) {
		if slot.timer != nil {
			slot.timer.Stop()
		}
		slot.live = nil
		if r == nil {
			if err = os.RemoveAll(filepath.Join(s.State, tasks.Dir)); err != nil {
				return fileFault(err)
			}
		}
		p = a.newFilePlan(in, s, id)
		p.match = match
	}
	p.calls = fileCalls{a: a, t: t, systems: map[string]*agentv2.TaskSystem{}}
	for _, sys := range f.Systems {
		p.calls.systems[sys.Connection.Id] = sys
	}
	p.given.Stop = ctx.Done()
	p.given.Progress = func(r *tasks.Run) { in.progress(t, r) }
	p.given.Checked = func(n int) {
		raw, _ := json.Marshal(fileCounts{"things": n})
		t.progress.Store(&raw)
	}
	defer func() {
		p.calls = fileCalls{}
		p.given.Stop = nil
		p.given.Progress = nil
		p.given.Checked = nil
	}()
	initial := []byte(`{"things":0}`)
	t.progress.Store(&initial)
	if r != nil {
		cut := r.State == tasks.RunUndoing
		r, err = p.engine.ContinueGiven(ctx, r, f.Op == agentv2.TaskFile_OP_UNDO, req.Inputs)
		if err != nil {
			return fileFault(err)
		}
		if f.Op == agentv2.TaskFile_OP_UNDO {
			return in.undo(ctx, p.engine, r, f.Undo, cut)
		}
	} else {
		if p.plan == nil {
			p.plan, err = p.engine.Plan(ctx, tasks.PrefixGiven+id, req, nil)
			if ctx.Err() != nil {
				return fileInterrupted(ctx, f.Op)
			}
			if err != nil {
				return fileBad(err.Error())
			}
			var why []string
			for _, m := range p.plan.Blocked() {
				if tasks.IsUnread(m) {
					return fileBad(needID)
				}
				why = append(why, m.English())
			}
			if len(why) > 0 {
				return fileBad(strings.Join(why, " "))
			}
			p.plan.GivenTarget, p.plan.GivenSettings = target, exact
			slot.live = p
			slot.timer = time.AfterFunc(time.Until(p.plan.Expires), func() {
				run, release := a.files.acquire(id)
				defer release()
				if run.live == p {
					run.live = nil
				}
			})
		}
		if f.Op == agentv2.TaskFile_OP_CHECK || !p.approved(keys, f.Binding, in.settings) {
			out, err := in.output(p.engine, p.plan, true)
			if err != nil {
				return fileFault(err)
			}
			out["binding"] = p.binding(keys.cur(), in.settings)
			if f.Op == agentv2.TaskFile_OP_START {
				return fileOK(fileObject{"state": "again", "check": out, "counts": fileCounts{}, "undo": "no", "undo_for_ms": 0, "things": nil, "rows": nil, "truncated": false})
			}
			return fileOK(out)
		}
		if p.plan.Brake != nil && !f.ReleaseBrake {
			return failed(agentv2.ErrorCode_ERROR_CODE_CONFLICT, "This check stopped at a brake. Review the changes before releasing it.", 0, true)
		}
		if ctx.Err() != nil {
			return fileInterrupted(ctx, f.Op)
		}
		slot.timer.Stop()
		slot.live = nil
		r, err = p.engine.Start(ctx, p.plan.ID, tasks.By{Released: f.ReleaseBrake, Tool: "task-file"}, time.Time{})
		if err != nil {
			return fileFault(err)
		}
	}
	out, err := in.started(ctx, p.engine, r)
	if err != nil {
		return fileFault(err)
	}
	// A run that ended before the stop reached it is answered as what it is.
	if ctx.Err() != nil && !r.Over() && !errors.Is(context.Cause(ctx), errTimeout) {
		raw, _ := json.Marshal(out)
		return &agentv2.Result{Outcome: &agentv2.Result_Cancelled{Cancelled: &agentv2.Cancelled{OutputJson: raw}}}
	}
	return fileOK(out)
}

func fileInterrupted(ctx context.Context, op agentv2.TaskFile_Op) *agentv2.Result {
	if op == agentv2.TaskFile_OP_START {
		// START can be cancelled during the fresh check, before there
		// is a saved run to report.
		out := fileObject{"state": "stopped", "counts": fileCounts{}, "undo": "no", "undo_for_ms": 0, "things": fileObject{"rows": []fileRow{}}, "rows": []fileObject{}, "truncated": false}
		if errors.Is(context.Cause(ctx), errTimeout) {
			return fileOK(out)
		}
		raw, _ := json.Marshal(out)
		return &agentv2.Result{Outcome: &agentv2.Result_Cancelled{Cancelled: &agentv2.Cancelled{NoSideEffects: true, OutputJson: raw}}}
	}
	if errors.Is(context.Cause(ctx), errTimeout) {
		return failed(agentv2.ErrorCode_ERROR_CODE_TIMEOUT, "The check took too long.", 0, true)
	}
	return &agentv2.Result{Outcome: &agentv2.Result_Cancelled{Cancelled: &agentv2.Cancelled{NoSideEffects: true}}}
}

// undo takes back what pick names. cut says an earlier undo of the run was interrupted: what it left
// to check no longer has the state pick asks for, and still isn't undone.
func (in *fileInput) undo(ctx context.Context, e *tasks.Engine, r *tasks.Run, pick *agentv2.TaskUndo, cut bool) *agentv2.Result {
	w := tasks.UndoWhat{Items: map[string]bool{}, Picks: map[string]map[int]bool{}}
	wanted := map[int]bool{}
	err := in.walk(e, r.Plan, false, func(row fileRow) {
		if cut && row.State == "check" && row.matches(&agentv2.TaskUndo{Block: pick.GetBlock(), Numbers: pick.GetNumbers()}) {
			wanted[row.N] = true
		}
		if !row.matches(pick) {
			return
		}
		if row.Changes > 0 || row.State == "check" {
			wanted[row.N] = true
		}
		if row.item != nil {
			if row.item.CanUndo() {
				w.Items[row.item.ID] = true
			}
			return
		}
		if w.Picks[row.block] == nil {
			w.Picks[row.block] = map[int]bool{}
		}
		w.Picks[row.block][row.number] = true
	})
	if err != nil {
		return fileFault(err)
	}
	next, err := e.UndoGiven(ctx, r.ID, w)
	if err == nil {
		r = next
	} else if !errors.Is(err, tasks.ErrNothingUndo) {
		return fileFault(err)
	}
	out, err := in.output(e, r.Plan, false)
	if err != nil {
		return fileFault(err)
	}
	out["state"] = "undone"
	if err = in.walk(e, r.Plan, false, func(row fileRow) {
		if wanted[row.N] && row.State != "undone" {
			out["state"] = "partly"
		}
	}); err != nil {
		return fileFault(err)
	}
	return fileOK(out)
}
