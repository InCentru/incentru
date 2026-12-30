# incentru docs

incentru is an app for looking after your systems: find anyone across them, do everyday jobs from
a form, and get told when something needs you. AI tools are optional. These pages are grouped by
what you want to do.

They describe the code on this branch. For the version you download, read them at
[incentru.com/docs](https://incentru.com/docs).

## Desktop app

Install the app, open it and answer three questions.

- [Install](install.md#the-app): download the app for Windows, macOS or Linux.
- [The app](client.md): Tasks, Waiting for you, Activity, Systems, Find or do and Settings, and the first run.
- [Connections](connections.md): add a system and keep its sign-in on your computer.
- [Guides](guides/README.md): step by step, from installing to the first useful result, for
  [a WordPress site](guides/wordpress-site.md), [a small shop](guides/woocommerce-shop.md),
  [an office on Google Workspace or Microsoft 365](guides/office.md) and [a helpdesk](guides/helpdesk.md).
- [Translate the app](translate.md): add or correct a language.

## Using it without AI

Everything here works with no AI tool and no account.

- [Find people and things](find.md): search every system at once.
- [Who has access](access.md): everyone's accounts side by side, who left, and access reviews.
- [Check-up](check-up.md): type a website's address and see what to fix.
- [Clients](clients.md): many websites and systems, kept and reported by client.
- [Tasks](tasks.md): everyday jobs that show what will change and wait for your OK.
- [Routines](routines.md): tasks and checks that run by themselves.
- [Share without names](share-without-names.md): a copy of a page or some text, for anyone.
- [Reports](reports.md), [Website checks](website-checks.md), [Spreadsheets](spreadsheets.md),
  [File storage](file-storage.md) and [Mailboxes](mailboxes.md).

## AI tools

Let an AI tool work on your systems while it only sees placeholders.

- [AI tools](ai-tools.md): connect any tool that speaks MCP, and approve its changes.
- [Files you give your AI tool](files.md): let it work with a list without reading all of it.
- [Masking](masking.md): what becomes a placeholder, and how to change it.
- [Locks and local policy](locks.md): what an AI tool may never do.
- [How much AI usage incentru adds or saves](ai-usage.md): measured on five jobs.
- [Replace a script](guides/replace-a-script.md): turn an old script into a task you can check, undo and schedule.
- [Choose what your AI sees](guides/choose-what-your-ai-sees.md): a guide with no terminal.

## Servers and Cloud

For routines that run day and night, and for teams.

- [Run incentru on a NAS or a small server](home-server.md): in a container, with the pairing code in its log.
- [Servers](servers.md): install incentru on a server and connect the app to it.
- [Run your own relay](relay.md): let apps reach a server from other networks.
- [InCentru Cloud](cloud.md): one place for many machines.
- [Install with a terminal](install.md#with-a-terminal) and the [command reference](commands.md).
- [Rules about who may do what](rules.md): which person may use which system, and with whose OK.
- [When an organisation collects AI session records](oversight.md): what is sent, who can look, and what you see of it.
- [Secrets and org keys](secrets.md) and [Sending records to a SIEM](siem.md).

## Integrations and connectors

- [Integrations](integrations.md) and [Integration releases](integration-releases.md).
- [Connectors](connectors.md), [Write a connector](write-a-connector.md),
  [The connector language](connector-language.md), [The connector contract](connector-contract.md)
  and [WebAssembly connectors](wasm-connectors.md).
- [Logos](logos.md).

## Security

- [The security model](security-model.md): what stays on your computer and what the model can
  still learn.
- [Privacy](privacy.md): what incentru connects to, by itself and when you ask, and what it keeps.
- [Code signing policy](code-signing.md): which files are signed, by whom, and who approves it.
