// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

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

var guides = []Guide{
	{
		Key:     "wordpress-users",
		Title:   "Manage your WordPress users with your AI, safely",
		Summary: "Find spam accounts, change roles and reset passwords by asking your AI, without it seeing anyone's email address.",
		URL:     guideBase + "wordpress-users.md",
		Systems: []string{"wordpress"},
	},
	{
		Key:     "unlock-google-workspace-account",
		Title:   "Unlock a Google Workspace account",
		Summary: "Let your AI bring back a suspended account or set a new password, and approve the change before it happens.",
		URL:     guideBase + "unlock-google-workspace-account.md",
		Systems: []string{"google_workspace"},
	},
	{
		Key:     "helpdesk-without-customer-names",
		Title:   "Answer helpdesk tickets without sharing customer names",
		Summary: "Your AI drafts replies to tickets while customer names and email addresses stay on your computer.",
		URL:     guideBase + "helpdesk-without-customer-names.md",
		Systems: []string{"zendesk", "freshdesk"},
	},
	{
		Key:     "woocommerce-shop",
		Title:   "Run your WooCommerce shop with your AI",
		Summary: "Find stuck orders, see what is running low and refund part of an order by asking your AI, without it seeing who your customers are.",
		URL:     guideBase + "woocommerce-shop.md",
		Systems: []string{"woocommerce"},
	},
	{
		Key:     "choose-what-your-ai-sees",
		Title:   "Choose what your AI may see",
		Summary: "Pick how much your AI sees for each system, check it before it reaches the AI, and fix it from any session.",
		URL:     guideBase + "choose-what-your-ai-sees.md",
	},
}
