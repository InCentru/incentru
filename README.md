# incentru

Let any AI automate your directory, databases and internal APIs without ever seeing the data.

`incentru` runs on your machine between an AI tool and your systems. The tool talks to it over standard
MCP, so it works with Cursor, Claude, VS Code, Codex, Gemini CLI, local models or any other MCP client,
with any model. It is a single static binary, free and open source.

- **No credentials to the model.** Passwords and API keys are sealed on your machine and opened only
  there, when a request goes out. The model never holds them.
- **Placeholders instead of values.** Answers are masked before the model sees them: it reads
  `[name 1]` and `[email 2]`, passes them back, and `incentru` fills in the real values on the way
  to the system, but only to the system the value came from unless you allow a flow, so a value
  cannot be carried from one system into another behind your back.
- **Reads run, writes ask.** Tools that only read are marked read-only and named `read_…`, so your tool
  can run them without asking; every action that changes something is marked destructive so your tool
  asks first, `dry_run` checks a change without sending it, and locks can switch writes off entirely.

Who sees what, what the model can still learn, and what `incentru` cannot protect against:
[Security model](docs/security-model.md).

![incentru demo: an AI tool asks Example Org's directory a question and receives placeholders](docs/demo/demo.gif)

## Quickstart: 60 seconds, no account

Let your AI tool work on a directory and an API without the model seeing the people in them. `incentru demo` starts
Example Org's sample systems on your machine (an LDAP directory and a helpdesk API, with invented
people) and adds them as connections:

```sh
curl -fsSL https://get.incentru.com | sh      # or another way under Install
incentru demo                                 # leave it running: it prints what the systems receive
                                              # (or run incentru and click Start the demo)
```

In another terminal, connect your AI tool (any MCP client, with any model). `incentru setup` lists the
tools; `--write` adds the `incentru` MCP server to the tool's configuration:

```sh
incentru setup cursor --write          # Cursor
incentru setup vscode                  # VS Code
incentru setup codex --write           # Codex
incentru setup gemini --write          # Gemini CLI
incentru setup claude-code             # Claude Code
incentru setup lm-studio --write       # LM Studio, for local models
incentru setup generic                 # any other MCP client: prints the configuration to paste
```

Then ask it: *Who in Example Org has no manager? Set Jonas Berg's manager to Omar Haddad.*

The model reads people as placeholders (`[name 1]`, `[email 2]`, `[id 3]`) and passes them back in
its calls; `incentru` fills in the real values on the way to the system, so the demo terminal shows
`directory: changed uid=jonas.berg,…: set manager to uid=omar.haddad,…` while the model never saw
either entry in the directory's answers. The credentials are made for the run and sealed on your
machine. Writes are marked destructive, so the tool asks first; `incentru setup <tool>` says how to let reads
run without asking. Each demo connection describes its system, so the model knows the
helpdesk's endpoints and the directory's attributes without guessing. Stop the demo with Ctrl-C and remove its connections
with `incentru demo --remove`.

For your own systems, `incentru connection add` asks for what the connector needs and tests it; see
[Standalone](#standalone-without-a-control-plane).

## Commands

| Command | What it does |
|---|---|
| `demo` | Start Example Org's sample directory and helpdesk API on this machine and add them as connections. See Quickstart. |
| `up` | Enrol if needed, then run. Not enrolled and with no setup key, it runs standalone, without a control plane. |
| `connection list\|add\|set\|show\|remove\|test` | Keep connections on this node itself. See Standalone. |
| `client` | Open the InCentru Client, a local dashboard on 127.0.0.1. See InCentru Client. |
| `mcp` | Serve this node's connections to AI tools over MCP, on stdin and stdout. See Use with AI tools. |
| `setup [tool]` | List AI tools, or print (`--write`: add) the MCP configuration for one. See Use with AI tools. |
| `instructions` | Print a short guide for an AI tool's rules file (`--write`: put it in the file). See Use with AI tools. |
| `settings [masking\|reveal]` | Show or change this node's own settings, such as masking and how long reveals are kept. See Standalone and InCentru Client. |
| `activity check` | Check that the activity log and the lock refusal record were not changed, and print their heads. See Checking the records. |
| `locks try` | Show which recorded AI calls a lock or a flow would have refused, or keep trying locks from now on (`--from-now`). See Trying a lock first. |
| `locks trial` | Show what the locks being tried would have refused so far; `--turn-on` or `--stop` ends the trial. |
| `status` | Show the agent's identity and connection, or that it runs standalone. |
| `health` | Exit 0 if the agent reached the control plane recently, or runs standalone. For container and service probes. |
| `service install\|uninstall` | Install or remove the agent as a systemd service (Linux). |
| `preflight` | Check that this machine can reach the control plane (DNS, proxy, TLS). |
| `version` | Print the version. |

## Local state

The agent keeps its identity and keys in `/var/lib/incentru` (or the directory given with
`--state-dir` or `INCENTRU_STATE_DIR`). Run by a user other than root, where that directory does not
exist, it uses `incentru` in the user's config directory instead (`~/.config/incentru` on
Linux). Protect that directory like any other credential store.

It also holds `activity.log`, `client.json` (the port a running Client listens on, so links from AI
tools point at it) and `reveal/` (what the Client shows with real values; see InCentru Client).
`activity.log.lock` and `lock-refusals.jsonl.lock` are empty files that let one process at a time
add to those records.

## Standalone, without a control plane

A node works alone: it keeps its connections, their secrets and its settings itself.

```sh
incentru connection add http --name crm --set base_url=https://crm.example.test --secret api_key
incentru connection test crm
incentru connection list
incentru settings masking --level layout --exception email=standin@crm
incentru settings masking --exception note=record   # a ticket's note with its own people hidden
incentru up        # with no setup key and no enrolment: runs standalone
```

- On a terminal, `incentru connection add` with nothing else asks for the connector, the name and
  each field the connector needs (secrets without echo), then tests the connection.
- `--set field=value` gives text and `--json field=<json>` any JSON value. A secret-shaped field (a
  password, a token, a key) must be given with `--secret field`, typed without echo or read from
  standard input one line per field, or `--secret-file field=path`, so that it stays out of shell
  history.
- Secrets are sealed in `local.json` under a key only this node holds, `local.key` (owner-only, created
  with the first secret). A copy of `local.json` alone opens nothing. A local secret opens only on this
  node's own runs, never in a task from a control plane.
- `connection show` never shows a secret; `connection test` runs the connector's test under the same
  locks as `up`.
- `settings masking` sets what the node hands to a model, never looser than `masking_floor`.
- Enrolling keeps the local connections and settings. Nothing is imported to the control plane until
  the owner chooses which, in the Client (run `incentru`; it asks right after joining) or
  with `incentru connection import (--all | <name>...)` (`--decline` keeps them local only;
  `--personal=false` says they use a service account rather than your own credentials). `up` then
  opens each chosen secret with the local key, seals it to the node's own key and sends it; the
  control plane hands it back to this node, which seals it under the org key. So the secret never
  leaves the node in clear. A node locked `org_key: never` or tagged `local` cannot import.
  `connection list` and `status` show how each stands; an imported connection's local copy keeps
  working but can no longer be changed (change it in the organisation). Answers are kept in
  `imports.json`. While enrolled, the control plane's masking settings take the place of the local
  ones.

## Secrets

Connection secrets typed in the console are sealed in the browser to an agent's key and stored by the
control plane only as references the org's agents can open. The key that opens them, the org key, is
created on the first agent and passed to each new agent of the organisation, wrapped to that agent's own
key, so the control plane never holds it in clear.

Only nodes the organisation trusts with it hold the org key. The control plane grants it to nodes
with a tag the org gives keys to (every org starts with `key-holder`, which the bundled node carries)
and says so when the node connects. A node takes the key only while that grant stands, and drops it
once the grant is withdrawn. A node tagged `local` (a laptop, say) or locked with `org_key: never`
never asks for it.

**Restoring the org key from a recovery kit.** If every node that held the org key is gone, the
organisation's recovery kit brings it back. When a node that may hold the key connects with no copy
and no holder is online, the control plane sends it the kit's copy of the org key, and the node logs
"received the recovery copy of the org key". Then, on that node, run `incentru recover` (in a
container, `docker exec -it <node> incentru recover`) and type the kit when asked; the input
is hidden. The node opens the copy, holds the key and sends the control plane its own copy. It says
"this is not your organisation's current kit" when the kit is not the one the organisation has now,
and "no recovery copy received (a node that holds the key may be online)" when nothing was sent. A
node locked `org_key: never` refuses. The kit never goes to disk, the logs or the control plane: the
command passes it to the running node over a socket in the state directory (`control.sock`,
readable by the node's user only).

**Pinning the administrators' keys.** A node encrypts for a member's device only when an
administrator approved it, and it checks that approval against the administrators' keys it trusts.
It trusts the version of those keys its setup key pins (the key's `admins` field), never one the
control plane names: from that version it verifies each later version the control plane sends and
keeps the newest in `<state-dir>/admins.json`, never going back to an older one. A node enrolled
with a key that pins nothing logs so and trusts no member device until its owner pins it: run
`incentru trust <fingerprint>` on the running node, with the 32-character fingerprint an
administrator sees in the console under Organisation → Security → Member approvals. A pin only moves forward.
`incentru status` prints the `administrators:` code (16 characters in groups of 4): compare
it with the code an administrator sees. A pinned node also wraps the org key to a recovery kit only
when its verified administrators' keys list that kit.

**Admitting a node to the org key.** A pinned node wraps the org key to another node only when an
administrator admitted that node. An administrator does that by making the setup key in the
console: the browser keeps the key's secret, gives the control plane only its public key, and signs
a statement (`incentru-setup-key:v1`) naming the key, its public key, tags, locks and expiry. The
node that enrols with the key signs its encryption key with the secret. Before it shares, a
key-holding node checks the statement's signature against its verified administrators' keys and
the enrolling node's proof against the statement's key. So a node enrolled with a setup key minted
through the API, by a script, or by a since-removed administrator runs without the org key, and so
does one whose setup key had expired when a holder was asked to share, tags it `local` or locks it
`org_key: never`. Refusals are recorded as `org_key` lock refusals. Anyone holding the setup key
text is admitted, as intended: keep it as secret as a password.

**Admitting a node that is already enrolled.** A node enrolled without an administrator's setup
key can be admitted later. An administrator makes a setup key for that node in the console, and the
node's operator gives it to the running node:

```sh
incentru admit <setup key>               # or with no argument: typed hidden, or one line on stdin
docker exec -it <node> incentru admit    # a node in a container
```

The node proves it holds the setup key as it does at enrolment, over a new signing request made
with the key it enrolled with and over its encryption key; the key's secret never leaves the node.
Key-holding nodes check that admission as they check an enrolment's, and from then on take the
copies of the org key the node makes. The node must be running (`incentru up`). It refuses with
`this node is not enrolled with a control plane`, `this node enrolled before nodes kept their
admission key: enrol it again`, `this key is for another control plane`, `not connected to the
control plane; try again once it is`, or, when its owner locked the org key out (`org_key: never`),
`this node's owner locked the org key out (org_key: never)`.

| Variable | Effect |
|---|---|
| `INCENTRU_SHARE_ORG_KEY=false` | Sets the lock `org_key: hold`: this agent holds the org key but does not pass it to new agents. |
| `INCENTRU_SECRET_<NAME>` | A secret workflows can use by name: `smtp.password` is `INCENTRU_SECRET_SMTP_PASSWORD`. |
| `INCENTRU_MASKING_FLOOR` | Sets the lock `masking_floor` (`layout`, `masked` or `real`): the control plane's masking settings are never applied looser than this level. An invalid value stops the agent before it enrols. |
| `INCENTRU_LOCKS_FILE` | The node locks file (or `--locks-file`); default `/etc/incentru/locks.json`. See Locks. |
| `INCENTRU_SECRETS_DIR` | A directory of named secrets, one file per name. |
| `INCENTRU_STREAM_ENDPOINT` | `host:port` (or a host, meaning port 443) of the control plane's agent stream (or `--stream-endpoint`), when it has moved since the agent enrolled and the old address no longer answers. The agent keeps the new one. While the old address still answers, the control plane tells the agent the new one itself. |

## Local policy

Some limits are set on the agent and cannot be changed remotely: which hosts the agent may connect to, and
whether values may be returned to the control plane in clear text (`INCENTRU_ALLOW_SURFACE=false`, the lock
`no_secret_exposure`, masks them all). See `incentru up --help`.

Actions never reach link-local addresses, which hold cloud metadata services. With
`INCENTRU_PUBLIC_EGRESS_ONLY=true` (the lock `egress.public_only`) they reach public addresses only: private, loopback and shared
(100.64.0.0/10) addresses are refused. Use it for an agent that runs beside a control plane serving
several organisations, never for one that works inside a private network.

## Locks

Locks are settings the node's owner fixes on the machine. The control plane can tighten them but never
loosen them. They are read from a JSON file, `/etc/incentru/locks.json` by default (root-owned), or
the path in `--locks-file` / `INCENTRU_LOCKS_FILE`. A missing default file means no locks. A missing file
that was named explicitly, an unknown key or a bad value stops the agent before it enrols: a lock this
build does not understand is never dropped.

```json
{"masking_floor":"masked",
 "egress":{"public_only":true,"allow":["api.example.org","*.example.org","10.20.0.0/16"]},
 "org_key":"never", "connectors":["http","ldap"], "read_only":true,
 "no_secret_exposure":true, "no_reveal":true, "approve_updates":true, "pinned_version":"1.4.2"}
```

| Key | Effect |
|---|---|
| `masking_floor` | `layout`, `masked` or `real`: masking is never applied looser than this. |
| `egress.public_only` | Actions reach public addresses only. |
| `egress.allow` | The only places actions may reach: exact host names, `*.suffix`, IPs and CIDRs. Host entries match the name dialled, IP and CIDR entries the resolved address. |
| `org_key` | `share` (or left out): the default. `hold`: the node holds the org key but never wraps it for others. `never`: it never holds it. |
| `connectors` | The connector keys this node runs. An empty list means none. |
| `read_only` | Only actions that read run. HTTP GET and HEAD count as reads. Dry runs are always allowed. |
| `no_secret_exposure` | Surface tasks are always masked. |
| `no_reveal` | `incentru mcp` keeps nothing for the Client, offers no links and no `show_user`, and deletes `reveal/` in the state directory when it starts. The Client's AI sessions screen says reveals are switched off and shows no values. |
| `approve_updates` | The node never updates automatically: it refuses every offered update. |
| `pinned_version` | The agent refuses to start on any other version, and never updates to another one. |

A user can also add locks for themselves, in the Client (This machine, Your own locks) or in
`user-locks.json` in the state directory: `read_only`, `connectors`, `egress`, `no_secret_exposure`,
`org_key` and `approve_updates`. They only add to the others; `masking_floor`, `no_reveal` and
`pinned_version` are the machine's administrator's alone.

### Trying a lock first

incentru records, for each AI call, the hosts the call's connection reaches and the connections the
values it filled in came from (names and counts, never values). A lock can therefore be tried against
the calls already made before it is turned on: `read_only`, `connectors`, `egress.public_only`,
`egress.allow`, and the flows between connections. In the Client, This machine, Your own locks has
Try first, and What AI sees has Try these flows; on the command line:

```
incentru locks try --read-only --egress-allow 'api.example.com,*.example.org'
incentru locks try --remove-flow crm:mail:email
```

It lists each call the locks would have refused, with the lock and why, and for flows also the
refused calls a new flow would have let run. Calls recorded before incentru noted hosts and filled-in
values, or on connections that no longer exist, are counted as not judged. Addresses are judged as
host names resolve now. `incentru locks try --from-now` (Keep trying from now on, in the Client)
keeps trying the locks on new calls without refusing anything; `incentru locks trial` shows what
they would have refused so far, and `--turn-on` adds them to your own locks. The locks being tried
are kept in `lock-trial.json` in the state directory.

Locks from the file, the environment variables above, a setup key and the user's own are merged, and
the stricter value wins. A setup key can add locks but never remove one, and cannot carry `egress.allow` or `pinned_version`;
the locks it adds are kept in `setup-key-locks.json` in the state directory. The node reports its locks
when it connects.

An attempt a lock forbids fails the task with `ERROR_CODE_LOCAL_POLICY` and no side effects. It is
recorded three ways: a warning in the log, a line in `lock-refusals.jsonl` in the state directory (which
moves to `lock-refusals.jsonl.1` at 1 MiB), and a `LockRefused` message to the control plane. Its
lines are numbered and linked like the activity log's; see Checking the records.
`incentru status` prints a `locks:` line with what is in force.

`incentru service install --locks-file PATH` (or `INCENTRU_LOCKS` holding the JSON, which `install.sh`
passes on) validates the file and writes it to `/etc/incentru/locks.json`; without either, an
existing lock file is kept. With Helm, set `locks` in the values (the same JSON as a YAML map); the chart
mounts it read-only at that path.

## InCentru Client

The Client is a local page to set up this machine for any AI tool and to see what AI tools worked
with, with the real values filled in. Run `incentru` on its own to open it. It has these screens:

- **Start**: three steps (add a system, choose what AI sees, connect your AI tool), this machine's
  state, and the demo: Start the demo runs the sample systems while the Client runs (and again
  when it starts), shows the questions to ask and what each system really receives; Stop and
  Remove take it away.
- **Connections**: each connection's last test, its settings, its sealed secrets (shown as set, never
  as a value), and what an AI can do with it: reads, and changes that ask first. Testing reports
  counts from the target's description ("entities 3 · fields 12"), never records. Adding a
  connection tests it before anything is saved.
- **What AI sees**: the masking level, plain fields and exceptions per field, with a live preview of
  an invented record next to what the AI would get. The preview runs on the node, with the same
  masking rules as everything else; secrets are always left out. Under Free text, the record's note
  is shown three ways (Placeholder, Names hidden, Real), and choosing one sets it for every system.
- **AI tools**: the MCP configuration for each tool, side by side, and an "Add to <tool>" button that
  does what `incentru setup <tool> --write` does, for every project or for one project folder, or
  runs the tool's own add command (`claude mcp add`, `code --add-mcp`). It can also put the
  `incentru instructions` guide in the tool's rules file (`~/.claude/CLAUDE.md`,
  `~/.codex/AGENTS.md`, `~/.gemini/GEMINI.md`, or the project's `AGENTS.md`, `CLAUDE.md` or
  `GEMINI.md`). Today's activity per tool.
- **Activity**: every request AI tools made in the last day, week or month (tool, connection,
  action, whether it changed something, how many values were hidden; never the values), and what
  the locks refused.
- **AI sessions**: what AI tools received as placeholders, with the real values behind them, shown
  only to the person at this machine (see Reveals below).
- **This machine**: the version, how incentru runs here, whether `incentru up` runs, a "Check for
  updates" button (it reads the latest release's signed manifest, only when clicked; on Linux an
  Update button installs it, elsewhere it shows how to update), running the Client at sign-in, the system service (installing it needs an
  administrator, so the Client shows the command), run history limits, and the locks: each one in
  force, who set it, and your own locks.
- **InCentru Cloud**: optional; check that this machine can reach the control plane, join an
  organisation with a setup key, choose which connections to bring, Stay connected (runs `incentru
  up` in the background for your user), pin the administrators' keys, recover the org key, and
  leave the organisation.

It is not a control plane and runs no actions. Nothing else starts it (`up`, the service and the Helm
chart never do).

### Reveals

The AI model gets placeholders and never a value. The person at the machine can still see what the
AI tool found or proposes, with the real values, in the Client.

Each `incentru mcp` process is one AI session. Every call whose input or answer holds a placeholder
is kept on this machine: the call as the AI tool sent it, the answer it got (with placeholders), and
the real values behind exactly those placeholders. Each line is sealed (AES-GCM) with the machine's
local key (`local.key`), bound to its session, and written to `reveal/<session id>/` in the state
directory (files 0600, directories 0700). Nothing is kept for a call without placeholders.

- **Links.** A result that hid values carries a second text part with a link to that call in the
  Client, such as `http://127.0.0.1:7437/#sessions/xhnyje4d/1`, and the AI tool is told to offer it
  to the person. A dry run of a change says the person can check the change with the real values
  before approving it. The link holds only a session id and a call number: it means nothing on
  another machine and opens nothing without a Client session.
- **`show_user`.** A read-only tool, listed only while reveals are on. It takes `text` (up to 32 KiB,
  with placeholders) and an optional `title`, keeps the text for the Client and returns only a link.
  An AI tool uses it to put a plan such as "Set [name 1]'s manager to [name 2]." in front of the
  person with the real names.
- **The AI sessions screen** lists kept sessions (AI tool, started, last call, calls) with a keep-for
  control (Off, 1 hour, 1 day, 1 week) and Clear all. A session shows each call, newest first: the
  tool, the connection, badges (read, change, dry run, failed, shown), the change written out with
  the real values ("Change to check" for a dry run), the answer, and the texts shown with
  `show_user`. "Read a text from the AI tool" fills in any pasted text that holds placeholders with
  that session's values. Each session can be refreshed or cleared.
- **Keep time.** 24 hours by default. `incentru settings reveal --keep-hours N` sets it (0 to 720; 0
  switches reveals off and deletes what is kept), `incentru settings reveal --clear` deletes
  everything kept, and `incentru settings` prints a `reveals:` line (`kept 24 hours` or `off`).
  Expired files are deleted when `incentru mcp` starts and by the Client.
- **Record.** Every reveal is written to `activity.log` as an entry for the tool "incentru Client",
  with `"reveal":"session"` (a session was opened) or `"reveal":"text"` (a pasted text was filled in)
  and `"revealed": N`, the number of distinct values shown, never the values. These entries do not
  count as AI requests in the Client's figures for today.
- **Lock.** The `no_reveal` lock (see Locks) switches reveals off for the machine's owner.

The Client shows values only from what AI tools received as placeholders; it does not read
connections' data itself.

`incentru mcp` keeps a log of what AI tools ask, `activity.log` in the state directory: the tool's
name, the connection and action, whether it was a change, and how many values were hidden. It holds
names and counts only, never inputs, results or values, and moves to `activity.log.1` at 1 MiB. The
Client's counts come from it. Each line is numbered and holds the SHA-256 of the line before it; see
Checking the records.

```sh
incentru                        # opens the Client, starting it in the background if needed
incentru client --install       # runs it in the background for you, from now on and at sign-in
incentru client --uninstall     # stops and removes it, and signs every browser out
incentru client                 # runs it in this terminal, until Ctrl-C
incentru client --no-browser --port 8765
```

The install script and `incentru setup <tool> --write` set the Client up to run in the background
for your user: a systemd user service on Linux (`systemctl --user status incentru-client`), a launch
agent on macOS, and a sign-in entry on Windows. Where there is no such service manager, `incentru`
starts the Client when it is needed, as do the AI sessions' links, and it keeps running until the
machine restarts. `incentru client --background` is the command the service runs: no browser and no
link printed. The Client never runs as root, and `incentru up` never starts it.

It listens on 127.0.0.1:7437 by default; `--port N` chooses another and `--port 0` a free one. If a
Client already runs for the same state directory, `incentru client` opens that one instead. While
it runs it records its port and a launch key in `client.json` in the state directory (readable by
you only), so the links AI tools hand out point at it and `incentru` can ask it for a new link.
The browser keeps its session in localStorage, so a link opened in another tab is signed in, and the
Client keeps the sessions (as SHA-256 hashes, in `client-sessions.json`) across restarts, updates
and reboots. A session ends after 30 days without use; `incentru client --uninstall` ends them all.
A link opened without a session is remembered and opened once a one-time link has been used.

Its protections:
- It listens on 127.0.0.1 only; there is no option to change that. Real values reach the browser only
  with a session.
- The link carries a one-time token in its fragment, which never reaches the server's logs or a
  Referer. The page trades it for a session once; the link then stops working, and an unused one
  expires after 10 minutes. Run `incentru` again for a new link. Only a process that can read
  `client.json` gets one.
- Every request must name `127.0.0.1:<port>` or `localhost:<port>` as its Host, so a DNS-rebinding
  page cannot reach it.
- No cross-origin access: no CORS headers, requests from other origins are refused, and the API takes
  JSON with the session in an `Authorization` header only. A strict Content-Security-Policy applies.

Secrets typed into it are sealed on the node as `connection add` seals them, and never shown again.
On a remote machine, forward the port over SSH and open the link locally:

```sh
ssh -L 7437:127.0.0.1:7437 server    # then, on the server: incentru (or incentru client --no-browser)
```

Run it as the user who owns the state directory (with `sudo -u incentru` for the service's), or
pass `--state-dir`. Joining an organisation enrols the node; restart `incentru up` (or
`sudo systemctl restart incentru`) to connect. On an enrolled node, the control plane's settings
take the place of the local ones while the node runs.

### Checking the records

Each line of `activity.log` and `lock-refusals.jsonl` carries `seq`, its entry number counted from
the record's first entry (it carries on in the new file when the record moves to `.1`), and `prev`,
the SHA-256 of the previous line's exact bytes. A line that is changed, removed or put in no longer
fits the line after it.

```sh
incentru activity check
```

```
activity       intact: entries 313–5234 (1–312 rotated out)
               last entry: 2026-11-27 10:02 UTC, tool-a, hr find_person
               head activity:5234:9f2c…
lock-refusals  no entries
```

When an entry does not fit, the command names it and the entry before it, by time, tool and
connection, and exits 1. `--json` prints the same as JSON. The Client's Activity screen says whether
the log is intact.

On its own, the check cannot see a change to the last entry, the newest entries removed, the older
file removed (it looks like entries that rotated out), or the whole record written again with new
links. A head kept somewhere else covers those: keep the `head` line the command prints (in a ticket,
an email, another machine), and later run

```sh
incentru activity check --head activity:5234:9f2c…
```

It says whether the record still holds that entry unchanged, and exits 1 when it does not. A node
enrolled with a control plane reports each record's head when it connects, when the record grows (at
most once a minute) and at least once an hour, so the organisation holds heads the node alone cannot
take back. Only entry numbers and hashes are sent, never an entry.

## Use with AI tools (MCP)

`incentru mcp` serves the connections this node keeps (`incentru connection`) to AI tools
over the Model Context Protocol, on stdin and stdout. The AI tool starts it. Any MCP client works,
with any model. `incentru setup` lists the tools, and `incentru setup <id>` prints the configuration
for one (and an add command, where the tool has one):

| Tool | Command | Where it goes |
|---|---|---|
| Cursor | `incentru setup cursor` | `~/.cursor/mcp.json`; `--project`: `.cursor/mcp.json` |
| Claude Code | `incentru setup claude-code` | `claude mcp add --scope user …` (user scope); `--project`: `.mcp.json` |
| Claude Desktop | `incentru setup claude-desktop` | `claude_desktop_config.json` |
| VS Code | `incentru setup vscode` | `code --add-mcp …` (user profile); `--project`: `.vscode/mcp.json` |
| Codex | `incentru setup codex` | `~/.codex/config.toml` |
| Gemini CLI | `incentru setup gemini` | `~/.gemini/settings.json`; `--project`: `.gemini/settings.json` |
| LM Studio | `incentru setup lm-studio` | `~/.lmstudio/mcp.json` |
| Any other MCP client | `incentru setup generic` | the generic `mcpServers` JSON, to paste |

With `--write`, `incentru setup <id>` adds the server to the tool's file (user scope by default;
`--project` for the project's file; `--file PATH` to choose one). It keeps the other servers and keys
(JSON keys come out sorted), copies the old file to `<file>.bak`, and refuses a file with comments:
it prints the snippet to paste instead. A file that is the tool's own user store (Claude Code's
`~/.claude.json`, VS Code's user profile) is never written; it prints the tool's add command.
`--command` sets the binary's path (default: its absolute path), and `--state-dir` and `--locks-file`
are passed on to the server.

`incentru instructions` prints a short guide for an AI tool's rules file: use incentru's MCP server,
call `connections` and `discover` first, pass placeholders such as `[name 2]` back unchanged, use
`dry_run` before a change, and respect the locks. `incentru instructions --write` puts it in
`AGENTS.md`, or in `--file F` (`CLAUDE.md`, `GEMINI.md`, `.cursor/rules/incentru.mdc`,
`.github/copilot-instructions.md`), between `<!-- incentru:start -->` and `<!-- incentru:end -->`
markers, and replaces it there next time.

### Local models

Any MCP-capable chat app that runs a local model works the same way. For LM Studio, run
`incentru setup lm-studio`. A model served by Ollama or a similar runtime works through any
MCP-capable client: run `incentru setup generic` and add what it prints to that client. Prefer models
that support tool calling.

### Tools and masking

The tools are `connections`,
`test_connection`, `discover`, `search`, `show_user` (see Reveals under InCentru Client) and one per action. An action that only reads (`read_only` in
its manifest) is `read_<connection>__<action>` and carries MCP's read-only hint; every other action is
`<connection>__<action>` and is marked destructive, so the client asks before it writes; `dry_run` checks
a write without sending it. An HTTP connection's `request` comes as two tools: `read_<connection>__request`
takes GET and HEAD, `<connection>__request` takes POST, PUT, PATCH and DELETE. To let reads run without
asking, allow `connections`, `test_connection`, `discover`, `search`, `show_user` and every tool whose name starts with
`read_`; `incentru setup <tool>` prints how, and writes the rules for Claude Code, including `show_user`. With the `read_only`
lock on, write actions are not offered at all.

A connection can describe what its system offers, its endpoints, objects and fields, so the model does
not have to guess them: `incentru connection set <name> --description TEXT` (or `--description-file
PATH`, or `--openapi PATH` for a summary of an OpenAPI or Swagger document). The description goes to the
model as written, in the connection's tools and as `about` in `connections`, so it must not hold data or
secrets.

A result that hid values carries a link to that call in the Client, where the person sees it with the
real values; the AI tool is told to offer the link, and to use `show_user` for a plan it writes with
placeholders. The model never gets a value. `no_reveal` switches this off.

Everything runs as `connection test` does: under the owner's locks, with secrets opened by the node's
local key only. Results are masked on the node (see Masking) before the client sees them, and lists
longer than `--rows` (default 20) are sent compact. The client passes placeholders such as `[email 1]`
back unchanged and the node fills in the real values, on the connection each value came from or
on one a flow allows (see [Where a placeholder fills in](#where-a-placeholder-fills-in)); placeholders
last for one session. A standalone node uses its own masking settings; an enrolled one uses what the
control plane last sent, and the masking floor holds either way. Run it as the user who owns the
state directory, or pass `--state-dir`.

## Masking

The agent that hands data to an AI model masks it first, so real values stay on the node. Each value is
left out, replaced by a placeholder such as `[name 2]` (the same value always gets the same placeholder in
a chat), or sent as it is. The level decides for every field: `layout` hides every value, `masked` hides
every value except plain fields such as `status`, `count` and the organisational fields `department`,
`departmentNumber`, `division`, `ou`, `o`, `organization`, `company` and `employeeType`, `real` hides nothing. Exceptions can decide
for one field, on one connection or everywhere. A secret-shaped field (a password, a token, an API key)
is never sent. Long lists are sent compact: the count, the field names and the first 5 rows. When the
model names a placeholder in a tool call, the agent puts the real value back.

Masking is on by default at level `masked`; the control plane can change the settings, but never past
`INCENTRU_MASKING_FLOOR` when it is set. Field names (object keys) are never masked, so data used as a
key is sent as it is.

### Free text

A ticket's description, a note or a comment can name anybody, so free text is a class of its own.
Each connector names the fields of its records that hold free text (Zendesk's `subject` and
`description`, an LDAP entry's `description`, and for HTTP and SQL, whose records have no fixed
shape, common names such as `note`, `comment` and `message`). A free-text field gets one of three
rules:

- **Placeholder** (`standin`, the default at `layout` and `masked`): the model gets the text's
  placeholder and facts that name nobody, not the text:
  `{"text": "[text 1]", "characters": 57, "language": "en"}`. An empty text is sent as it is. Passing
  `[text 1]` in a call puts the text back, on the connection it came from.
- **Names hidden** (`record`): the text is sent with the values its own record holds replaced by
  their placeholders. In a ticket that holds its requester's and assignee's email addresses, "Mei
  says it fails; Hana is looking at it" reaches the model as "[email 2] says it fails; [email 1] is
  looking at it". A person's own name and the words of it count, as whole words, and so do the
  record's phone numbers, ids and other hidden values; a password is replaced by
  `[never sent to the model]`. Anybody the record does not hold is sent as written, and so is a
  value written differently from how the record spells it. On a field that is not free text,
  `record` is a placeholder.
- **Real**: the text is sent as written, as at level `real`.

Set a rule with `incentru settings masking --exception note=record` (or `note=real`), or under Free
text in the Client's What AI sees screen. Names hidden is looser than a placeholder, so a masking
floor of `masked` or `layout` turns it back into a placeholder. `activity.log` counts the texts held
back.

### Where a placeholder fills in

`incentru` remembers which connection each placeholder's value was read from. When the model passes
a placeholder back, the real value is filled in only on a call to that connection. A value that
arrives through two connections (an email in both the directory and the helpdesk) may go to either:
a system that already holds a value can receive it again.

A call that would carry a value to another connection does not run. The model gets an error that
names the placeholder, the two connections and the kind of value, never the value itself, so text
read from one system (a ticket asking to copy a phone number elsewhere, say) cannot move data from
another system without you knowing.

To let values go from one connection to another, allow a flow, for some kinds of value or all of
them (`email`, `phone`, `name`, `group`, `id`, `value`, `text`):

```sh
incentru connection set directory --allow-flow helpdesk:email   # emails from directory to helpdesk
incentru connection set directory --remove-flow helpdesk        # stop that flow
incentru connection show directory                              # "sends" and "receives" list the flows
```

The Client's What AI sees screen shows the same flows under Between systems, and the `connections`
tool lists them for the model. `incentru demo` lets the sample directory send emails to the sample
helpdesk, and nothing else. Flows apply to placeholders only: a value sent as it is (level `real`, a
plain field or a `real` exception) is already in the model's hands.

What masking leaves visible (counts, the shape of records, error text from your systems) is in the
[security model](docs/security-model.md).

## Install

`incentru` is one static binary for Linux, macOS and Windows, on amd64 and arm64. Every release
file is on the [releases page](https://github.com/InCentru/incentru/releases) and is listed in its
signed `checksums.txt` ([Verifying a release](#verifying-a-release)).

```sh
# Linux and macOS: the install script checks the binary against checksums.txt, then puts it in
# /usr/local/bin when that is writable, otherwise in ~/.local/bin (INCENTRU_INSTALL_DIR chooses)
curl -fsSL https://get.incentru.com | sh

# Homebrew, on macOS and Linux
brew install incentru/tap/incentru

# Debian, Ubuntu, Fedora, RHEL: the deb or rpm package from the releases page, which also installs
# the systemd service (not started; see Use with InCentru Cloud)
sudo apt install ./incentru_<version>_linux_amd64.deb     # or: sudo dnf install ./…rpm

# the container image
docker run --rm ghcr.io/incentru/incentru version

# from source, with Go
go install github.com/InCentru/incentru/cmd/incentru@latest
```

On Windows, download `incentru_windows_amd64.exe` (or `_arm64.exe`) from the releases page,
rename it to `incentru.exe` and put it in a folder on your `PATH`. Archives
(`incentru_<version>_<os>_<arch>.tar.gz`, `.zip` for Windows) hold the binary with the licence
and this README.

The macOS binaries are not notarized. The install script and Homebrew run them as they are; a
binary downloaded with a browser first needs `xattr -d com.apple.quarantine ./incentru_darwin_arm64`.

## Building

```sh
CGO_ENABLED=0 go build ./cmd/incentru
```

## Use with InCentru Cloud

`incentru` works alone, as above. To run it on many machines, manage connections, policies and updates
from one place, and keep a record of every run, enrol it in InCentru Cloud, which uses this same
binary as its node. Join the [waitlist](https://incentru.com/waitlist).

### Install and connect

Create a setup key in the InCentru console (**Nodes → Add a node**). The key is used once to enrol;
after that the agent identifies itself with its own certificate, kept in its state directory.

**Linux, as a systemd service** (any of these leaves the same service behind):

```sh
# the deb or rpm package
sudo apt install ./incentru_<version>_linux_amd64.deb     # or: sudo dnf install ./…rpm
sudo sh -c 'echo INCENTRU_SETUP_KEY=inc_... >> /etc/incentru/incentru.env'
sudo systemctl enable --now incentru

# or the binary, which installs itself
sudo ./incentru service install --setup-key inc_...

# or the install script, which downloads and checks the binary first
curl -fsSL https://get.incentru.com | sudo INCENTRU_SETUP_KEY='inc_...' sh
```

Settings live in `/etc/incentru/incentru.env` and the identity in `/var/lib/incentru`.
`sudo incentru service uninstall` removes the service and keeps the identity; add `--purge` to
delete it as well.

**Container:**

```sh
docker run -d --restart unless-stopped -v incentru:/var/lib/incentru \
  -e INCENTRU_SETUP_KEY='inc_...' ghcr.io/incentru/incentru up
```

**Kubernetes:** `helm install incentru ./deploy/helm/incentru --set setupKey='inc_...'`.
Each replica is its own agent, enrolled under its pod name, with its identity on its own volume.

**Anything else:** `incentru up --setup-key inc_...` enrols and stays connected. To keep the key
out of the process list, use `--setup-key-file PATH` or the `INCENTRU_SETUP_KEY` environment variable.

#### Verifying a release

`checksums.txt` lists every file's SHA-256 and is signed keyless by the release workflow. Check it with cosign 3 or later (older versions cannot read the `.sigstore.json` bundle):

```sh
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/InCentru/incentru/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt
sha256sum --ignore-missing -c checksums.txt
cosign verify ghcr.io/incentru/incentru:<version> \
  --certificate-identity-regexp '^https://github.com/InCentru/incentru/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

### Updates

On Linux a node updates itself to the release the control plane offers. The installed binary is never
modified: signed releases are staged under `<state>/releases/<version>/`, and at `up` start the installed
binary runs the newest staged one. The node checks an Ed25519 signature against the release keys built
into it, downloads over its own mTLS stream, checks the SHA-256 and
that the new build runs, waits up to 15 minutes for running tasks to finish, and restarts. A staged build
that does not reach the control plane in 3 starts is marked bad, and the node goes back to the one before.

On a Linux machine that is not enrolled, the Client's Update button (This machine, after Check for
updates) or `incentru update` installs the latest release the same way, for your user: it checks the
signature and the SHA-256, checks that the new build runs, and stages it under
`<state>/releases/<version>/`. The Client restarts into it; `incentru mcp` and the other commands run it
from their next start, so an AI tool that is open uses it once it restarts its MCP server. The
installed program stays as it is, so no root is needed, and the install script, `brew upgrade` or a new
package still replace it; a newer installed program runs in place of an older staged release. A staged
release that does not start properly in 3 starts is marked bad, and the machine goes back to the
build before it. `incentru update --check` only says whether a newer release is out. The
`approve_updates` lock does not stop an update you ask for; `pinned_version` does.

`incentru status` shows an `update:` line. `INCENTRU_SELF_UPDATE=false` turns self-update off (the
Helm chart sets it so by default, as `selfUpdate`). The locks `approve_updates` (never update
automatically) and `pinned_version` (never update to another version) hold a node back, and each refusal
is recorded as a lock refusal. Deleting `<state>/releases` returns the node to the installed build.

Tagged releases are signed by the `release` workflow with the key whose public half is in
`internal/update/release_keys.json`; its private seed is the GitHub Actions secret
`INCENTRU_PUBLIC_RELEASE_SIGNING_KEY`. Builds of the main branch are signed by the `node-release`
workflow with a second key, in `internal/update/dev_release_keys.json` (secret
`INCENTRU_RELEASE_SIGNING_KEY`). A release binary is built with the `release` build tag and trusts
only the first key; any build without that tag trusts both, so it also follows the main branch.
Make a key with
`go run ./tools/release keygen -keys internal/update/release_keys.json | gh secret set INCENTRU_PUBLIC_RELEASE_SIGNING_KEY -R InCentru/incentru`,
and check a release directory with `go run ./tools/release verify -dir D [-keys FILE]`.

### Networks and proxies

The agent only makes outbound connections. It honours `HTTPS_PROXY` and `NO_PROXY`, and accepts an extra CA
bundle for networks that inspect TLS. Run `incentru preflight` to see what the agent can reach.

### Run data

When the control plane asks, the node seals the data of a run step under the org key. A step's outputs
come back as `{"$sealed":"<id>"}` markers with encrypted blobs, and every error message is sealed. What
stays clear is metadata: the branch label, the count, the error code and the durations. Only nodes that
declare the `sealed-run-data` capability are asked. A node without the org key releases such a task
rather than run it.

In an error message the node sends in clear, the run's values that the task holds (the run's inputs,
variables and step outputs in its scope, and the input it was given) are replaced by placeholders, so
the control plane keeps "entry already exists: uid=[value 1]", which still says what went wrong.
Values shorter than 3 characters are left as they are. A sealed message is sealed as it is.

The node also keeps a local copy, the run history, in `<state-dir>/history/`: one file per UTC day,
readable by the node's user only. It holds ciphertext, and the org key is only ever in memory, so a
copied disk reveals nothing. By default it keeps 30 days and at most 1 GiB; while it is over the cap,
new runs are not recorded. Change it with `incentru settings history --keep-days N --max-mb M`.
`--keep-days 0` turns recording off. Changes apply at the next start.

Reading sealed data needs a connected node that holds the org key.

### Fingerprints

The control plane can ask a node that holds the org key for keyed fingerprints of values, to
recognise a value it has seen before: a bulk row already done (`bulk-row`) or a term in the run
history (`run-search`). For each value the node computes

    K = HKDF-SHA256(org key, salt empty, info "incentru-fingerprint:v1:" + purpose, 32 bytes)
    fingerprint = HMAC-SHA256(K, u32be(len(scope)) || scope || value), lower-case hex

The values arrive from the control plane and are hashed as given. Only the org key's id and the
fingerprints go back. The control plane never holds the org key, so it cannot test a guess against a
fingerprint it keeps. A node declares the `fingerprint` capability only where it can hold the key
(not under `org_key: never`, not when tagged local). It fails the task when it does not hold the key
or its owner locked `org_key: never`, for an unknown purpose, for more than 1000 values, or for a
value over 64 KiB; its error messages give an index or a size, never a value. After the org key is
rotated, old fingerprints no longer match.

A run-search term typed in the console never reaches the control plane in clear: the browser seals
it to one node's encryption key (HKDF info and associated data `incentru-seal:v1:run-search`, so a
term never opens as a connection secret), and only a node that declares
`fingerprint-sealed-term` is sent it. The node opens it, normalises it as the control plane
normalises indexed values (NFC, strip the whitespace Python's `str.strip` removes, full case
folding, NFC; 1 to 256 code points; `contracts/fingerprints.md` in the incentru repo) and returns
its one `run-search` fingerprint. A term that does not open, or is empty or too long, fails the
task with a fixed message; the node never quotes or logs the term.

### Showing run data

To show a member run data sealed under the org key, the control plane sends a node that holds the
key a `View`: the member's user id, their device (`device-<fingerprint>`), the device's approval
and the blobs the page needs. The node opens each blob and seals it again to that device alone, with
`incentru-seal:v1` and info `"incentru-view:v1:" + device + ":" + blob id`, so only the member's
browser can read it. It seals only to a key it has checked itself:

- With an approval, the approval must verify against the administrators' keys the node's owner
  pinned (an administrator who has been removed no longer approves), and must name the same user
  and device as the View. The node seals to the encryption key in the approval.
- Without one, the device must be an administrator device of that user in the pinned head.

A node with no pin refuses every View: its owner pins it with `incentru trust <fingerprint>`.
Which blobs a member may see is the control plane's decision, as with its other permissions. A View
carries at most 1000 blobs and 2 MiB of ciphertext. The node releases it when it holds no org key or
another one than a blob names, and fails it under `org_key: never`, for an approval that does not
verify or names someone else, or for a blob that does not open. It logs one line per View (task,
user, device, who approved the device, number of blobs) and never a value.

A blob larger than that (a table of many thousand rows) is queried instead: a node that declares
`view-query` takes a `View` with `query` set and exactly one blob of at most 4 MiB − 64 KiB. It
checks the device as above, opens the blob, masks the value of every secret-named key at every
depth (`🔒 •••`), takes the rows at `path`, projects them to the columns, keeps those that match the
filter (the text the person typed, sealed in their browser to this node with info
`incentru-seal:v1:view-filter`), sorts them on `sort_key` and returns one page of at most `limit`
rows and 1 MiB, sealed to the device with info `"incentru-view-query:v1:" + device + ":" + nonce`.
It refuses a sort key or path segment that is secret-named. The rules are the control plane's
`contracts/member-trust.md` "Querying one blob for a device"; `internal/agent/testdata/view-query.json`
holds its cases. The log line gives counts and whether there was a filter, never the filter or a
cell.

A node that declares `view-chat` also shows a sealed assistant chat to the person whose chat it is:
a `View` with `chat` (`ViewChat`: `chat_id` and the kind, `message` or `turn`, of every blob) has
each blob open under that kind's chat context for the chat and for the person the verified
approval (or head) names, so a blob of another person's chat, another chat or another kind does
not open and the View fails. A chat's state is never shown. The blobs are sealed to the device as
for run data, and the log line gives the chat id and counts of messages and turns.

### Sealed assistant chats

When an organisation keeps assistant chats encrypted, the control plane never holds a readable
transcript, and it never builds the model request. Each turn goes as a `Chat` with `chat_id` set to a
node that holds the org key and declares `sealed-chat` (never one tagged `local`). The node opens
the chat's state (the transcript and the stand-in table), adds what the control plane sends (the
person's new message, tool results, with run data opened from its blobs), builds the request from the
parts the control plane sends as incentru's `contracts/assistant-chat.md` says (the relevance
ranking is ported in `internal/assistant` and tested against the contract's vectors), masks it, asks
the model and seals what it gets back. Each blob is sealed under a key derived from the org key with
`incentru-chat:v1:<kind>:<key_id>:<org_id>:<chat_id>:<user_id>`, where `org_id` is the node's own,
so a blob opens only as the kind (`state`, `message`, `turn`), chat and person it was made for.

Only the model's tool calls come back in clear, with real values, because the control plane runs
them. When the model call fails, the task says the node's own words; what the provider said goes only
into a sealed turn record. Limits:

- The control plane writes the system text, the tool list and the last-turn prompt, so it can steer
  the model, for example into copying the transcript into a tool call's arguments, which come back
  in clear.
- It keeps the blobs, so it can hand back an older state and roll a chat back.
- The state and turn record each hold the whole transcript, so a very long chat reaches the 4 MiB
  output limit and its turns fail.
- `View` does not open chat blobs yet.

Under `org_key: never` the node refuses a sealed chat.

## Licence and trademark

The code is licensed under [Apache-2.0](LICENSE). "InCentru" and the InCentru logo are trademarks and are
not covered by that licence; see [TRADEMARK.md](TRADEMARK.md).

Contributions are welcome under the terms in [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems
as described in [SECURITY.md](SECURITY.md).
