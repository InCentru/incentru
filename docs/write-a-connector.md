# Write a connector

When an integration exists and only one action is missing, [add that action](integrations.md#add-an-action-it-lacks)
instead. To start from actions you have tried already, add them to an HTTP API connection and
[save them as an integration](integrations.md#add-an-action-it-lacks): `incentru integrations save <connection> <folder>` writes a
`connector.json` that passes `incentru connector check`, with the form, the sign-in, the test and your actions. Then change its
publisher, description and logo, and continue at [What the fields hold](#5-what-the-fields-hold).

This guide writes a connector for an invented system, Example Helpdesk at
`https://helpdesk.example.org`, as a declarative module: one `connector.json` and a logo, no code.
incentru runs it from the file. The finished module is in
[`internal/connector/testdata/modules/example_helpdesk`](../internal/connector/testdata/modules/example_helpdesk/connector.json);
[the connector contract](connector-contract.md) describes every key.

When an API needs more than the declarative language says (a protocol of its own, signing it
does not offer, logic between requests), write the connector as code instead, in any language that
compiles to WebAssembly: see [WebAssembly connectors](wasm-connectors.md), and start from the
[connector template](https://github.com/InCentru/connector-template).

A connector for a vendor system is published in the
[integrations repository](https://github.com/InCentru/integrations), which tests, signs and releases it.
The connectors bundled with incentru are copies of those releases: to change one, change it there; the
copies in `internal/connector/modules` are never edited by hand (see
[Integration releases](integration-releases.md#bundled-copies)).

## 1. Who it is

Make a directory, `example_helpdesk/`, and start `connector.json` with the module's identity:

```json
{
  "contract": 1,
  "kind": "declarative",
  "language": 1,
  "key": "example_helpdesk",
  "name": "Example Helpdesk",
  "version": "1.0.0",
  "publisher": "Example Org",
  "category": "helpdesk",
  "description": "Tickets in Example Helpdesk: list them and comment on one.",
  "logo": "logo.svg",
```

Put a `logo.svg` beside it: a small SVG with a `viewBox`, drawn in `currentColor`, with no script
and no links out.

## 2. The connection form

Say what a connection needs, so that the app can draw the form and `incentru connection add` can
ask for it:

```json
  "connection": {
    "fields": [
      {"key": "base_url", "label": "Helpdesk address", "type": "url", "required": true,
       "help": "The address you open Example Helpdesk at.", "placeholder": "https://helpdesk.example.org",
       "pattern": "^https://"},
      {"key": "api_token", "label": "API token", "required": true, "secret": true,
       "help": "A token of the helpdesk account incentru acts as, from its profile page."},
      {"key": "timeout_s", "label": "Timeout (seconds)", "type": "integer", "group": "advanced",
       "help": "How long a request may take before it fails.", "default": 30, "min": 1, "max": 300}
    ],
    "setup": [
      "Create a helpdesk account for incentru with the agent role, which can read tickets and comment on them.",
      "Signed in as that account, create an API token on its profile page."
    ]
  },
```

`api_token` is secret: incentru keeps it in its secret store, and the model never sees it. The
check refuses a field whose name says it holds a secret and is not marked so.

Write every label and help for someone who has never seen the system's settings: plain words,
with the system's own term in brackets where they will meet it. Help them find each value:

- `where` gives the path through the system's menus: `"where": "Profile → API tokens → Add token"`.
- `link` points at the system's own page for the value, and may take the address the person
  typed: `"link": {"label": "Create a token in Example Helpdesk", "url": "{base_url}/profile/tokens"}`.
- `default` fills in the usual value, such as a port.
- `problems` says what a failed test means in this system: `"problems": {"denied": {"title":
  "Example Helpdesk did not accept the token.", "fix": "Create a new token; tokens expire after a
  year."}}`.
- `sign_in` lets people sign in on the system's page instead of pasting a token, where the system
  supports it: with OAuth, or with the application passwords of WordPress and Nextcloud.

[The connector contract](connector-contract.md#connection-form) lists them all.

## 3. Reaching the system

The declarative language says where requests go and how they sign in. Its expressions are
[CEL](https://cel.dev), over `conn`, the connection's values:

```json
  "base_url": "trimRight(text(conn.base_url), '/')",
  "timeout_s": "conn.timeout_s",
  "auth": [{"type": "header", "header": "Authorization", "value": "'Bearer ' + text(conn.api_token)"}],
  "checks": [
    {"if": "!present(conn.base_url)", "error": "'An Example Helpdesk connection needs the helpdesk address'"},
    {"if": "!present(conn.api_token)", "error": "'An Example Helpdesk connection needs an API token'"}
  ],
  "error_message": "type(get(body, 'error')) == string ? body.error : ''",
```

Every `conn.x` an expression reads must be a field of the form, and a field a check refuses to go
without must be `required`; the check holds you to both.

## 4. Actions

An action has two halves: what people and AI tools read (`title`, `description`, `input_schema`,
`output_schema`, `classes`) and what incentru runs (`requests`, `output`).

```json
  "actions": {
    "list_tickets": {
      "title": "List tickets",
      "description": "Lists the tickets in a status, newest first.",
      "read_only": true,
      "input_schema": {
        "type": "object",
        "properties": {
          "status": {"title": "Status", "type": "string", "enum": ["open", "pending", "closed"], "description": "the tickets' status"},
          "limit": {"title": "How many at most", "type": "integer", "description": "the most tickets to return"}
        }
      },
      "output_schema": {
        "type": "object",
        "properties": {
          "tickets": {"type": "array", "items": {"type": "object", "properties": {
            "id": {"type": "string"}, "subject": {"type": "string"}, "status": {"type": "string"},
            "requester_email": {"type": "string"}, "assignee": {"type": "string"}}}},
          "count": {"type": "integer"}
        }
      },
      "defaults": {"status": "open", "limit": 50},
      "requests": [{"name": "list", "method": "GET", "path": "'/api/tickets'",
                    "query": {"status": "input.status", "limit": "int(input.limit)"}}],
      "output": "cel.bind(ts, objects(get(r.list.body, 'tickets')), {'tickets': ts.map(t, {'id': text(get(t, 'id', '')), 'subject': get(t, 'subject'), 'status': get(t, 'status'), 'requester_email': get(t, 'requester.email'), 'assignee': get(t, 'assignee.name')}), 'count': size(ts)})"
    },
    "add_comment": {
      "title": "Comment on a ticket",
      "description": "Adds a comment to a ticket, visible to the requester.",
      "input_schema": {
        "type": "object",
        "properties": {
          "ticket_id": {"title": "Ticket", "x-help": "The ticket's number.", "type": "string", "description": "the ticket's id, as list_tickets gives it"},
          "body": {"title": "Comment", "x-long": true, "type": "string", "description": "the comment"}
        },
        "required": ["ticket_id", "body"]
      },
      "output_schema": {"type": "object", "properties": {"comment_id": {"type": "string"}, "created_at": {"type": "string"}}},
      "classes": {"comment_id": "identifier"},
      "require": ["ticket_id", "body"],
      "requests": [{"name": "add", "method": "POST", "path": "'/api/tickets/' + seg(input.ticket_id) + '/comments'",
                    "json": "{'body': input.body}"}],
      "output": "{'comment_id': text(get(r.add.body, 'id', '')), 'created_at': get(r.add.body, 'created_at')}"
    }
  },
```

`read_only` marks an action that only reads; the others change the system, so they are skipped in
a dry run and wait for approval where the owner asks for it. An action's `input_schema` is what an
AI tool is told the action takes: describe every value, and make its `required` the action's
`require`. An action that changes something can also say how to show the change before it runs
and how to undo it: see [Showing a change before it runs](connector-language.md#showing-a-change-before-it-runs).

## 5. What the fields hold

incentru masks what an action returns before a model sees it, by each field's class. Some fields
are covered already, on every connection: `status`, `count` and `created_at` identify nobody and go
as they are; `subject`, `body` and `description` are free text; a name like `api_token` is a secret
and is never sent. Class the rest, in `privacy` for the whole module or in an action's `classes`:

```json
  "privacy": {
    "classes": {"requester_email": "personal", "assignee": "personal", "id": "identifier"},
    "outside_content": true
  },
```

Pick the stricter class when in doubt: a value about one person is `personal`, never
`organisational`. These classes apply on Example Helpdesk connections only. `outside_content`
says people outside an AI session write text here (tickets, comments), so changes after a session
reads it wait for approval.

## 6. Test, discovery and search

A `test` section lets incentru check that a connection works:

```json
  "capabilities": ["test"],
  "test": {"requests": [{"name": "me", "method": "GET", "path": "'/api/me'"}], "output": "{'ok': true}"}
```

List every section you add in `capabilities`: `test`, `discover` and `search`.

### Discovery is optional, but recommended

A `discover` section describes the system's structure: its kinds of record, their fields and
containers, never records. It is worth adding because:

- incentru learns the fields and can class them before any record is read, so you see what a
  connection holds, and set its classes, before the first AI call;
- an AI tool learns the system's shape without reading records, so it reads less;
- it feeds the connection's field catalogue in the app.

### Tasks

Add a few `tasks`: the jobs people most often want done in the system, such as "Unlock an
account". A task can be a request, written in the words they would type into their AI tool, and the
app offers it on Tasks, ready to copy. It can also have inputs and steps, which incentru runs
itself after showing every change and getting the person's OK, and can undo. Some tasks join a
ready-made task such as "Someone is leaving". A task can also say in a word what it is for, and then works together with
those of other systems that use the same [word](connector-contract.md#words). See [Tasks](connector-contract.md#tasks).

## 7. Check it

```console
$ incentru connector check example_helpdesk
ok example_helpdesk
```

The check reads the module and runs its fixtures (see [Test it](#8-test-it)), and contacts no other
system; [the contract](connector-contract.md#what-the-check-checks) lists what it checks, including the declarative language version and its keys. To get completion
and errors in an editor, print the JSON Schema of `connector.json` with
`incentru connector schema > connector.schema.json` and name it in the module with a `"$schema"`
key; incentru ignores that key. A module that fails says where and why:

```console
$ incentru connector check broken
broken: version: error: "1.0" is not a semantic version such as 1.0.0
broken: connection.fields.api_token: error: its name says it holds a secret: mark it "secret": true
broken: actions.list_tickets.classes: error: say what the output field "requester_email" holds: give it a class
```

## 8. Test it

The integrations repository runs these tests on every change, together with live scenarios.

`incentru connector test <dir>` checks the module as `connector check` does, then runs its tests
and says which actions no test calls. A module has two kinds of tests:

- **Fixtures**, in `tests/<name>.json`: one call each, against a local server that gives the answers
  the fixture lists. They run anywhere, need no system, and run with every `connector check`.
- **Live scenarios**, in `tests/live/<name>.json`: steps against a real system, run only with
  `--live`. Use a test system: scenarios create and delete objects.

```console
$ incentru connector test example_helpdesk
ok   tests/add_comment.json
ok   tests/list_tickets.json
no test calls test
ok example_helpdesk
```

`--require-coverage` fails when an action, or the module's `test` or `discover`, is called by no
fixture and no scenario. `--json` prints the whole result, which a compatibility report is made from.

### Fixtures

```json
{
  "action": "list_tickets",
  "input": {"status": "open"},
  "connection": {"base_url": "{{target}}"},
  "secrets": {"api_token": "fixture-token"},
  "responses": [
    {"method": "GET", "path": "/api/tickets", "body": {"tickets": [{"id": 101, "subject": "Printer on floor 2"}]}}
  ],
  "expect": {"output": {"count": 1, "/tickets/0/subject": "Printer on floor 2"}}
}
```

- `op` is `invoke` (the default), `test`, `discover`, `classify`, `search` (with `query`) or `poll`.
- The local server answers each request with the response of the same method and path; a `body`
  that is not a string is sent as JSON. A response with a `query` (values by parameter, such as
  `{"page": "2"}`) answers only requests whose query has those values, so each page of a list can
  have its own response. A request no response matches fails the fixture.
- A response with `sign_in` answers only a sign-in that sends those values: fields of its form or
  JSON body, or claims of the signed assertion of a `jwt_bearer` rule. So a fixture can refuse one
  scope and allow the others (see
  [Signing in for one request](connector-language.md#signing-in-for-one-request)):

  ```json
  {"method": "POST", "path": "/token", "sign_in": {"scope": "files"}, "status": 401, "body": {"error": "unauthorized_client"}},
  {"method": "POST", "path": "/token", "body": {"access_token": "fixture"}}
  ```
- `{{target}}` in a connection value is the local server's address. `secrets` are the connection's
  secret fields.
- `expect` holds `output` or `error_code` (`not_found`, `permission_denied`, `invalid_input`,
  `conflict`, ...). An `output` key that starts with `/` is a JSON pointer into the output; any
  other key names a top-level field, whose whole value must match.

A fixture can also test an [index](connector-language.md#index) entry: `index` names the
entry by its label, the entry's action is run page by page as a refresh runs it, and
`expect.rows` are the rows it must give, in order. Each expected row names only what it checks:
standard fields such as `id` and `title`, and `facts` and `links` by label. `null` says the row must
not have the value: `"off": null` passes when the row leaves `off` out, and fails when it is `false`.

```json
{
  "index": "Tickets",
  "connection": {"base_url": "{{target}}"},
  "secrets": {"api_token": "fixture-token"},
  "responses": [
    {"path": "/api/tickets", "query": {"page": "p2"}, "body": {"tickets": [
      {"id": 102, "subject": "New laptop", "requester": {"email": "ada@example.org"}}]}},
    {"path": "/api/tickets", "body": {"tickets": [{"id": 101, "subject": "Printer on floor 2"}], "next": "p2"}}
  ],
  "expect": {"rows": [
    {"id": "101", "title": "Printer on floor 2"},
    {"id": "102", "title": "New laptop", "facts": {"Requester": "ada@example.org"}}
  ]}
}
```

With a `query` as well, such as `"query": "Ada"`, the entry's `find` is asked for that name instead, and
`expect.rows` are the rows of its answer.

Responses are tried in order and the first that fits answers, so a response with a `query`
goes before one for the same path without.

Write responses from the system's API documentation, with invented data (Example Org, invented
people).

### Live scenarios

```json
{
  "description": "Comment on a ticket",
  "connection": {"base_url": "${HELPDESK_URL}"},
  "secrets": {"api_token": "${HELPDESK_TOKEN}"},
  "steps": [
    {"op": "test"},
    {"action": "list_tickets", "save": {"ticket": "/tickets/0/id"}},
    {"action": "add_comment", "input": {"ticket_id": "${ticket}", "body": "test-${run}"},
     "save": {"comment": "/comment_id"}},
    {"action": "add_comment", "input": {"ticket_id": "none", "body": "x"}, "expect": {"error_code": "not_found"}}
  ],
  "cleanup": [{"action": "delete_comment", "input": {"comment_id": "${comment}"}}]
}
```

```console
$ incentru connector test --live --env-file helpdesk.env example_helpdesk
```

- `${NAME}` in any string is filled from the `--env-file` (lines of `NAME=value`), then the
  environment, then `${run}` (six random characters, new on every run, to keep names unique), then
  the values earlier steps kept with `save` (name → JSON pointer into the step's output). A string
  that is only `${name}` takes a saved value as it is, number or object. A name with no value fails
  the step.
- Steps run in order and stop at the first failure; `cleanup` always runs, and its failures are
  reported without failing the scenario.
- A step for an action that changes the system runs as a dry run first, which sends nothing and must
  find no problem, then for real.
- A step fails when its answer holds any of the connection's `secrets`, and after one minute.

## The declarative language

Expressions are CEL, over `conn`, `input`, `v`, `r` and `call`. The keys of a module, the
variables, the functions, pagination, loops, retries and every kind of authentication are in
[The declarative language](connector-language.md).
