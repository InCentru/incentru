<p align="center">
  <img src="docs/images/logo.svg" width="96" alt="">
</p>

<h1 align="center">InCentru</h1>

<p align="center">
  <strong>One app for every system you look after.</strong><br>
  Ask your AI tool, or do it yourself with the tools in the app.<br>
  Nothing changes until you say yes. Open source under Apache 2.0.
</p>

<p align="center">
  <a href="#get-the-app">Get the app</a> ·
  <a href="https://incentru.com">Website</a> ·
  <a href="https://marketplace.incentru.com">Integrations</a> ·
  <a href="https://incentru.com/docs/cli/">Docs</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<p align="center">
  <picture>
    <source srcset="docs/images/story-ask.svg" type="image/svg+xml">
    <img src="docs/images/story-ask.png" width="880" alt="Someone asks their AI tool to help a person who can't sign in. The AI reads the ticket, sees the person only as [name 1], and prepares three changes. They wait in incentru, which shows the real name, Priya Nair, and an Approve button. After the OK, the staff directory, the helpdesk and the device list are each updated.">
  </picture>
  <br>
  <sub>The glass is incentru, on your computer: the only place the real names appear.</sub>
</p>

Ask the AI tool you already use. It looks things up and prepares the changes, and wherever a person
should be it gets `[name 1]`. Each change waits in incentru, with the real names, until you say yes.

## Get the app

Download it, open it and answer three questions. It needs no account, and your sign-ins and your data
stay on your computer.

- **Windows**: [installer](https://github.com/InCentru/incentru/releases/latest/download/incentru_setup_windows_amd64.exe). Run it.
- **macOS**: [disk image](https://github.com/InCentru/incentru/releases/latest/download/incentru_macos.dmg). Drag InCentru to Applications.
- **Linux**: [AppImage](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.AppImage). Allow it to run as a program in its
  properties, then open it. That installs InCentru: you find it among your apps, and you can delete the
  file you downloaded. Or install the [.deb](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.deb) or
  [.rpm](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.rpm).

What incentru connects to, and what it keeps: [Privacy](docs/privacy.md). Which files are signed, and by
whom: [Code signing policy](docs/code-signing.md).

Not ready to connect your own systems? Choose **Look around first**. Example Org has a
staff directory, a helpdesk, laptops and licences, a chat, shared files, a website and an online shop,
all invented and all on your computer.

## Seven tools, and none of them needs an AI

<p align="center">
  <picture>
    <source srcset="docs/images/story-tools.svg" type="image/svg+xml">
    <img src="docs/images/story-tools.png" width="880" alt="The incentru app in the middle, with seven tools folded out around it: Find, Tasks, Routines, Reports, Check-up, Copy safely and Access. A glass lens opens them one after another and shows each one at work.">
  </picture>
</p>

| Tool | What it does |
|---|---|
| [**Find**](docs/find.md) | Type a name and see that person in every system. |
| [**Tasks**](docs/tasks.md) | Someone leaves, an order needs a refund: one form and one OK. What can be undone, you can undo for 30 days. |
| [**Routines**](docs/routines.md) | Get a message when the website goes down, and another when it is back. |
| [**Reports**](docs/reports.md) | One page from all your systems, by email on the 1st of every month. |
| [**Check-up**](docs/check-up.md) | Type a website's address and get a list of what to fix, in plain words. |
| [**Copy safely**](docs/share-without-names.md#copy-safely-text-for-any-chat) | Swap the names out of a text before you paste it into a chat or a forum. |
| [**Access**](docs/access.md) | See who can get into what, and who left but still can. |

**Replace a script without a leap of faith.** Give your AI tool the script and it writes a task from it. Then try the
two side by side: give incentru the file the script wrote, or press **Before**, run the script as always and press
**After**. You see what is the same, what differs and what the differences have in common. incentru only reads for
this. When the two agree several times in a row, let the task take over.
[Try it beside the script](docs/tasks.md#try-it-beside-the-script).

**Make your own task.** Choose its steps from what your systems can do, or say in words what it should do and let your AI
tool write it. A task can also compare two lists, such as the staff in a spreadsheet and the accounts in a directory. It
says who is only in one of them and whose details differ, and it can stop before it changes too much.
See [Making your own](docs/tasks.md#making-your-own) and [Compare two lists](docs/tasks.md#compare-two-lists).

## With or without an AI

<p align="center">
  <picture>
    <source srcset="docs/images/story-both.svg" type="image/svg+xml">
    <img src="docs/images/story-both.png" width="880" alt="The same job started in two ways: asked of an AI tool, and filled in on a form. Both end in the same card in incentru: Mei Chen is leaving on Friday, and eight changes wait for your OK.">
  </picture>
</p>

## What it looks like

These are pictures of the real app, on Example Org.

<p align="center">
  <img src="docs/images/app-find-or-do.png" width="880" alt="Find or do, open over Tasks in the incentru app: the name Priya is typed, and Priya Nair is found with the systems that have an account for them.">
</p>

<p align="center">
  <img src="docs/images/app-copy-safely.png" width="49%" alt="Copy safely: a message about Mei Chen, and the copy made from it, with [name 1], [email 1] and [phone 1] in place of the real details.">
  <img src="docs/images/app-check-up.png" width="49%" alt="A website's check-up: one thing to fix now, the certificate that runs out soon, and four worth doing.">
</p>

## Things to try on Example Org

None of these needs an AI tool:

1. **Find** a person. Press Ctrl K anywhere and type "Priya Nair". Enter opens their accounts in each system beside
   the page you are on.
2. **Do a job.** On her page choose **Unlock an account**. The last step lists what will change and
   waits for your OK.
3. **Somebody leaves.** In Tasks, under **When you run them**, open **Someone is leaving**, choose Mei Chen, and Hana
   Sato to take over. One run turns off the accounts, hands over the tickets and takes back the laptop. Some of it can be
   undone from Activity for 30 days.
4. **Do anything else a system can do.** Press Ctrl K and type "broken links" or "refund". To look for several people,
   paste their names, one on each line.
5. **Switch on a routine**, such as a monthly report, from Tasks, **By themselves**.
6. **Save a copy without names** of her page, to send to someone.

<p align="center">
  <img src="docs/images/app-task-preview.png" width="880" alt="Unlock an account, at its check step: Unlock Priya Nair's account in staff-directory, from locked to unlocked, with the button Make the change.">
</p>

Stop the demo from **Systems**, **Stop Example Org**.

## On a server

To run routines day and night, or to share one incentru with a team, install it on a server:

```sh
curl -fsSL https://get.incentru.com | sudo sh
sudo incentru server install
```

The script checks the download against the signed release before it installs it. Then connect the
app on your computer: **Settings**, **Run on a server**, **Connect to a server** (it finds servers on your network).
Or join InCentru Cloud with one line. See [Servers](docs/servers.md), [Install](docs/install.md)
and [InCentru Cloud](docs/cloud.md).

## With an AI tool

Optional. incentru is a standard MCP server, so it works with any AI tool that speaks MCP and any
model, hosted or local. The app sets it up: answer "yes" to the AI-tool question on the first run,
or open **Settings**, **Your AI tools**. It adds incentru to the tool's settings for you.

From a terminal, `incentru setup <id> --write` does the same, with the id from the
[table below](#works-with-the-ai-tool-you-already-use):

```sh
incentru setup cursor --write
```

Then ask your AI tool:

> Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same
> department and show me the plan. Once I approve, set the managers and add a note to each
> ticket saying who now owns it.

The model finds the people, plans their managers and waits for your yes, all without knowing who
they are. In the app, the session reads as a chat with the real names, and you approve each change
there before it runs. Most IT requests are the same few jobs, and an AI tool could do them, but to
do it, it reads every name, email and message it touches and sends them to whoever runs the model.
incentru does the lookups and the changes itself and gives the AI placeholders instead of people.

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

New installations start with **Hide everything**. Your AI gets field names, counts and
placeholders. In **Privacy** you can show just one field, such as `status` on your helpdesk.
If the AI tries to count tickets by status, incentru can point you to that switch. Free text, such as a
ticket's message, is held back as `[text 1]` unless you choose otherwise. Anything you type into
the chat yourself goes to the AI as you typed it. [Masking](docs/masking.md) explains each setting,
and the [security model](docs/security-model.md) lists what the model can still learn.

## Nothing changes until you say yes

<p align="center">
  <picture>
    <source srcset="docs/images/lens-approve.svg" type="image/svg+xml">
    <img src="docs/images/lens-approve.png" width="880" alt="The lens rests on two changes the AI asked for. Outside it the AI's view reads &quot;2 changes waiting for approval&quot;, &quot;Unlock [name 1] in the directory&quot; and &quot;The AI can't approve these itself.&quot; Inside it, the app reads &quot;2 changes wait for you&quot;, &quot;Unlock Priya Nair in the directory&quot;, &quot;Reply on ticket 6 in the helpdesk&quot;, with the buttons Look closer and Approve.">
  </picture>
</p>

Every change the AI asks for waits in the app, written out with the real names, whatever the AI
tool is set to. The AI can't approve it for you. This starts on; you can switch it off in the
app, under Settings, **Ask me before every change**. See [Approving changes](docs/ai-tools.md#approving-changes)
and [Locks](docs/locks.md).

In **Waiting for you** you see each change with its values now and after, and can look at it as your AI tool sees
it. Requests of the same kind stand together, so you can answer them at once. You can also say no with a reason,
which your AI tool reads.

## Works with the AI tool you already use

Any MCP client works, with any model. `incentru setup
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
Chat: Slack, Microsoft Teams, Mattermost, Discord and Matrix. Websites and shops: WordPress and
WooCommerce. Plus PostgreSQL, MySQL and SQL Server,
email through SMTP, any HTTP API, and any website from its address alone: whether it is up, its
certificate, domain, DNS records and broken links (see [Website checks](docs/website-checks.md)), or
everything to fix on one page (see [Check-up](docs/check-up.md)).
Also [spreadsheets](docs/spreadsheets.md) (CSV and Excel files), [file storage](docs/file-storage.md)
(SFTP, WebDAV such as Nextcloud, S3 and local folders, with backup checks) and
[mailboxes](docs/mailboxes.md) over IMAP, read only unless you allow changes.
`incentru connection add` asks for what a connection needs,
encrypts its secrets on your computer and tests it. See [Connectors](docs/connectors.md), or browse
them all at [marketplace.incentru.com](https://marketplace.incentru.com).

<p align="center">
  <img src="docs/images/client.png" width="880" alt="The incentru app's Activity screen, showing an AI session on Example Org's demo helpdesk and directory: the plan the AI made, the managers it set for Jonas Berg and Daniel Mensah, and the note it added to each one's ticket, all with the real names.">
  <br>
  <sub>The incentru app on the demo: each change the AI made, with the real names. The AI saw placeholders in their place.</sub>
</p>

## How it works

```mermaid
flowchart LR
    ai["Your AI tool<br/>any model"] <-->|"placeholders such as #91;name 2#93;"| inc["incentru<br/>on your machine"]
    inc <-->|"the real values"| sys[("Your systems")]
    inc -->|"the real values, for you"| client["The incentru app<br/>on your computer"]
```

The AI tool only ever talks to incentru. incentru signs in to your systems, reads and changes
records for the AI, and puts a placeholder in place of each person's details before anything goes
to the AI. When the AI sends a placeholder back, incentru fills in the real value again, and only on
the way to the system it came from. Sign-ins are encrypted on your computer and the AI never gets
them, and every request, change and refusal goes into a record that shows if anyone edits it
(`incentru activity check`).

## More

- **Using the app.** [The app](docs/client.md), [Find people and things](docs/find.md),
  [Tasks](docs/tasks.md), [Routines](docs/routines.md), [Share without names](docs/share-without-names.md)
  and [Guides](docs/guides/README.md): step by step, for [a WordPress site](docs/guides/wordpress-site.md),
  [a small shop](docs/guides/woocommerce-shop.md), [an office](docs/guides/office.md) or
  [a helpdesk](docs/guides/helpdesk.md).
- **AI tools.** [AI tools](docs/ai-tools.md), [Masking](docs/masking.md) and
  [Locks and local policy](docs/locks.md).
- **Servers and Cloud.** [Servers](docs/servers.md), [on a NAS](docs/home-server.md), [Secrets and org keys](docs/secrets.md) and the
  [command reference](docs/commands.md).
- **Install.** The app above, a one-line script, Homebrew (`brew install incentru/tap/incentru`),
  deb and rpm packages, the container image `ghcr.io/incentru/incentru`, or `go install`. One
  program, no account. See [Install](docs/install.md), which also shows how to verify a release.
- **Write your own integration.** Describe an API in one file, or write it in any language that
  compiles to WebAssembly, starting from the
  [connector template](https://github.com/InCentru/connector-template). See
  [Write a connector](docs/write-a-connector.md), [the declarative language](docs/connector-language.md),
  [WebAssembly connectors](docs/wasm-connectors.md) and [Integrations](docs/integrations.md).
- **All the docs** are listed in [docs/README.md](docs/README.md). They describe the code on this
  branch; the ones for the version you download are at [incentru.com/docs](https://incentru.com/docs).
- **Security.** What stays on your computer, what is signed and what incentru doesn't protect
  against: the [security model](docs/security-model.md). Report problems privately, as described
  in [SECURITY.md](SECURITY.md). See also [Privacy](docs/privacy.md) and the
  [Code signing policy](docs/code-signing.md).
- **InCentru Cloud** is coming for teams: one place to run many machines with incentru, with
  workflows, approvals and a shared record. incentru works fully on its own and never needs it.
  Read [InCentru Cloud](docs/cloud.md), or join the waitlist at
  [incentru.com/waitlist](https://incentru.com/waitlist).
- **Contributing.** Issues and pull requests are welcome: [CONTRIBUTING.md](CONTRIBUTING.md). You
  sign the [Contributor License Agreement](CLA.md) once, with a comment on your first pull request.
- **Licence.** The code is licensed under [Apache-2.0](LICENSE). "InCentru" and the InCentru logo
  are trademarks and are not covered by that licence; see [TRADEMARK.md](TRADEMARK.md).
