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
}

// guides lists the guides, their titles and summaries written in the language ctx carries.
func guides(ctx context.Context) []Guide {
	return []Guide{
		{
			Key:     "wordpress-users",
			Title:   i18n.Tc(ctx, "Manage your WordPress users with your AI, safely"),
			Summary: i18n.Tc(ctx, "Find spam accounts, change roles and reset passwords by asking your AI, without it seeing anyone's email address."),
			URL:     guideBase + "wordpress-users.md",
			Systems: []string{"wordpress"},
		},
		{
			Key:     "unlock-google-workspace-account",
			Title:   i18n.Tc(ctx, "Unlock a Google Workspace account"),
			Summary: i18n.Tc(ctx, "Let your AI bring back a suspended account or set a new password, and approve the change before it happens."),
			URL:     guideBase + "unlock-google-workspace-account.md",
			Systems: []string{"google_workspace"},
		},
		{
			Key:     "helpdesk-without-customer-names",
			Title:   i18n.Tc(ctx, "Answer helpdesk tickets without sharing customer names"),
			Summary: i18n.Tc(ctx, "Your AI drafts replies to tickets while customer names and email addresses stay on your computer."),
			URL:     guideBase + "helpdesk-without-customer-names.md",
			Systems: []string{"zendesk", "freshdesk"},
		},
		{
			Key:     "woocommerce-shop",
			Title:   i18n.Tc(ctx, "Run your WooCommerce shop with your AI"),
			Summary: i18n.Tc(ctx, "Find stuck orders, see what is running low and refund part of an order by asking your AI, without it seeing who your customers are."),
			URL:     guideBase + "woocommerce-shop.md",
			Systems: []string{"woocommerce"},
		},
		{
			Key:     "choose-what-your-ai-sees",
			Title:   i18n.Tc(ctx, "Choose what your AI may see"),
			Summary: i18n.Tc(ctx, "Pick how much your AI sees for each system, check it before it reaches the AI, and fix it from any session."),
			URL:     guideBase + "choose-what-your-ai-sees.md",
		},
	}
}
