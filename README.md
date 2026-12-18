<p align="center">
  <img src="docs/images/logo.svg" width="96" alt="">
</p>

<h1 align="center">InCentru</h1>

<p align="center">
  <strong>AI does the work. Only you see the data.</strong><br>
  Your AI tool can unlock accounts, answer tickets and look people up in your systems.<br>
  <b>incentru</b> gives it placeholders like <code>[name 1]</code> and keeps the real people on your computer.
  Open source under Apache 2.0.
</p>

<p align="center">
  <a href="https://github.com/InCentru/incentru/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/InCentru/incentru?style=flat-square&color=18181b&label=release"></a>
  <a href="LICENSE"><img alt="Licence: Apache-2.0" src="https://img.shields.io/badge/licence-Apache--2.0-18181b?style=flat-square"></a>
  <a href="https://github.com/InCentru/incentru/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/InCentru/incentru/actions/workflows/ci.yml/badge.svg"></a>
</p>

<p align="center">
  <a href="#try-it-in-two-minutes">Try it</a> ·
  <a href="https://incentru.com">Website</a> ·
  <a href="https://marketplace.incentru.com">Integrations</a> ·
  <a href="https://incentru.com/docs/cli/">Docs</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<p align="center">
  <picture>
    <source srcset="docs/images/lens-hero.svg" type="image/svg+xml">
    <img src="docs/images/lens-hero.png" width="880" alt="A Monday morning in IT as an AI tool sees it: an AI session, five helpdesk tickets and a staff directory where every person is a placeholder such as [name 1] and every message is held back. A glass lens moves over it, magnifies what is under it and shows the same view with the real people: Priya Nair, locked out after getting a new phone, Jonas Berg, Omar Haddad, and two changes waiting for approval.">
  </picture>
  <br>
  <sub>The lens is the InCentru Client, on your computer: the only place the real names appear.</sub>
</p>

Most IT requests are the same few jobs: someone is locked out, a ticket needs an owner, a new
starter needs accounts. An AI tool could do most of that, but to do it, it reads every name, email
and message it touches, and sends them to whoever runs the model.

incentru sits between your AI tool and your systems, on your own computer. It does the lookups and
the changes itself and gives the AI placeholders instead of people. The AI can still find, compare
and plan. You follow each session in the InCentru Client with the real names, and nothing changes
until you approve it there. It works with any AI tool that speaks MCP and any model, hosted or
local. It's a single program, and it needs no account.

## Try it in two minutes

Example Org is a made-up company with a staff directory, a helpdesk, a website and an online shop
(WordPress and WooCommerce) that incentru runs on your computer, so you can try everything without
touching your own systems. Everything is invented and kept in memory, and nothing leaves your
computer.

1. Install incentru. No terminal needed:
   - Windows: [`incentru_setup_windows_amd64.exe`](https://github.com/InCentru/incentru/releases/latest/download/incentru_setup_windows_amd64.exe), then run it.
   - macOS: [`incentru_macos.dmg`](https://github.com/InCentru/incentru/releases/latest/download/incentru_macos.dmg), then drag InCentru to Applications.
   - Linux: [`incentru_linux_amd64.deb`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.deb) or [`.rpm`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.rpm), then open InCentru from your apps.

   Or in a terminal, where the script checks the download against the signed release before it
   installs it. Other ways to install are in [More](#more).

   ```sh
   curl -fsSL https://get.incentru.com | sh
   ```

2. Start the demo and leave it running. It prints what each system receives.

   ```sh
   incentru demo
   ```

   You can also run `incentru` and choose **Start the demo** in the Client's Setup screen.

3. In another terminal, connect your AI tool once, with its id from the
   [table below](#works-with-the-ai-tool-you-already-use):

   ```sh
   incentru setup cursor --write
   ```

4. Ask your AI tool:

   > Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same
   > department and show me the plan. Once I approve, set the managers and add a note to each
   > ticket saying who now owns it.

   Or ask about the website and the shop: "When does Example Org's certificate run out?", "Which
   comments on Example Org's website look like spam?" or "How did the shop do this month compared
   with last month?"

The model finds the two people, plans their managers and waits for your yes, all without knowing
who they are. Its answers link to the Client, where the session reads as a chat with the real
names, and where you approve each change before it runs. Stop the demo with Ctrl-C, and remove its
connections with `incentru demo --remove`. The WordPress and shop parts need their integrations;
if they are not installed, the demo downloads them from the marketplace first (only the
integrations, none of the demo's data).

## Servers and Cloud

To run routines day and night, or to share one incentru with a team, install it on a server with
`sudo incentru server install`, then connect the app on your computer with
`sudo incentru server pair`. Or join InCentru Cloud. See [Servers and Cloud](docs/servers.md).

## What the AI sees, and what you see

<p align="center">
  <picture>
    <source srcset="docs/images/lens-directory.svg" type="image/svg+xml">
    <img src="docs/images/lens-directory.png" width="880" alt="The same Monday morning. The lens rests on the staff directory: outside it, people listed as [name 1], [name 2] and so on, with [email 1], [email 2]; inside it, Priya Nair, Jonas Berg and Omar Haddad with their email addresses.">
  </picture>
</p>

incentru runs the connection to each system itself, so it knows which fields hold a name, an email
or a message. Those become placeholders before anything leaves your computer, and turn back into
the real values only on the way to the system they came from. The same person keeps the same
placeholder in every system, so the AI can still count, compare and match records.

Placeholders hide values, not everything. The AI still gets field names, counts and plain fields
such as `status` and `department`, because it needs them to do the work. Free text, such as a
ticket's message, is held back as `[text 1]` unless you choose otherwise. Anything you type into
the chat yourself goes to the AI as you typed it. [Masking](docs/masking.md) explains each setting,
and the [security model](docs/security-model.md) lists what the model can still learn.

## Nothing changes until you say yes

<p align="center">
  <picture>
    <source srcset="docs/images/lens-approve.svg" type="image/svg+xml">
    <img src="docs/images/lens-approve.png" width="880" alt="The lens rests on two changes the AI asked for. Outside it the AI's view reads &quot;2 changes waiting for approval&quot;, &quot;Unlock [name 1] in the directory&quot; and &quot;The AI can't approve these itself.&quot; Inside it, the Client reads &quot;2 changes wait for you&quot;, &quot;Unlock Priya Nair in the directory&quot;, &quot;Reply on ticket 6 in the helpdesk&quot;, with the buttons Look closer and Approve.">
  </picture>
</p>

Every change the AI asks for waits in the Client, written out with the real names, whatever the AI
tool is set to. The AI can't approve it for you. This starts on; you can switch it off in the
Client, under Settings, Your own locks. See [Approving changes](docs/ai-tools.md#approving-changes)
and [Locks](docs/locks.md).

## Works with the AI tool you already use

incentru is a standard MCP server, so it works with any MCP client and any model. `incentru setup
<id>` prints the settings for a tool, and `--write` adds them to the tool's config.

| Tool | Setup |
|---|---|
| Claude Code | `incentru setup claude-code` |
| Claude Desktop | `incentru setup claude-desktop` |
| Cursor | `incentru setup cursor` |
| VS Code | `incentru setup vscode` |
| Codex CLI | `incentru setup codex` |
| Gemini CLI | `incentru setup gemini` |
| LM Studio, for local models | `incentru setup lm-studio` |
| Any other MCP client | `incentru setup generic` |

`incentru instructions` prints a short guide to put in your tool's rules file, such as `AGENTS.md`.
See [AI tools](docs/ai-tools.md).

## Connects to what you already run

<p align="center">
  <picture>
    <source srcset="docs/images/integrations.svg" type="image/svg+xml">
    <img src="docs/images/integrations.png" width="880" alt="The marks of some of the systems incentru connects to: Okta, Keycloak, Google Workspace, GitHub, GitLab, Nextcloud, Zendesk, Jira, Confluence, Redmine, Mattermost and PagerDuty.">
  </picture>
</p>

Directories and sign-in: Active Directory and LDAP, Entra ID, Google Workspace, Keycloak, Okta and
SCIM. Helpdesks and work tracking: Zendesk, Freshdesk, Jira, ServiceNow, Redmine and PagerDuty.
Chat: Slack, Microsoft Teams, Mattermost, Discord and Matrix. Plus PostgreSQL, MySQL and SQL Server,
email through SMTP, any HTTP API, and any website from its address alone: whether it is up, its
certificate, domain, DNS records and broken links (see [Website checks](docs/website-checks.md)).
Also [spreadsheets](docs/spreadsheets.md) (CSV and Excel files), [file storage](docs/file-storage.md)
(SFTP, WebDAV such as Nextcloud, S3 and local folders, with backup checks) and
[mailboxes](docs/mailboxes.md) over IMAP, read only unless you allow changes.
`incentru connection add` asks for what a connection needs,
encrypts its secrets on your computer and tests it. See [Connectors](docs/connectors.md), or browse
them all at [marketplace.incentru.com](https://marketplace.incentru.com).

<p align="center">
  <img src="docs/images/client.png" width="880" alt="The InCentru Client's Activity screen, showing an AI session on Example Org's demo helpdesk and directory: the notes the AI added to two tickets, with the real names Omar Haddad, Jonas Berg, Priya Nair and Daniel Mensah next to the placeholders such as [name 4] the AI saw.">
  <br>
  <sub>The InCentru Client on the demo: each call the AI made, with the real values next to the placeholders it saw.</sub>
</p>

## How it works

```mermaid
flowchart LR
    ai["Your AI tool<br/>any model"] <-->|"placeholders such as #91;name 2#93;"| inc["incentru<br/>on your machine"]
    inc <-->|"the real values"| sys[("Your systems")]
    inc -->|"the real values, for you"| client["InCentru Client<br/>in your browser"]
```

The AI tool only ever talks to incentru. incentru signs in to your systems, reads and changes
records for the AI, and puts a placeholder in place of each person's details before anything goes
to the AI. When the AI sends a placeholder back, incentru fills in the real value again, and only on
the way to the system it came from. Sign-ins are encrypted on your computer and the AI never gets
them, and every request, change and refusal goes into a record that shows if anyone edits it
(`incentru activity check`).

## More

- **Guides.** Step-by-step guides for everyday tasks, with no terminal: manage WordPress users,
  unlock a Google Workspace account, answer helpdesk tickets without sharing customer names, and
  choose what your AI may see. See [Guides](docs/guides/README.md).
- **Install.** A one-line script, Homebrew (`brew install incentru/tap/incentru`), deb and rpm
  packages, a Windows setup, a macOS disk image, the container image `ghcr.io/incentru/incentru`, or `go install`.
  One program, no account. See [Install](docs/install.md), which also shows how to verify a release.
- **Write your own integration.** Describe an API in one file, or write it in any language that
  compiles to WebAssembly, starting from the
  [connector template](https://github.com/InCentru/connector-template). See
  [Write a connector](docs/write-a-connector.md), [the declarative language](docs/connector-language.md),
  [WebAssembly connectors](docs/wasm-connectors.md) and [Integrations](docs/integrations.md).
- **Setting up.** [Connections](docs/connections.md), [AI tools](docs/ai-tools.md),
  [the InCentru Client](docs/client.md), [Locks and local policy](docs/locks.md),
  [Secrets and org keys](docs/secrets.md) and the [command reference](docs/commands.md).
- **Security.** What stays on your computer, what is signed and what incentru doesn't protect
  against: the [security model](docs/security-model.md). Report problems privately, as described
  in [SECURITY.md](SECURITY.md).
- **InCentru Cloud** is coming for teams: one place to run many machines with incentru, with
  workflows, approvals and a shared record. incentru works fully on its own and never needs it.
  Read [InCentru Cloud](docs/cloud.md), or join the waitlist at
  [incentru.com/waitlist](https://incentru.com/waitlist).
- **Contributing.** Issues and pull requests are welcome: [CONTRIBUTING.md](CONTRIBUTING.md). You
  sign the [Contributor License Agreement](CLA.md) once, with a comment on your first pull request.
- **Licence.** The code is licensed under [Apache-2.0](LICENSE). "InCentru" and the InCentru logo
  are trademarks and are not covered by that licence; see [TRADEMARK.md](TRADEMARK.md).
