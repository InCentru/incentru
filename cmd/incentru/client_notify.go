// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/desktop"
	"github.com/InCentru/incentru/internal/preview"
)

// notifyEvery is how often the Client looks for changes that newly wait for approval.
const notifyEvery = 3 * time.Second

// watchApprovals tells the owner, with notify, about each change that starts waiting for
// approval while the Client runs, unless the owner turned that off. The text never holds the
// values of a change: it can show on a locked screen. Changes already waiting at the start
// are not announced.
func (o *nodeOps) watchApprovals(ctx context.Context, port func() int, notify func(title, body, link string) error) {
	seen := map[string]bool{}
	first := true
	tick := time.NewTicker(notifyEvery)
	defer tick.Stop()
	for {
		o.notifyNew(ctx, seen, first, port, notify)
		first = false
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// notifyNew looks once at the changes that wait, and notifies about the ones not in seen.
func (o *nodeOps) notifyNew(ctx context.Context, seen map[string]bool, quiet bool, port func() int, notify func(title, body, link string) error) {
	v, err := o.Approvals(ctx)
	if err != nil {
		return
	}
	var fresh []client.ApprovalSummary
	for _, c := range v.Changes {
		if c.State != approval.Pending || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		fresh = append(fresh, c)
	}
	if quiet || len(fresh) == 0 {
		return
	}
	if _, data, err := o.open(); err != nil || data.Settings.NotifyOff {
		return
	}
	title, body, link := notificationText(fresh, port())
	if err := notify(title, body, link); err != nil {
		o.log.Warn("the desktop notification could not be shown", "error", err)
	}
}

// notificationText is the notification for the new changes: one change says who asks for what
// and where, several only say how many.
func notificationText(fresh []client.ApprovalSummary, port int) (title, body, link string) {
	if len(fresh) > 1 {
		return fmt.Sprintf("%d changes wait for your approval", len(fresh)), "Open InCentru to look at them.",
			fmt.Sprintf("http://127.0.0.1:%d/#approvals", port)
	}
	c := fresh[0]
	who := c.AIToolName
	if who == "" {
		who = c.AITool
	}
	if who == "" {
		who = "An AI tool"
	}
	what := strings.ToLower(preview.Humanize(c.Action))
	if what == "" {
		what = "make a change"
	}
	body = who + " asks to " + what
	if c.Connection != "" {
		body += " in " + c.Connection
	}
	return "A change waits for your approval", desktop.Clean(body) + ".", client.ApprovalLink(port, c.ID)
}
