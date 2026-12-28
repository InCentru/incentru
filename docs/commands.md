# Commands

Every incentru command, with what it does and where to read more. Run on its own, `incentru` opens
the incentru app in the browser, and starts it in the background when it is not running.
`incentru <command> -h` lists a command's options.

| Command | What it does |
|---|---|
| `demo` | Start Example Org's sample directory, helpdesk, equipment list, chat, shared files, website and online shop on this machine and add them as connections. The helpdesk, equipment list, chat and shared files are at `http://127.0.0.1:10080`; `--api-address` changes it. The website is at `https://127.0.0.1:10443`; `--site-address` changes it. `--size busy` fills the systems with hundreds of people, tickets and orders. See [Try it in two minutes](../README.md#get-the-app). |
| `up` | Enrol if needed, then run. Not enrolled and with no setup key, it runs on its own, without InCentru Cloud. |
| `connection list\|add\|set\|show\|remove\|test` | Keep connections on this node itself. `add` and `set` take `--client <name>`, the [client](clients.md) a system is under (added when there is none; `""` takes it out), and `list --client <name>` shows only that client's. `add` and `set` take `--outside-content[=true\|false\|default]`, whether the connection holds text that people outside an AI session write; `show` prints `outside_content` and `outside_content_default`. See [Connections](connections.md#on-its-own-without-incentru-cloud) and [Outside content](connections.md#outside-content). |
| `connection add-many <file\|-> [--client <name>] [--sheet <sheet>] [--yes]` | Add a website for each row of a list or a spreadsheet with the columns Address, Name, Client and Email, of which only Address is needed. It shows the rows and asks first; `-` reads standard input and needs `--yes`. See [Add many websites at once](clients.md#add-many-websites-at-once). |
| `clients list\|add\|set\|report\|remove` | Keep systems by the client you look after them for. `add <name>` and `set <name>` take `--email` and `--system` (both repeatable), and `set` also `--name`, `--no-email` and `--remove-system`; `report <name> [--pdf <file>]` shows last month's report of the client's systems and sends it to nobody; `remove <name>` keeps its systems. See [Clients](clients.md). |
| `connection email <address> [--read] [--tell] [--yes]` | Send email from an address, and with `--read` read it, from its password alone. See [Set up email from your address](mailboxes.md#set-up-email-from-your-address). |
| `connection catalogue <name> [--json] [--refresh]` | List every field a connection can return, with what it holds, what decided it and why. `--refresh` reads the system's schema first. See [Connections](connections.md#field-catalogue). |
| `connector check [--strict] [<dir>...]` | Check connector modules against the connector contract; with no directory, every bundled connector. Runs the module's test fixtures against a local server; a WebAssembly module's code runs in the sandbox. Exits 1 when a module has an error, and with `--strict` also when it has a warning. See [Write a connector](write-a-connector.md) and [WebAssembly connectors](wasm-connectors.md#check-and-fixtures). |
| `connector test [--live] [--env-file <file>] [--require-coverage] [--json] <dir>` | Check a module and run its tests: the fixtures in `tests/*.json` (calls and index entries) against a local server, and with `--live` the scenarios in `tests/live/*.json` against the system the environment file names. Lists the actions no test calls; `--require-coverage` fails on them. Exits 1 when a test fails. See [Test it](write-a-connector.md#8-test-it). |
| `connector list` | List the connectors, with their kind, category, version and capabilities: those bundled with incentru, and the installed integrations, marked not verified. See [Connectors](connectors.md). |
| `integrations search\|install\|update\|list\|remove` | Search the marketplace, install a signed integration (`<key>[@<version>]`, a downloaded `<file>.tar.gz`, or `--dev <dir>` for a module you are writing), see the updates on offer and install them (`update <key>`, `--all`), list what is installed and remove one. incentru checks a marketplace integration's signature and files when it installs it and every time it loads it; one from a folder is not verified. `INCENTRU_INTEGRATIONS_URL` points at a mirror of the index. See [Integrations](integrations.md). |
| `connector schema` | Print the JSON Schema of `connector.json`, for editors. See [The declarative language](connector-language.md#editor-support). |
| `checkup <address or system>` | Check a website, or one of your systems, and say what to fix now, what is worth doing and what is fine. An address needs no setup. `--pdf <file>` also saves it, and `--json` prints JSON. See [Check-up](check-up.md). |
| `client` | Open the incentru app, a local dashboard on 127.0.0.1. See [The incentru app](client.md). |
| `client --stop` | Stop the running app. |
| `app [--no-open] [--page <page>]` | Open incentru the way the desktop icon does. Where the incentru app is installed beside `incentru`, it opens the app's window; otherwise it starts the app, in the background at every sign-in unless turned off in Settings, and opens it in the browser. `--no-open` only starts it; `--page` opens a page, such as `settings/update` or `approvals/<id>`. See [The incentru app](client.md#its-own-window). |
| `pause` | Pause AI access: AI tools can call no action and get a message that InCentru is paused. See [Pause AI access](client.md#pause-ai-access). |
| `resume` | End the pause. |
| `mcp` | Serve this node's connections to AI tools over MCP, on stdin and stdout. `--tools all` lists a tool for each action and `--tools short` a few general ones; `auto`, the default, gives the short list when there are more than 30 actions. `--rows` is how many items of a list are sent at first. See [AI tools](ai-tools.md). |
| `setup [tool]` | List AI tools, or print (`--write`: add) the MCP configuration for one. See [AI tools](ai-tools.md). |
| `instructions` | Print a short guide for an AI tool's rules file (`--write`: put it in the file). See [AI tools](ai-tools.md). |
| `settings [masking\|history\|reveal\|workflows]` | Show or change this node's own settings, such as masking, how long reveals are kept and the organisation's workflows. See [Connections](connections.md#on-its-own-without-incentru-cloud), [The incentru app](client.md) and [AI tools](ai-tools.md#the-organisations-workflows). |
| `data [show]` | Show what incentru keeps on this computer, how much room each part takes and how long it stays. See [Your data](client.md#your-data). |
| `data export <file>` | Save the connections with their passwords, your settings, own locks, tasks and routines to a file encrypted with a passphrase (asked twice, or `--passphrase-file`). |
| `data import <file>` | Bring a setup file in: systems, tasks and routines already here stay as they are, settings come only to a computer with no systems yet. `--preview` only shows what would change. Routines come in turned off; `--routines-on` turns on those that were on. |
| `data delete --yes` | Delete everything incentru keeps on this computer, the activity record included. Refused while the computer is in an organisation. |
| `access [--filter <filter>] [--system <system>] [--main <system>] [--all] [--json]` | Show who has access to what: every person's accounts, with "not known" for what a system does not say. The filters are `left`, `admins`, `no_two_step`, `unused`, `off_elsewhere` and `not_in_main`. `--main` makes a system the main list of people. Names are shown on a terminal only, and replaced anywhere else. See [Who has access](access.md). |
| `index status [--json]` | Show where the list of people and other things kept from each system stands: up to date, refreshing, off, or the reason it could not refresh, with counts and the last refresh, whether a list stopped at your limit or the system gave only a part of it, and when each list that is read less often was last read. See [Find people and things](find.md). |
| `index refresh [<system>]` | Refresh the list now, for every system or the one named. When the app or `incentru up` is refreshing already, it says so and leaves it to them. |
| `index off\|on <system>` | Keep a system out of the list, and forget what was kept from it, or put it back. |
| `routines list\|show\|ready\|on\|off\|run\|runs\|approve\|decline\|check` | Routines: checks on a schedule, and "when this happens, do that". `list` your routines with when they run and their last run, `ready` the ready-made ones, `on <routine>` turns one on (a ready-made one by its key, such as `on morning_check`, with `--input key=value` for what it asks), `off`, `run <routine>` runs one now, `runs [<routine>]` lists recent runs, `approve <run>` and `decline <run>` decide a change a run waits for, and `check <file>` checks a routine written as a file. `run` and `approve` wait until the change is made, and exit with 1 when it failed. `--json` prints JSON. Routines run while the app or `incentru up` runs. See [Routines](routines.md). |
| `reach list\|add\|remove\|test\|quiet\|summary` | How you hear from incentru. `add email --through <connection> --to <address>`, `add chat --through <connection> --channel <channel>` and `add phone` add a way, for what can't wait (`--urgent`), for the rest (`--rest`) or for both; `remove <id>` takes one away, `test [<id>]` sends a test, `quiet 22:00-07:00` or `quiet off` sets quiet hours and `summary 08:30` the time of the morning summary. `list --json` prints JSON. See [How to reach you](routines.md#how-to-reach-you). |
| `tasks list\|show\|run\|runs\|undo\|cancel\|check\|written\|save` | Run tasks, jobs done in your systems in a few steps, without an AI tool: `list` and `show` the tasks (`list --actions` lists every single action your systems have, and `--system <name>` only those of one system), `run <task> --input key=value` shows every change, asks, then runs the steps (`--system <name>`, repeatable, and `--client <name>` run it only on those systems, `--step <id>=on\|off` turns an optional step on or off, `--at <time>` runs later, `--yes` skips the question), `run <task> --rows <file>` does it [for every row of a spreadsheet](tasks.md#do-it-for-a-list) (`--column "Name=input"` says what a column fills in, `--save <file>` writes what happened to each row), `runs` lists recent and scheduled runs, `undo <run> [--step <id>]` takes changes back for 30 days, and `cancel <run>` cancels a scheduled run; `check <file>` checks the file of a [task you made](tasks.md#tasks-in-files); `written` lists the [jobs AI tools wrote](tasks.md#jobs-an-ai-tool-writes), and `save <written task> [--name <name>]` keeps one as your own task. Scheduled runs and steps that wait days run while the app or `incentru up` runs. See [Tasks](tasks.md). |
| `activity check` | Check whether the activity and lock refusal entries fit together and print their heads. `activity verify` is the same. See [Checking the records](client.md#checking-the-records). |
| `activity new` | Confirm in the terminal to set a broken record aside under a dated name and start a new one. |
| `activity export` | Write the activity log for a SIEM, as JSON lines or CEF, to a file or a syslog server (TLS, TCP or UDP); `--follow` keeps sending new entries. See [Sending the activity log to a SIEM](siem.md). |
| `locks try` | Show which recorded AI calls a lock or a flow would have refused, or keep trying locks from now on (`--from-now`). See [Trying a lock first](locks.md#trying-a-lock-first). |
| `locks --approve-changes` | Turn on the `approve_changes` lock, beside `--read-only`: every change an AI tool asks for waits for your approval in the app. See [Locks](locks.md). |
| `locks trial` | Show what the locks being tried would have refused so far; `--turn-on` or `--stop` ends the trial. |
| `update [--check]` | Install the latest signed release for your user, in the state directory; `--check` only says whether one is out. See [Updates](cloud.md#updates). |
| `trust` | Pin this node to the administrators' keys, by the fingerprint the console shows. See [Secrets and org keys](secrets.md). |
| `admit` | Admit an enrolled node to the org key, with a setup key an administrator made. See [Secrets and org keys](secrets.md). |
| `recover` | Restore the org key from the organisation's recovery kit, typed without echo. See [Secrets and org keys](secrets.md). |
| `status` | Show the node's identity and connection, or that it runs on its own. |
| `health` | Exit 0 if the node reached InCentru Cloud recently, or runs on its own. For container and service probes. |
| `server install\|status\|logs\|pair\|apps\|rights\|unpair\|relay\|uninstall` | Run incentru as the machine's own service on a server (Linux, macOS, Windows): routines day and night, with no account; `--setup-key` makes it a node of InCentru Cloud. `server pair` shows a one-time code that connects the app on your computer, which finds the server on the local network unless it was installed with `--no-discovery`; `server pair --approve-only` pairs an app that may only see and decide the changes waiting for approval; `server apps` lists the paired apps with their rights, `server rights NAME approve|full` changes what one may do, and `server unpair NAME` disconnects one. `server relay KEY` lets paired apps reach the server from other networks through a relay, and `server relay off` stops that. `server run` is what the service runs. See [Servers and Cloud](servers.md). |
| `relay [--listen ADDRESS] [--public-url URL] [--state-dir DIR]`, `relay key [--new]` | Run a relay that lets apps reach servers on other networks; `relay key` prints its relay key and the command to run on each server. See [Run your own relay](relay.md). |
| `apply -f FILE [--dry-run] [--prune]` | Add and change systems and routines described in a YAML or JSON file; secrets come from environment variables or files. `--state-dir` picks another folder. See [Servers and Cloud](servers.md#describe-systems-and-routines-in-a-file). |
| `preflight` | Check that this machine can reach InCentru Cloud (DNS, proxy, TLS). |
| `version` | Print the version. |

## The incentru app

`incentru-tray` is the incentru app: its window, the icon near the clock and the notifications. It
runs the app itself. With no options it opens the window, starting what is needed first; a
second start hands what it was asked to the app that runs already.

| Option | What it does |
|---|---|
| `--background` | Start without opening the window, as at sign-in. |
| `--page <page>` | Open the window at a page, such as `approvals` or `settings/update`. |
| `--link <incentru://…>` | Open an `incentru://` link; the system passes links this way. |
| `--copy safe\|back` | Make the text you copied safe, or put the names back in it. See [Share without names](share-without-names.md#from-any-app-the-menu-or-a-shortcut). |
| `--quit` | Stop the app and quit the app. |
| `--check` | Exit with 0 when this computer can show the window. |

To build it with its window, cgo and the `desktop` build tag are needed:
`CGO_ENABLED=1 go build -tags desktop ./cmd/incentru-tray`, with GTK 3 and WebKitGTK 4.1's
development files on Linux (`libgtk-3-dev libwebkit2gtk-4.1-dev`). Windows builds need neither.
