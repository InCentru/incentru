<p align="center">
  <img src="docs/images/logo.svg" width="96" alt="">
</p>

<h1 align="center">InCentru</h1>

<p align="center">
  <strong>Give your AI the work, not your data.</strong><br>
  An AI tool doesn't need real names and emails to fix an account or sort out a ticket.<br>
  <b>incentru</b>, InCentru's open-source tool, gives it placeholders instead and keeps the real values on your machine.
</p>

<p align="center">
  <a href="https://github.com/InCentru/incentru/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/InCentru/incentru?style=flat-square&color=18181b&label=release"></a>
  <a href="LICENSE"><img alt="Licence: Apache-2.0" src="https://img.shields.io/badge/licence-Apache--2.0-18181b?style=flat-square"></a>
  <a href="https://github.com/InCentru/incentru/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/InCentru/incentru/actions/workflows/ci.yml/badge.svg"></a>
</p>

<p align="center">
  <a href="https://incentru.com">Website</a> ·
  <a href="https://incentru.com/docs/cli/">Docs</a> ·
  <a href="#try-it-in-two-minutes">Try it</a> ·
  <a href="docs/install.md">Install</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<p align="center">
  <img src="docs/images/demo.gif" width="840" alt="A recorded session on Example Org's demo helpdesk and directory. Above, in the AI tool: the request &quot;Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same department and show me the plan. Once I approve, set the managers and add a note to each ticket saying who now owns it.&quot;, then the model's calls, where every person is a placeholder such as [name 2] or [email 4], its plan, the reply &quot;Yes, go ahead.&quot; and the four changes. Below, the InCentru Client shows the same session as a chat, each call in plain words with the real values, each next to the placeholder the model saw: the tickets and people it read, the plan naming Jonas Berg, Daniel Mensah, Omar Haddad and Priya Nair, and the notes the helpdesk received, such as &quot;Priya Nair now owns this ticket as Daniel Mensah's manager.&quot;">
</p>

Most IT requests are the same few jobs: a new starter needs accounts, someone can't sign in, a
ticket needs an owner, an account has to be closed. An AI tool could do much of that work, but to
do it, it reads every name, email and note it touches and sends them to whoever runs the model.

incentru sits between your AI tool and your systems, on your own machine. It does the lookups and
the changes itself and gives the AI placeholders such as `[name 2]` instead of people's details.
The AI can still find, compare and plan. In the InCentru Client on your machine, each AI session
reads like a chat, with the real values filled in. Nothing changes until you approve it there, in
the chat, whatever the AI tool is set to. You can switch that off.

It works with any AI tool that speaks MCP and with any model, hosted or local. It's a single
program, free and open source, and it needs no account.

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
the way to the system it came from.

## Try it in two minutes

Example Org is a made-up company with a directory and a helpdesk that incentru runs on your
machine, so you can try everything without touching your own systems.

1. Install incentru. The script checks the download against the signed release before it installs
   it. Other ways to install, and how to verify a release yourself, are in [Install](docs/install.md).

   ```sh
   curl -fsSL https://get.incentru.com | sh
   ```

2. Start the demo and leave it running. It prints what each system receives.

   ```sh
   incentru demo
   ```

   You can also run `incentru` and choose **Start the demo** in the Client's Setup screen.

3. In another terminal, connect your AI tool once:

   ```sh
   incentru setup cursor --write
   ```

   The same works with `vscode`, `codex`, `gemini`, `claude-code`, `claude-desktop` and
   `lm-studio` (for local models). `incentru setup` lists them, and `incentru setup generic` prints
   the settings for any other MCP client.

4. Ask your AI tool what the recording shows:

   > Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same
   > department and show me the plan. Once I approve, set the managers and add a note to each
   > ticket saying who now owns it.

The model finds the two people, plans their managers and waits for your yes, all without knowing
who they are. Its answers link to the Client, where the session reads as a chat with the real
names, and where you approve each change before it runs. The demo shows what the directory and the
helpdesk received. Stop the demo with Ctrl-C, and remove its
connections with `incentru demo --remove`.

## Why incentru

Many tools try to catch personal details on their way to an AI. incentru fetches the data itself,
so it knows what every value is before anything leaves your machine.

- **It knows what every value is.** incentru runs the search or the request itself, so it knows
  which field holds a name, an email, a note or a password. It never has to guess from the words.
- **The AI only gets placeholders.** Names, emails and ids become placeholders like `[name 1]`.
  The same person keeps the same placeholder in every system, so the AI can still count, compare
  and match records across them.
- **Changes reach the right place.** When the AI passes a placeholder back, incentru fills in the
  real value, and only for the system it came from, unless you allow a flow between two systems.
  A name read from the directory can't end up in a chat message behind your back.
- **You decide what changes.** Tools that only read are marked as reads. Every action that changes
  something is marked as a change, so AI tools that respect that ask you first; a tool set to run tools
  on its own doesn't. So incentru also holds each change until you approve it in the Client, whatever
  the AI tool is set to: the `approve_changes` lock, on until you turn it off.
  `dry_run` checks a change without sending it, and [locks](docs/locks.md) switch changes off for one
  connection or all of them.
- **Passwords stay with incentru.** Sign-ins are encrypted on your machine and opened only when a
  request goes out. The AI never gets them, not even as a placeholder.
- **You can check what it did.** Every request, change and refusal goes into a record on your
  machine that shows if anyone edits it (`incentru activity check`).

### What the AI still sees

Placeholders hide values, not everything. By default the AI gets field names, counts and plain
fields such as `status` and `department`, because it needs them to do the work. Free text, such as
a ticket's description, is held back as `[text 1]`. You can choose to send a short summary written
by a model on your own machine instead, or to send help articles with only the names hidden, so
the AI can match a ticket to the documented fix. Anything you paste into the chat yourself goes to
the AI as you typed it.

[Masking](docs/masking.md) explains each setting, and the [security model](docs/security-model.md)
lists what the model can still learn and what incentru doesn't protect against.

### Other tools cover part of it

- **Text detectors** read what goes to the AI and hide whatever looks like a name or an email.
  They work from the words alone, so they can miss a name that doesn't look like one, or hide
  something the AI needed.
- **Secret managers for MCP** keep the passwords your MCP servers use out of config files. The
  records themselves still reach the AI as they are.
- **Gateways in front of MCP servers** add allow lists, rules and logs. They see what the servers
  send back, not what each value means, so hiding people's details is up to the rules you write.

incentru looks after what goes through its connections. A text detector is still useful for what
you type into the chat yourself, and the two work well together.

## Connect your own systems

`incentru connection add` asks for what a connector needs, encrypts the secrets and tests the
connection. See [Connections](docs/connections.md) for the details and the files incentru keeps.

- **Directories:** LDAP, and Active Directory with its account and group operations.
- **Databases:** PostgreSQL, MySQL and SQL Server.
- **HTTP APIs:** any REST API, described so the model knows its endpoints.
- **Email:** sending through SMTP.
- **Services with a ready description:** BambooHR, Confluence, Discord, Entra ID, Freshdesk, Gitea,
  GitHub, GitLab, Google Workspace, Grafana, Jira, Keycloak, Matrix, Mattermost, Microsoft Teams,
  Nextcloud, ntfy, Okta, PagerDuty, Redmine, SCIM, ServiceNow, Slack, Snipe-IT and Zendesk.

Each connector is a module that describes itself: its form, its actions' input and output, and what
its fields hold. [Connectors](docs/connectors.md) lists them, and
[Write a connector](docs/write-a-connector.md) shows how to add one with no Go code.

## Works with any AI tool

incentru is a standard MCP server, so it works with Cursor, VS Code, Codex, Gemini CLI, Claude
Code, Claude Desktop, LM Studio and any other MCP client, with a hosted model or one you run
yourself. `incentru instructions` prints a short guide to put in your tool's rules file, such as
`AGENTS.md`. See [AI tools](docs/ai-tools.md).

## Documentation

- **Setting up:** [Install](docs/install.md), [Connections](docs/connections.md),
  [AI tools](docs/ai-tools.md) and the [command reference](docs/commands.md).
- **Connectors:** [the bundled connectors](docs/connectors.md), [Write a connector](docs/write-a-connector.md),
  [the declarative language](docs/connector-language.md), [the connector contract](docs/connector-contract.md)
  [integration releases](docs/integration-releases.md) and the
  [marketplace](https://marketplace.incentru.com).
- **What the AI gets:** [Masking](docs/masking.md), including free text and where a placeholder
  may be filled in; [the InCentru Client](docs/client.md) and the sessions it shows; the
  [security model](docs/security-model.md).
- **Keeping control:** [Locks and local policy](docs/locks.md), and
  [Secrets and org keys](docs/secrets.md) with recovery kits.

## InCentru Cloud

InCentru Cloud is coming for teams: one place to run many machines with incentru, with workflows,
approvals and a shared record. incentru works fully on its own and never needs it. Read
[InCentru Cloud](docs/cloud.md), or join the waitlist at
[incentru.com/waitlist](https://incentru.com/waitlist).

## Contributing

Contributions are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) says what we accept and how to send
it. Before we can merge your first pull request, you sign the
[Contributor License Agreement](CLA.md) by adding a comment to it. Please report security problems
privately, as described in [SECURITY.md](SECURITY.md).

## Licence and trademark

The code is licensed under [Apache-2.0](LICENSE). "InCentru" and the InCentru logo are trademarks
and are not covered by that licence; see [TRADEMARK.md](TRADEMARK.md).
