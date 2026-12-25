// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/contract"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const (
	// paceTries is how often a call a system had no room for is made in all.
	paceTries = 5
	// paceMost is the longest wait between two of them.
	paceMost = 2 * time.Minute
)

// paceFirst is the first wait when the system does not say how long; each later one is twice as
// long.
var paceFirst = 5 * time.Second

// clock holds back the calls of a list after a system said there were too many.
type clock struct {
	mu    sync.Mutex
	until time.Time
	// stop, once closed, ends every wait.
	stop <-chan struct{}
}

// hold makes the next calls wait: for as long as the system asks, or by the number of the try.
func (c *clock) hold(asked time.Duration, try int) {
	if asked <= 0 {
		asked = paceFirst << try
	}
	until := time.Now().Add(min(asked, paceMost))
	c.mu.Lock()
	defer c.mu.Unlock()
	if until.After(c.until) {
		c.until = until
	}
}

// wait waits until calls may go on. It returns false when it was stopped first.
func (c *clock) wait(ctx context.Context) bool {
	for {
		c.mu.Lock()
		d := time.Until(c.until)
		c.mu.Unlock()
		if d <= 0 {
			return true
		}
		t := time.NewTimer(d)
		select {
		case <-t.C:
		case <-c.stop:
			t.Stop()
			return false
		case <-ctx.Done():
			t.Stop()
			return false
		}
	}
}

// pace, in a context, keeps the calls made in it within the systems' limits.
type pace struct {
	*clock
	// plans says the calls work out a plan: they are not made again one by one, as the whole
	// plan is, and limited says that it should be.
	plans   bool
	limited atomic.Bool
	// before is how often the plan was worked out before.
	before int
}

type paceKey struct{}

func withPace(ctx context.Context, p *pace) context.Context {
	return context.WithValue(ctx, paceKey{}, p)
}

// run runs one call on this machine, at the pace of ctx when it has one. A call a system had no
// room for is then made again when it changed nothing: once says that such an answer means that.
func (e *Engine) run(ctx context.Context, t *agentv2.Task, once bool) (*agentv2.Result, string) {
	p, _ := ctx.Value(paceKey{}).(*pace)
	for try := 0; ; try++ {
		r, detail := e.cfg.Run(ctx, t)
		failed := r.GetFailed()
		if p == nil || failed.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED {
			return r, detail
		}
		p.hold(time.Duration(min(failed.GetError().GetRetryAfterMs(), uint64(paceMost.Milliseconds())))*time.Millisecond, p.before+try)
		if p.plans {
			p.limited.Store(true)
			return r, detail
		}
		if !once && !failed.GetNoSideEffects() || try+1 >= paceTries || !p.wait(ctx) {
			return r, detail
		}
	}
}

// read runs a call that only reads.
func (e *Engine) read(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	return e.run(ctx, t, true)
}

// sentOnce says that when a system answers a call of the action with "too many requests", the
// action changed nothing: it only reads, or its one request that changes something is its last.
func sentOnce(a *contract.Action) bool {
	if a == nil {
		return false
	}
	if a.ReadOnly {
		return true
	}
	for i, r := range a.Requests {
		switch strings.ToUpper(r.Method) {
		case http.MethodGet, http.MethodHead:
		default:
			return i == len(a.Requests)-1 && r.ForEach == "" && r.Paginate == nil
		}
	}
	return false
}
