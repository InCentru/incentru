# Logos

The Client shows a mark next to each connection and each AI tool. It draws every mark in one colour,
the text colour of the light or dark theme, so the marks stay quiet and follow the theme.

A system gets its brand mark only where its owner's guidelines allow the mark to name the system, in
one colour. Brand marks come from [Simple Icons](https://simpleicons.org) 16.40.0, whose path data is
released under CC0, with two exceptions: the Keycloak mark is used under the Linux Foundation's
trademark usage terms, and the Redmine mark is adapted from the Redmine logo, Copyright (C) 2009
Martin Herr, and stays under [CC BY-SA 2.5](https://creativecommons.org/licenses/by-sa/2.5/). Every
other system gets a neutral glyph or a monogram (its initials in a rounded square). A connector
module ships its own logo; see [the connector contract](connector-contract.md).

## Connectors

| Module | Mark | Source (Simple Icons slug) | Guidelines |
|---|---|---|---|
| `bamboohr` | monogram | — | — |
| `confluence` | brand | `confluence` | <https://www.atlassian.com/company/news/press-kit> |
| `discord` | brand | `discord` | <https://discord.com/branding> |
| `echo` | glyph (repeat arrows) | — | — |
| `entra_id` | monogram | — | — |
| `freshdesk` | monogram | — | — |
| `gitea` | brand | `gitea` | — |
| `github` | brand | `github` | <https://github.com/logos> |
| `gitlab` | brand | `gitlab` | <https://about.gitlab.com/handbook/marketing/corporate-marketing/brand-activation/trademark-guidelines/> |
| `google_workspace` | brand | `google` | <https://about.google/brand-resource-center/brand-elements/> |
| `grafana` | brand | `grafana` | — |
| `http` | glyph (globe) | — | — |
| `jira` | brand | `jira` | <https://atlassian.design/foundations/logos/> |
| `keycloak` | brand | `keycloak` | <https://www.linuxfoundation.org/legal/trademark-usage> |
| `ldap` | glyph (tree) | — | — |
| `llm` | glyph (spark) | — | — |
| `matrix` | brand | `matrix` | — |
| `mattermost` | brand | `mattermost` | <https://www.mattermost.org/brand-guidelines/> |
| `microsoft_teams` | monogram | — | — |
| `nextcloud` | brand | `nextcloud` | <https://nextcloud.com/trademarks/> |
| `noop` | glyph (dashed circle) | — | — |
| `ntfy` | brand | `ntfy` | — |
| `okta` | brand | `okta` | <https://www.okta.com/terms-of-use-for-okta-content/> |
| `pagerduty` | brand | `pagerduty` | <https://www.pagerduty.com/brand/> |
| `redmine` | brand | `redmine` | <https://www.redmine.org/projects/redmine/wiki/logo> |
| `scim` | glyph (two people) | — | — |
| `secret` | glyph (key) | — | — |
| `servicenow` | monogram | — | — |
| `slack` | monogram | — | — |
| `smtp` | glyph (envelope) | — | — |
| `snipe_it` | monogram | — | — |
| `sql` | glyph (database) | — | — |
| `zendesk` | brand | `zendesk` | <https://brandland.zendesk.com> |

## AI tools

The Client recognises an AI tool by the id or name it gives when it connects, trying the most
specific pattern first.

| Tool | Matches | Mark | Source (Simple Icons slug) | Guidelines |
|---|---|---|---|---|
| Claude Code | `claude code`, `claude-code` | brand | `claudecode` | — |
| Claude Desktop | `claude` (connects as `claude-ai`) | brand | `claude` | — |
| Cursor | `cursor` | brand | `cursor` | <https://cursor.com/brand> |
| Gemini CLI | `gemini` | brand | `googlegemini` | — |
| LM Studio | `lm studio`, `lm-studio`, `lmstudio` | brand | `lmstudio` | <https://lmstudio.ai/brand> |
| Any other tool (VS Code, Codex, ...) | — | initials | — | — |

The marks are trademarks of their owners. incentru shows them only to name the systems it works with;
this implies no endorsement or affiliation.
