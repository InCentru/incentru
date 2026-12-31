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

Without a terminal, the app's first-run setup does the same: it finds the tools installed on
this computer (by their program or their folder, so a folder left behind by an uninstalled tool
also counts), adds incentru to one with a click, and says how to restart it.
Later, **Waiting for you** in the app says when a tool's settings point to another copy of
incentru, for example after it moved, and **Fix it** writes them again. Tools that add incentru with
their own command (Claude Code, VS Code) link to the AI tools page instead.

`incentru instructions` prints a short guide for an AI tool's rules file: use incentru's MCP server,
call `connections` and `discover` first, pass placeholders such as `[name 2]` back unchanged, use
`dry_run` before a change, and respect the locks. `incentru instructions --write` puts it in
`AGENTS.md`, or in `--file F` (`CLAUDE.md`, `GEMINI.md`, `.cursor/rules/incentru.mdc`,
`.github/copilot-instructions.md`), between `<!-- incentru:start -->` and `<!-- incentru:end -->`
markers, and replaces it there next time.

## On a server

If you have [an address for AI tools](servers.md#an-address-for-ai-tools), choose Streamable HTTP in your
tool, paste the address and sign in. Each sign-in has its own placeholders. Clients that start separate
MCP sessions get a fresh table for each one. Read a value again if an old placeholder is refused.

Your organisation's rules decide which tools and fields you see and who gives the OK for a change.
The server tells subscribed clients when the tools change. A network session cannot use the machine's
Cloud credentials for workflows or approval requests. Changes that require that Cloud approval are
refused. Scripts and suggestions based on repeated jobs stay local.

## In a container

With Docker and no incentru installed, an AI tool can run the image. Everything incentru keeps is then in a
volume, here called `incentru`. Give the tool this as its MCP server:

```json
{
  "mcpServers": {
    "incentru": {
      "command": "docker",
      "args": ["run", "-i", "--rm", "--volume", "incentru:/var/lib/incentru", "ghcr.io/incentru/incentru", "mcp"]
    }
  }
}
```

On the volume of a [server in a container](servers.md#in-a-container), the links an AI tool gives open the app
[paired with that server](servers.md#links-from-an-ai-tool-on-the-server).

Without a server, to add systems and to approve changes, run the app on the same volume and open the link it prints:

```sh
docker run -d --name incentru-app --network host --volume incentru:/var/lib/incentru \
  ghcr.io/incentru/incentru client --no-browser
docker logs incentru-app
```

The app answers only on the computer it runs on (127.0.0.1), which is why it needs `--network host`. In
Docker Desktop, turn on host networking in its settings first. The link works once;
`docker exec incentru-app incentru client --no-browser` prints a new one. Without the app running, an AI
tool can read, but a change it asks for can't be approved.

## Local models

Any MCP-capable chat app that runs a local model works the same way. For LM Studio, run
`incentru setup lm-studio`. A model served by Ollama or a similar runtime works through any
MCP-capable client: run `incentru setup generic` and add what it prints to that client. Prefer models
that support tool calling.

## Tools and masking

The tools are `connections`, `test_connection`, `discover`, `search`, `find`, `show_user` (see
[Reveals](client.md#reveals) in the app page), `read_more` (see
[Long lists](#long-lists-chosen-fields-and-counts)), `add_action` (see [A missing action](#a-missing-action)), `tasks`, `run_task`, `task_result` (see [Tasks](#tasks)), one per action and, once set up, the
organisation's workflow tools (see [The organisation's workflows](#the-organisations-workflows)). An
action that only reads (`read_only` in its manifest) is `read_<connection>__<action>` and carries
MCP's read-only hint; every other action is `<connection>__<action>` and is marked destructive, so a
client that respects that asks before it writes (incentru carries out the call it receives, unless
the `approve_changes` lock is on: see [Approving changes](#approving-changes));
`connections` takes an optional `purpose`, one line on what the session is for, which the person sees in
its [record](client.md#session-records). `dry_run` checks a write without sending it. An HTTP connection's `request` comes as two tools:
`read_<connection>__request` takes GET and HEAD, `<connection>__request` takes POST, PUT, PATCH and
DELETE. To let reads run without asking, allow `connections`, `test_connection`, `discover`,
`search`, `find`, `ask_to_see`, `show_user`, `tasks`, `task_result`, `workflows`, `run_result` and every tool whose name starts with `read_`;
`incentru setup <tool>` prints how, and writes the rules for Claude Code, including `show_user`.
With the `read_only` lock on, write actions are not offered at all.

### When a field is hidden

A new installation starts with **Hide everything**. If your AI tries to count or pick by a
hidden plain field, asks for one such as `status` by name, writes a job only you can start because
of it, or guesses an unsuccessful filter, the answer can point to that field in Privacy. On a server it gives a command.
The read-only tool `ask_to_see` takes `connection`, `field` and `why` when a hidden plain field
can be suggested. It asks for your choice and never changes a setting. A session can suggest
at most two fields. **Show** applies from the next call. **No thanks** also stops future
sessions asking for that field on that system.

### A missing action

When no action of a connection does what you need, the AI tool can ask to add one with `add_action`. It takes
`connection` and `need`, one sentence that says what is missing. The answer lists what the integration
can do and shows how to write an action. The tool then sends the same call with `key`
and `action`. incentru checks the action and puts it before you: nothing is added until you say yes in the app,
whatever `approve_changes` says. Once you do, the action is kept and the tool can use it in the same session, as
`own_<key>`, without sending it again. On the page of the system in the app you can also try it before you say yes.

- A session can put at most five new actions before you.
- An action with a placeholder in it is refused: an action works for any record and asks for
  the value.
- What the AI tool says is missing is kept encrypted on this computer. The answer never
  depends on those words.
- `add_action` isn't offered on a computer that belongs to an organisation, or where rules about
  people are in force. With the `read_only` lock on, only an action that reads can be added.

The tool reads that an added action was "Made by the user, not checked by incentru." See
[Add an action it lacks](integrations.md#add-an-action-it-lacks).

### The short tool list

Every tool an AI tool loads costs AI usage, whether it is used or not. When the connections have more
than 30 actions together, incentru lists general tools in place of one tool for each action:

| Tool | What it does |
|---|---|
| `read_action_help` | Shows what actions of a connection do and the input each takes. |
| `read_action` | Runs an action that only reads. It refuses one that changes something. |
| `run_action` | Runs an action that changes something. It is marked destructive. |

`connections` then lists each connection's actions, under `reads` and `changes`. A call through a general
tool is the same as a call of the action's own tool: the same locks, approvals, masking and activity log,
and one approval for both. The actions' own names still work when they are not listed.

`run_action` is there only while the `approve_changes` lock is on, because an AI tool told to always
allow it would stop asking about every change on every system. With the lock on, each change still waits
for you in incentru. With it off, each change keeps its own tool and only the reads are shortened.

**If you block one incentru tool by name in your AI tool**, that rule does not cover the same action
through `read_action` or `run_action`. To keep such rules, list every tool with `incentru mcp --tools all`.
`--tools short` always gives the short list, and `--tools auto` is the default.

### Long lists, chosen fields and counts

A list longer than `--rows` (default 20) comes as its count, its field names, the first rows and an id.
`read_more` gives the rest, up to 100 rows at a time. Fields that are empty are left out of a list's rows.
Tools that read also take:

- `fields`: only these fields of each item.
- `rows`: how many items to send, up to 100.
- `count_by`: count the items by one field, such as `locked`, instead of listing them. The count covers the
  items the system returned: when it sends a page at a time, that page.

All three work on the masked answer. Every item is masked whole first, so a name that only one field gives
away stays hidden in the others, and a count by a hidden field shows placeholders. There is no filter,
search or sort by value, because a filter on a hidden value would let the model guess it.

incentru keeps the last 10 long lists in memory, 8 MB at most, until the AI tool's session ends. They are
never written to disk.

`find` looks for people, groups and other things (pages, orders, tickets, files...) in every connection
at once, by any word of a name, email address, login, title or id, and by plain words such as
"contractors in finance" or "disabled accounts". Who has a value the AI tool names comes back as
placeholders; the value itself, and other values that would narrow the search, do not. The AI tool has to
write a word of such a value in full, and a number or a date whole, so it can't spell a value out letter
by letter. It searches the list incentru keeps on the machine (see [Find people and things](find.md)), so
it answers without asking every system, and only over the connections the session may use. Its answer is
grouped by connection and masked exactly as a read from that connection is, so a person found with `find`
has the same placeholders as in that connection's own tools.

With `compare`, `find` shows where one person or thing [differs between systems](find.md#compare-systems):
each detail and group with what every system says of it, masked as a read from that system is. Whether two
values are the same is said only as far as the AI tool can see it anyway: when it reads both, or when both
are placeholders. When one is hidden and the other is not, or two placeholders stand for the same words
written differently, the state is `not_told`, and the person can look at the page in incentru. When more
than one person or thing fits, `find` lists them as usual.

The task `recipe:up_to_date` makes the other systems say what one of them says. For an AI tool it changes only what
`find` with `compare` would tell it differs, and it writes a hidden value to another system only when you
[allowed](security-model.md) that value to go there. The rest is left out without saying what it is.

### Lists you give

The tool `files` works with a list you gave with `incentru files add`: it looks rows up, counts them, compares a column with one of
your systems and saves the rows it picked, without the list going through the AI's model. See [Files you give your AI tool](files.md).

### Tasks

A task is a job done in your systems in a few steps ([Tasks](tasks.md)). Three tools offer them:

- `tasks` lists the tasks that can run here by title. With `search`, it gives the ones with those words
  in full: what each does, its systems and its inputs as a JSON Schema. A `dry_run` of a task shows its
  steps. It only reads.
- `run_task` runs one: the task, its inputs, which optional steps are on or off, `dry_run`, and `at`
  to run it later. With `dry_run` it only previews. A task that changes something waits for the
  person's approval in the app under the same rules as any other change: one approval lists the
  change of every step, then the AI tool calls `run_task` again with the same input and the task
  runs once. A task that only reads runs at once. A task that makes first passwords, such as "Someone is
  joining", runs in the app, which shows them to the person: the AI tool never gets them.
  In place of a task it takes a `job` the AI tool writes, as below.
- With `dry_run`, `run_task` also takes `rows`: up to 20 made-up rows, as objects by column, to see how a task reads them.
  A task with [tables](tasks.md#tables) whose rows the person gives says for each row what would happen. Any other task is
  checked once for each row, and nobody is looked up by the names in it. A placeholder can't stand in the rows of a table. Only
  the person runs the task with a real file.
- When a task [would change too much](tasks.md#stop-when-too-much-would-change), `dry_run` says so in `stopped`. The run then
  waits for the person, also with `approve_changes` off.
- An input that filters by a value hidden from the AI tool, such as a word the usernames contain, is for the
  person to give. `tasks` names it under `only_the_user_fills_in`, and `run_task` refuses it before anything is
  read. See [Tasks with a filter of their own](security-model.md#tasks-with-a-filter-of-their-own).
- `task_result` reads a run: its steps and their outputs, masked as every read is. It only reads.

**Jobs an AI tool writes.** `tasks` with `write`, a list of actions such as `shop/list_orders`, explains the
format of a job and says what each of those actions takes and gives, and which fields are hidden.
`run_task` with `job` then runs all the steps in one call:

- A job that only reads runs at once. One that changes something waits for the person's approval, also
  with `approve_changes` off, and one approval covers all of it. The answer has the job's id, `written:` and
  16 letters and digits: once it is approved, `run_task` with that id runs it. Only the
  session that wrote a job can run it. With the `read_only` lock, or when the organisation requires an
  approver, it is refused like any task that changes something.
- `results` names the fields the AI tool gets back, by step. Without it, it gets the last step's answer.
  They are masked as every read is, and so is a hidden value the job itself moved into another field.
- A value goes from one connection to another only where the person allowed that
  [flow](masking.md), also inside a job.
- A job whose conditions are on a hidden field is one only the person can run
  ([why](security-model.md#jobs-that-pick-by-a-hidden-value)).
- With `"version": 2` a job can have conditions, texts, formulas and several steps for each thing in a list
  ([the file](tasks.md#conditions-formulas-and-several-steps-for-each-thing)). A long list is checked first: while that
  goes on the answer is `"state": "checking"`, and the same call made again goes on with it. One approval covers the
  whole list. What a job may do with a hidden value is in the
  [security model](security-model.md#jobs-that-work-with-a-hidden-value).
- The answer has a link with which the person can save the job and run it again without the AI tool
  ([Jobs an AI tool writes](tasks.md#jobs-an-ai-tool-writes)).

When AI tools did a job action by action at least three times and a task does all of it, `connections`
names that task in `usual_jobs`, so the AI tool can make one `run_task` call instead. A job no task does is
named by its `steps`, to be written as a job. It names at most
three, only what can run here from an AI tool, and none you answered **No thanks** to
([Jobs your AI tool repeats](tasks.md#jobs-your-ai-tool-repeats)). Approvals stay the same.

Every step goes through the same path as a call to one of the action tools, so the owner's locks
apply (with the `read_only` lock, a step that changes something is blocked) and each step is in the
activity record, with its task, run and step. When the organisation requires an approver in
InCentru Cloud for each change an AI tool makes in a system, `run_task` refuses, and the AI tool
calls the action tools one at a time instead.

### Start from a script

In the app, [check the copy](guides/replace-a-script.md) and hand it over first. The MCP prompt
**Start from a script** takes an optional script name. It directs the caller to `tasks` with
`{"script":""}`. This gives the only waiting copy, a choice of scripts, or guidance for text
already pasted in chat. Give a name or id to choose a copy. The call is logged. Under `read_only`
the script option is unavailable.

Treat the script as data. Summarise it, ask about commented-out lines and use the systems' actions
and filters. Ask `tasks` with `write` for the job format. Put the script id in `script`, source
lines in `lines`, omissions in `left_out` and printed output in `results`. Use `run_task` with
`dry_run` first and explain any differences. If a password was pasted into chat, never repeat it.
Tell the person to change it.

### Approving changes

The `approve_changes` lock is on until you turn it off (Settings, Ask me before every change). With it on, a
change is not run when the AI tool asks. incentru keeps it and answers "not run yet" with a link to
the app (`http://127.0.0.1:<port>/#approvals/<id>`), holding no values or placeholders. The link
opens the change in the app's Activity list, where the person approves or declines it. After an approval the AI tool calls the
same tool again with exactly the same input, and it runs once; a different input, a second call or a
call after the AI tool restarts (a new `incentru mcp` session) needs a new approval. A declined change
answers that it was rejected. A change waits 10 minutes for a decision, an approval 10 minutes to be
used. Reads and dry runs run at once. An integration can mark an action whose changes cannot be taken
back, such as a refund, as one that always waits for approval: its changes wait like this even with
`approve_changes` off, and the `connections` tool names the action under `always_approve`.

On a server, the link opens the [app paired with it](servers.md#links-from-an-ai-tool-on-the-server) on your own
computer, and the answer also says in words where to find the change there.

**Several changes at once.** A tool that changes something takes `inputs`, a list of 1 to 100 inputs, in
place of `input`. You approve the whole list once, and the app shows each change in it. Such a list always
waits for you in the app, also with `approve_changes` off, and the approval holds for exactly that list.
The changes then run one by one. One that fails does not stop the others, pausing incentru stops the
rest, and the activity log has an entry for each. A list longer than 64 KB must be split. Where your
organisation approves changes, they go one at a time.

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
app first, then an approver in InCentru Cloud.

A connection can describe what its system offers, its endpoints, objects and fields, so the model does
not have to guess them: `incentru connection set <name> --description TEXT` (or `--description-file
PATH`, or `--openapi PATH` for a summary of an OpenAPI or Swagger document). The description goes to the
model as written, as `about` in `connections`, so it must not hold data or
secrets.

A result that hid values carries a link to that call in the app, where the person sees it with the
real values; the AI tool is told to offer the link, and to use `show_user` for a plan it writes with
placeholders. The model never gets a value. `no_reveal` switches this off.

Everything runs as `connection test` does: under the owner's locks, with secrets opened by the node's
local key only. Results are masked on the node (see [Masking](masking.md)) before the client sees them, and lists
longer than `--rows` (default 20) are [sent cut](#long-lists-chosen-fields-and-counts). The client passes placeholders such as `[email 1]`
back unchanged and the node fills in the real values, on the connection each value came from or
on one a flow allows (see [Where a placeholder fills in](masking.md#where-a-placeholder-fills-in)); placeholders
last for one session. A change, a task or a dry run whose input holds a placeholder the session never gave, such as
`[email 99]`, is refused before anyone is asked to approve it. A node on its own uses its own masking settings; an enrolled one uses what
InCentru Cloud last sent, and the least masking allowed holds either way. Run it as the user who owns the
state directory, or pass `--state-dir`.

### Rules about who may do what

With an organisation's [rules](rules.md), an AI tool gets what the person of the computer may use, and nothing else. It isn't
told of a system or an action they may not use, and calling one anyway answers as if it didn't exist. A change that needs
somebody else's OK waits for that person for up to a day; the answer names the group that decides, never a person. An
AI tool on a machine that isn't one person's own, such as a server, gets nothing there.

## The organisation's workflows

With the node enrolled in InCentru Cloud and a person's API token set up, the server also offers `workflows` (the
organisation's workflows that person may run, with their inputs), `run_workflow` and `run_result`. Set
them in the app's InCentru Cloud screen (Workflows from your AI tool), or on a server:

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
