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
	"github.com/InCentru/incentru/internal/i18n"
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
	title, body, link := notificationText(fresh, port(), o.lang())
	if err := notify(title, body, link); err != nil {
		o.log.Warn("the desktop notification could not be shown", "error", err)
	}
}

// notificationText is the notification for the new changes: one change says who asks for what
// and where, several only say how many.
func notificationText(fresh []client.ApprovalSummary, port int, lang string) (title, body, link string) {
	if len(fresh) > 1 {
		return i18n.N(lang, len(fresh), "%d change waits for your approval", "%d changes wait for your approval", len(fresh)),
			i18n.T(lang, "Open InCentru to look at them."), fmt.Sprintf("http://127.0.0.1:%d/#approvals", port)
	}
	c := fresh[0]
	who := c.AIToolName
	if who == "" {
		who = c.AITool
	}
	what := strings.ToLower(preview.Humanize(c.Action))
	switch {
	case who == "" && what == "" && c.Connection == "":
		body = i18n.T(lang, "An AI tool asks to make a change")
	case who == "" && what == "":
		body = i18n.T(lang, "An AI tool asks to make a change in %s", c.Connection)
	case who == "":
		if c.Connection == "" {
			body = i18n.T(lang, "An AI tool asks to %s", what)
		} else {
			body = i18n.T(lang, "An AI tool asks to %s in %s", what, c.Connection)
		}
	case what == "":
		if c.Connection == "" {
			body = i18n.T(lang, "%s asks to make a change", who)
		} else {
			body = i18n.T(lang, "%s asks to make a change in %s", who, c.Connection)
		}
	case c.Connection == "":
		body = i18n.T(lang, "%s asks to %s", who, what)
	default:
		body = i18n.T(lang, "%s asks to %s in %s", who, what, c.Connection)
	}
	return i18n.T(lang, "A change waits for your approval"), desktop.Clean(body) + ".", client.ApprovalLink(port, c.ID)
}
