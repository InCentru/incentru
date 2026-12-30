// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"time"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/desktop"
	"github.com/InCentru/incentru/internal/i18n"
)

// notifyEvery is how often the Client looks for changes that newly wait for approval.
const notifyEvery = 3 * time.Second

// watchApprovals tells the owner, with notify, about each change that starts waiting for
// approval while the Client runs, unless the owner turned that off. The text never holds the
// values of a change: it can show on a locked screen. Changes already waiting at the start
// are not announced.
func (o *nodeOps) watchApprovals(ctx context.Context, notify func(client.Notice) error) {
	seen := map[string]bool{}
	first := true
	tick := time.NewTicker(notifyEvery)
	defer tick.Stop()
	for {
		o.notifyNew(ctx, seen, first, notify)
		first = false
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// notifyNew looks once at the changes that wait, and notifies about the ones not in seen.
func (o *nodeOps) notifyNew(ctx context.Context, seen map[string]bool, quiet bool, notify func(client.Notice) error) {
	_, data, err := o.open()
	if err != nil {
		return
	}
	reach := data.Settings.Reaching()
	if !quiet && reach.Quiet(time.Now()) {
		return // the changes stay new until the quiet hours end
	}
	v, err := o.Approvals(ctx)
	if err != nil {
		return
	}
	var fresh []client.ApprovalSummary
	for _, c := range v.Changes {
		if c.State != approval.Pending || c.NotYours || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		fresh = append(fresh, c)
	}
	if quiet || len(fresh) == 0 {
		return
	}
	if !reach.Here.Urgent {
		return
	}
	if err := notify(notificationText(fresh, o.lang())); err != nil {
		o.log.Warn("the desktop notification could not be shown", "error", err)
	}
}

// notificationText is the notification for the new changes: one change says who asks for what
// and where, and can be approved from the notification; several only say how many.
func notificationText(fresh []client.ApprovalSummary, lang string) client.Notice {
	if len(fresh) > 1 {
		return client.Notice{
			Title: i18n.N(lang, len(fresh), "%d change waits for your approval", "%d changes wait for your approval", len(fresh)),
			Body:  i18n.T(lang, "Open incentru to look at them."), Route: "approvals"}
	}
	c := fresh[0]
	return client.Notice{Title: i18n.T(lang, "A change waits for your approval"), Body: client.AskText(c, lang) + ".",
		Route: "approvals/" + c.ID, ApproveID: c.ID}
}

// desktopNotify shows n with the system's own notification, whose click opens the page in the
// incentru app when it is installed, or in the browser.
func desktopNotify(dir string, port func() int) func(client.Notice) error {
	return func(n client.Notice) error {
		return desktop.Notify(n.Title, n.Body, client.AppLink(dir, port(), n.Route))
	}
}
