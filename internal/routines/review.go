// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// ReviewReady names the finding that an access review waits for the person.
const ReviewReady = "access_review"

// review makes an access review from the lists kept on this machine. ok is false when it could
// not.
func (e *Engine) review(ctx context.Context, run *Run, d contract.DoReview) (out []found, ok bool) {
	r, err := e.makeReview(ctx, d)
	switch {
	case errors.Is(err, access.ErrNobody):
		run.Worked = true
		run.Did = append(run.Did, i18n.F("There is nobody to review."))
		return nil, true
	case err != nil:
		run.State = StateFailed
		run.Did = append(run.Did, i18n.F("Could not make the access review: %s", i18n.V(err.Error())))
		return nil, false
	}
	run.Worked = true
	run.Did = append(run.Did, i18n.F("Made an access review."))
	return []found{{Finding: Finding{Watch: ReviewReady, Topic: ReviewReady, Count: r.Accounts, Review: r.ID,
		Says: fmt.Sprintf("Access review: %d accounts to go through", r.Accounts)}}}, true
}

// HasAccounts says a system's people are listed on this machine, so there is something to review.
func (e *Engine) HasAccounts(ctx context.Context) bool {
	return e.cfg.Index != nil && e.cfg.Index() != nil && len(e.peopleSystems(ctx, e.cfg.Index())) > 0
}

func (e *Engine) makeReview(ctx context.Context, d contract.DoReview) (*access.Review, error) {
	if e.cfg.Index == nil || e.cfg.Index() == nil || e.cfg.Env == nil {
		return nil, access.ErrNobody
	}
	t, snaps, err := e.accessTable(ctx)
	if err != nil {
		return nil, err
	}
	q := access.Query{Filter: d.Filter, Now: e.cfg.Now()}
	for _, s := range snaps {
		if slices.Contains(d.Systems, s.Conn) || slices.Contains(d.Systems, s.ConnName) {
			q.Systems = append(q.Systems, s.Conn)
		}
	}
	if len(d.Systems) > 0 && len(q.Systems) == 0 {
		return nil, errors.New("none of its systems has a list of people")
	}
	r, err := t.NewReview(q)
	if err != nil {
		return nil, err
	}
	r.Routine = true
	return r, (&access.Reviews{State: e.cfg.State, Env: e.cfg.Env}).Add(r)
}

// accessTable is who has access to what, from the lists kept on this machine, and the lists.
func (e *Engine) accessTable(ctx context.Context) (*access.Table, []*index.Snapshot, error) {
	st := e.cfg.Index()
	systems := e.peopleSystems(ctx, st)
	kept, err := st.Access()
	if err != nil {
		return nil, nil, err
	}
	same, err := st.Decisions()
	if err != nil {
		return nil, nil, err
	}
	v := e.view(ctx, e.cfg.Now())
	var snaps []*index.Snapshot
	for _, s := range systems {
		if snap := v.snap(s.ID); snap != nil {
			snaps = append(snaps, snap)
		}
	}
	return access.Build(index.LinkPeople(snaps, same), snaps, systems, kept, same), snaps, nil
}
