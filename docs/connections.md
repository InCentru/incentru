# Connections

How incentru keeps connections on one machine without InCentru Cloud, and where it stores its local state.

## Local state

The node keeps its identity and keys in `/var/lib/incentru`, on macOS in
`/Library/Application Support/incentru` (or the directory given with `--state-dir` or
`INCENTRU_STATE_DIR`). Run by a user other than root or the service's, it uses `incentru` in the user's
config directory instead (`~/.config/incentru` on Linux, `~/Library/Application Support/incentru` on
macOS). Protect that directory like any other credential store.

It also holds `activity.log`, `client.json` (the port a running app listens on, so links from AI
tools point at it), `find.json` (the port on which AI sessions share one index; see
[Security model](security-model.md)) and `reveal/` (what the app shows with real values; see
[Reveals](client.md#reveals)).
`activity.log.lock` and `lock-refusals.jsonl.lock` are empty files that let one process at a time
add to those records.

## On its own, without InCentru Cloud

A node works alone: it keeps its connections, their secrets and its settings itself.

```sh
incentru connection add http --name crm --set base_url=https://crm.example.test --secret api_key
incentru connection test crm
incentru connection list
incentru settings masking --level layout --exception email=standin@crm
incentru settings masking --exception note=record   # a ticket's note with its own people hidden
incentru up        # with no setup key and no enrolment: runs on its own
```

A website needs only its address: `incentru connection add website --name example-org --set
addresses=example.org`. See [Website checks](website-checks.md). Spreadsheets, file storage and
mailboxes have pages of their own: [Spreadsheets](spreadsheets.md), [File storage](file-storage.md)
and [Mailboxes](mailboxes.md).

- On a terminal, `incentru connection add` with nothing else asks for the connector, the name and
  each field the connector needs (secrets without echo), then tests the connection.
- Elsewhere (a script, a pipe), `connection add` refuses a connection without the fields its
  connector needs and names them. `incentru connection fields <connector>` lists a connector's fields,
  which of them it needs and which are secrets.
- `--set field=value` gives text and `--json field=<json>` any JSON value. A secret-shaped field (a
  password, a token, a key) must be given with `--secret field`, typed without echo or read from
  standard input one line per field, or `--secret-file field=path`, so that it stays out of shell
  history.
- Secrets are encrypted in `local.json` under a key only this node holds, `local.key` (owner-only, created
  with the first secret). A copy of `local.json` alone opens nothing. A local secret opens only on this
  node's own runs, never in a task from InCentru Cloud.
- `connection show` never shows a secret; `connection test` runs the connector's test under the same
  locks as `up`.
- `settings masking` sets what the node hands to a model, never looser than `masking_floor`.
- Enrolling keeps the local connections and settings. Nothing is imported to InCentru Cloud until
  the owner chooses which, in the app (run `incentru`; it asks right after joining) or
  with `incentru connection import (--all | <name>...)` (`--decline` keeps them local only;
  `--personal=false` says they use a service account rather than your own credentials). `up` then
  opens each chosen secret with the local key, encrypts it to the node's own key and sends it;
  InCentru Cloud hands it back to this node, which encrypts it under the org key. So the secret never
  leaves the node in clear. A node locked `org_key: never` or tagged `local` cannot import.
  `connection list` and `status` show how each stands; an imported connection's local copy keeps
  working but can no longer be changed (change it in the organisation). Answers are kept in
  `imports.json`. While enrolled, InCentru Cloud's masking settings take the place of the local
  ones.

## Many websites, and clients

`incentru connection add-many <file>` adds a website for each row of a list or a spreadsheet.
`connection add` and `connection set` take `--client <name>`, and `connection list --client <name>`
shows one client's. See [Clients](clients.md).

## Field catalogue

For each connection the node keeps a list of every field it can return, in `field-classes.json` in
the state directory. The fields come from the system's schema, the connector module, the
connection's own settings (the fields an OpenAPI document given with `--openapi` describes, with
their type and description) and the names of fields seen in results (names only). The list says
what each field holds and what decided it; see [Masking](masking.md#what-a-field-holds).

`incentru connection catalogue <name>` prints the list as a table with the columns FIELD, HOLDS,
DECIDED BY, PLACEHOLDER and WHY. `--json` prints a list of objects with `field`, `class`, `source`,
`why`, `kind`, `type`, `description`, `new`, `suggest` and `evidence` (each source's class and why,
strongest first). `--refresh` reads the system's schema first, by testing the connection. Like
every command, it takes `--state-dir`.

## Outside content

A connection can be marked as holding outside content: text that people outside an AI session can
write, such as tickets, issues, comments, articles, chat messages and mail. These connectors mark
their connections this way by default: zendesk, freshdesk, servicenow, jira, redmine, gitlab,
github, gitea, confluence, slack, discord, mattermost, matrix, microsoft_teams, pagerduty and
nextcloud. The others (ldap, http, sql, smtp and the rest) do not, so mark an http connection to a
helpdesk yourself.

- `incentru connection add|set <name> --outside-content` marks a connection,
  `--outside-content=false` unmarks it and `--outside-content=default` goes back to the connector's
  default. `incentru connection show <name>` prints `outside_content` (`true` or `false`, the value
  in force) and `outside_content_default` (`true` when the value is the connector's default).
- In the app, the connection's Settings has a "Holds outside content" checkbox.
- A connection brought in from an organisation cannot be changed here; its connector's default
  applies.
- The `connections` tool that AI tools call lists `"outside_content": true` on such connections.

Once an `incentru mcp` session reads free text from such a connection as written (rule `real` or
`record`) or as a summary, every change in that session waits for your approval in the app, even
with the `approve_changes` lock off. Free text held back as its placeholder does not count, because
the model never reads it. Reads and dry runs run at once. The hold lasts for that `incentru mcp`
process. If the change cannot be kept for approval on this machine, it is refused. See
"Instructions inside the data" in
[the security model](security-model.md#what-incentru-does-not-protect-against) for what this covers
and what it does not.
