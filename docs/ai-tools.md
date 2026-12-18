# AI tools

How to connect any AI tool or local model to incentru over MCP, and which tools the model gets.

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

Without a terminal, the Client's first-run setup does the same: it finds the tools installed on
this computer (by their program or their folder, so a folder left behind by an uninstalled tool
also counts), adds incentru to one with a click, and says how to restart it.
Later, Health on the Client's Home page notices when a tool's settings point to an older copy of
incentru, for example after it moved, and **Fix it** writes them again. Tools that add incentru with
their own command (Claude Code, VS Code) link to the AI tools page instead.

`incentru instructions` prints a short guide for an AI tool's rules file: use incentru's MCP server,
call `connections` and `discover` first, pass placeholders such as `[name 2]` back unchanged, use
`dry_run` before a change, and respect the locks. `incentru instructions --write` puts it in
`AGENTS.md`, or in `--file F` (`CLAUDE.md`, `GEMINI.md`, `.cursor/rules/incentru.mdc`,
`.github/copilot-instructions.md`), between `<!-- incentru:start -->` and `<!-- incentru:end -->`
markers, and replaces it there next time.

## Local models

Any MCP-capable chat app that runs a local model works the same way. For LM Studio, run
`incentru setup lm-studio`. A model served by Ollama or a similar runtime works through any
MCP-capable client: run `incentru setup generic` and add what it prints to that client. Prefer models
that support tool calling.

## Tools and masking

The tools are `connections`, `test_connection`, `discover`, `search`, `find`, `show_user` (see
[Reveals](client.md#reveals) in the Client page), `tasks`, `run_task`, `task_result` (see [Tasks](#tasks)), one per action and, once set up, the
organisation's workflow tools (see [The organisation's workflows](#the-organisations-workflows)). An
action that only reads (`read_only` in its manifest) is `read_<connection>__<action>` and carries
MCP's read-only hint; every other action is `<connection>__<action>` and is marked destructive, so a
client that respects that asks before it writes (incentru carries out the call it receives, unless
the `approve_changes` lock is on: see [Approving changes](#approving-changes));
`dry_run` checks a write without sending it. An HTTP connection's `request` comes as two tools:
`read_<connection>__request` takes GET and HEAD, `<connection>__request` takes POST, PUT, PATCH and
DELETE. To let reads run without asking, allow `connections`, `test_connection`, `discover`,
`search`, `find`, `show_user`, `tasks`, `task_result`, `workflows`, `run_result` and every tool whose name starts with `read_`;
`incentru setup <tool>` prints how, and writes the rules for Claude Code, including `show_user`.
With the `read_only` lock on, write actions are not offered at all.

`find` looks for people, groups and other things (pages, orders, tickets, files...) in every
connection at once, by any word of a name, email address, login, title or id. It searches the list
incentru keeps on the machine (see [Find people and things](find.md)), so it answers without asking
every system, and only over the connections the session may use. Its answer is grouped by
connection and masked exactly as a read from that connection is, so a person found with `find`
has the same placeholders as in that connection's own tools.

### Tasks

A task is a job done in your systems in a few steps ([Tasks](tasks.md)). Three tools offer them:

- `tasks` lists the tasks that can run here, with each one's inputs as a JSON Schema and its steps.
  It only reads.
- `run_task` runs one: the task, its inputs, which optional steps are on or off, `dry_run`, and `at`
  to run it later. With `dry_run` it only previews. A task that changes something waits for the
  person's approval in the Client under the same rules as any other change: one approval lists the
  change of every step, then the AI tool calls `run_task` again with the same input and the task
  runs once. A task that only reads runs at once.
- `task_result` reads a run: its steps and their outputs, masked as every read is. It only reads.

Every step goes through the same path as a call to one of the action tools, so the owner's locks
apply (with the `read_only` lock, a step that changes something is blocked) and each step is in the
activity record, with its task, run and step. When the organisation requires an approver in
InCentru Cloud for each change an AI tool makes in a system, `run_task` refuses, and the AI tool
calls the action tools one at a time instead.

### Approving changes

The `approve_changes` lock is on until you turn it off (Settings, Ask me before every change). With it on, a
change is not run when the AI tool asks. incentru keeps it and answers "not run yet" with a link to
the Client (`http://127.0.0.1:<port>/#approvals/<id>`), holding no values or placeholders. The link
opens the change in the Client's Activity list, where the person approves or declines it. After an approval the AI tool calls the
same tool again with exactly the same input, and it runs once; a different input, a second call or a
call after the AI tool restarts (a new `incentru mcp` session) needs a new approval. A declined change
answers that it was rejected. A change waits 10 minutes for a decision, an approval 10 minutes to be
used. Reads and dry runs run at once. An integration can mark an action whose changes cannot be taken
back, such as a refund, as one that always waits for approval: its changes wait like this even with
`approve_changes` off, and the `connections` tool lists the action with `"always_approve": true`.

A tool that changes something takes an optional `why`: one sentence of up to 300 characters, with
placeholders as the AI tool got them, saying why the change is needed. The person who approves sees it
with the real values; it is not sent to the system.

### Changes your organisation approves

An organisation in InCentru Cloud can require that changes AI tools make through its nodes wait for an
approver. On an enrolled node, `incentru up` keeps the organisation's rule in the state directory and
`incentru mcp` reads it on every call. A change (every non-read tool and the change half of an HTTP
connection) is then sent to InCentru Cloud and answered "not run yet" with a link to the console,
holding no values or placeholders. Give the person the link. Once an approver approves it, the AI tool
calls the same tool again with exactly the same input, and it runs once; a different input, a second
call or a call after the AI tool restarts (a new `incentru mcp` session) needs a new approval. A
rejected change answers that it was rejected, with the approver's comment; an expired one is asked for
again. Reads, dry runs and connections the organisation exempts run at once, and `run_workflow` keeps
the approvals of the organisation's workflows.

Asking needs the person's API token for InCentru Cloud (see [The organisation's
workflows](#the-organisations-workflows)). Without one, the change tools are left out and a call to one is
refused. A change is also refused, never run, when the rule cannot be read or InCentru Cloud cannot be
reached. With the `approve_changes` lock on as well, both apply: the person approves the change in the
Client first, then an approver in InCentru Cloud.

A connection can describe what its system offers, its endpoints, objects and fields, so the model does
not have to guess them: `incentru connection set <name> --description TEXT` (or `--description-file
PATH`, or `--openapi PATH` for a summary of an OpenAPI or Swagger document). The description goes to the
model as written, in the connection's tools and as `about` in `connections`, so it must not hold data or
secrets.

A result that hid values carries a link to that call in the Client, where the person sees it with the
real values; the AI tool is told to offer the link, and to use `show_user` for a plan it writes with
placeholders. The model never gets a value. `no_reveal` switches this off.

Everything runs as `connection test` does: under the owner's locks, with secrets opened by the node's
local key only. Results are masked on the node (see [Masking](masking.md)) before the client sees them, and lists
longer than `--rows` (default 20) are sent compact. The client passes placeholders such as `[email 1]`
back unchanged and the node fills in the real values, on the connection each value came from or
on one a flow allows (see [Where a placeholder fills in](masking.md#where-a-placeholder-fills-in)); placeholders
last for one session. A node on its own uses its own masking settings; an enrolled one uses what
InCentru Cloud last sent, and the least masking allowed holds either way. Run it as the user who owns the
state directory, or pass `--state-dir`.

## The organisation's workflows

With the node enrolled in InCentru Cloud and a person's API token set up, the server also offers `workflows` (the
organisation's workflows that person may run, with their inputs), `run_workflow` and `run_result`. Set
them in the Client's InCentru Cloud screen (Workflows from your AI tool), or on a server:

```sh
incentru settings workflows --token-stdin < token.txt          # enrolled: its InCentru Cloud
incentru settings workflows --url https://cp.example.com/api --token-stdin
incentru settings workflows --off
```

Create the token on the console's Tokens page; it is encrypted under the node's local key, never shown
again, and runs start as its person; it goes only to the address it was set for, so a new address
needs the token again. Leaving the organisation forgets it. An address other than InCentru Cloud
this node enrolled with is kept to the [egress locks](locks.md), as an action is. `run_workflow`
checks the inputs against the workflow's and, when the organisation encrypts run inputs, encrypts them to
its intake node (`incentru-seal:v1:run-inputs`), so InCentru Cloud never sees them in clear. A
node pinned to the administrators' keys encrypts only to an intake node an administrator admitted, and
otherwise turns the call down and sends nothing (see the
[security model](security-model.md#incentru-cloud-when-enrolled)); on an unpinned node
InCentru Cloud names that node and its key, and the answer says so. When the organisation does not
encrypt run inputs, they go in clear, as from the console, and the answer says so. A workflow without inputs needs no intake
node. A workflow input takes only values the user gives: a workflow runs
elsewhere in the organisation, not on the connection a value came from, so a call whose inputs hold a
placeholder such as `[email 1]` is turned down and the node fills nothing in. It waits up to
`wait_seconds` (default 30, at most 120); `run_result` reads a run later. The run's output and errors
are encrypted under the org key: the running node (`incentru up`, through its control socket) opens only
the values the answer shows, and they are masked before the client sees them. Without a running node
that holds the org key, the answer is the status only. `run_workflow` is marked destructive, and the
`read_only` lock leaves it out.
