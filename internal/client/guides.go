// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"

	"github.com/InCentru/incentru/internal/i18n"
)

// guideBase is where the guides are published: the docs/guides folder of the incentru repository.
const guideBase = "https://github.com/InCentru/incentru/blob/main/docs/guides/"

// Guide is a step-by-step guide for an everyday task, written for someone who has never used a
// terminal. The Client links to it from its empty screens, the systems gallery and Health.
type Guide struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	URL     string `json:"url"`
	// Systems lists the connector keys the guide is about. A guide with none is about incentru
	// as a whole.
	Systems []string `json:"systems,omitempty"`
	// Kinds lists the quick start's tiles the guide goes with (KINDS in ui/src/places/firstrun.ts).
	// Each tile has at most one guide.
	Kinds []string `json:"kinds,omitempty"`
}

// guides lists the guides, their titles and summaries written in the language ctx carries.
func guides(ctx context.Context) []Guide {
	return []Guide{
		{
			Key:     "wordpress-site",
			Title:   i18n.Tc(ctx, "Look after a WordPress site"),
			Summary: i18n.Tc(ctx, "Know when your site is down, see what to fix on it, and find spam accounts."),
			URL:     guideBase + "wordpress-site.md",
			Systems: []string{"website", "wordpress"},
			Kinds:   []string{"site"},
		},
		{
			Key:     "woocommerce-shop",
			Title:   i18n.Tc(ctx, "Look after a small shop"),
			Summary: i18n.Tc(ctx, "See which orders are stuck and what is running low, and refund an order after checking it first."),
			URL:     guideBase + "woocommerce-shop.md",
			Systems: []string{"woocommerce"},
			Kinds:   []string{"shop"},
		},
		{
			Key:     "office",
			Title:   i18n.Tc(ctx, "Look after an office on Google Workspace or Microsoft 365"),
			Summary: i18n.Tc(ctx, "Check up your staff accounts, close the accounts of someone who leaves, and get a weekly list of what to tidy up."),
			URL:     guideBase + "office.md",
			Systems: []string{"google_workspace", "microsoft_365", "entra_id"},
			Kinds:   []string{"google", "microsoft"},
		},
		{
			Key:     "helpdesk",
			Title:   i18n.Tc(ctx, "Look after a helpdesk"),
			Summary: i18n.Tc(ctx, "See which tickets are waiting too long, and pass someone's tickets to a colleague."),
			URL:     guideBase + "helpdesk.md",
			Systems: []string{"zendesk", "freshdesk"},
			Kinds:   []string{"help"},
		},
		{
			Key:     "wordpress-users",
			Title:   i18n.Tc(ctx, "Manage the people on your WordPress site"),
			Summary: i18n.Tc(ctx, "Remove spam accounts, change what someone can do, or give them a new password."),
			URL:     guideBase + "wordpress-users.md",
			Systems: []string{"wordpress"},
		},
		{
			Key:     "unlock-google-workspace-account",
			Title:   i18n.Tc(ctx, "Unlock a Google Workspace account"),
			Summary: i18n.Tc(ctx, "Turn a suspended account back on, or give someone a new password."),
			URL:     guideBase + "unlock-google-workspace-account.md",
			Systems: []string{"google_workspace"},
		},
		{
			Key:     "helpdesk-without-customer-names",
			Title:   i18n.Tc(ctx, "Share a ticket without your customer's name"),
			Summary: i18n.Tc(ctx, "Copy a ticket with stand-ins in place of names, and put the names back in the reply."),
			URL:     guideBase + "helpdesk-without-customer-names.md",
			Systems: []string{"zendesk", "freshdesk"},
		},
		{
			Key:     "choose-what-your-ai-sees",
			Title:   i18n.Tc(ctx, "Choose what your AI may see"),
			Summary: i18n.Tc(ctx, "Pick how much your AI sees for each system, check it before it reaches the AI, and fix it from any session."),
			URL:     guideBase + "choose-what-your-ai-sees.md",
		},
		{
			Key:     "share-what-you-built",
			Title:   i18n.Tc(ctx, "Share what you built"),
			Summary: i18n.Tc(ctx, "Offer a task you made or an action you added to everybody, with your details taken out."),
			URL:     guideBase + "share-what-you-built.md",
		},
	}
}
