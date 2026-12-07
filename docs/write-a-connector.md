# Write a connector

This guide writes a connector for an invented system, Example Helpdesk at
`https://helpdesk.example.org`, as a declarative module: one `connector.json` and a logo, no code.
incentru runs it from the file. The finished module is in
[`internal/connector/testdata/modules/example_helpdesk`](../internal/connector/testdata/modules/example_helpdesk/connector.json);
[the connector contract](connector-contract.md) describes every key.

When an API needs more than the declarative language says (a protocol of its own, signing it
does not offer, logic between requests), write the connector as code instead, in any language that
compiles to WebAssembly: see [WebAssembly connectors](wasm-connectors.md).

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

Say what a connection needs, so that the Client can draw the form and `incentru connection add` can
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
          "status": {"type": "string", "enum": ["open", "pending", "closed"], "description": "the tickets' status"},
          "limit": {"type": "integer", "description": "the most tickets to return"}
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
          "ticket_id": {"type": "string", "description": "the ticket's id, as list_tickets gives it"},
          "body": {"type": "string", "description": "the comment"}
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
`require`.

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
- it feeds the connection's field catalogue in the Client.

## 7. Check it

```console
$ incentru connector check example_helpdesk
ok example_helpdesk
```

The check reads the module and runs nothing; [the contract](connector-contract.md#what-the-check-checks)
lists what it checks, including the declarative language version and its keys. To get completion
and errors in an editor, print the JSON Schema of `connector.json` with
`incentru connector schema > connector.schema.json` and name it in the module with a `"$schema"`
key; incentru ignores that key. A module that fails says where and why:

```console
$ incentru connector check broken
broken: version: error: "1.0" is not a semantic version such as 1.0.0
broken: connection.fields.api_token: error: its name says it holds a secret: mark it "secret": true
broken: actions.list_tickets.classes: error: say what the output field "requester_email" holds: give it a class
```

## The declarative language

Expressions are CEL, over `conn`, `input`, `v`, `r` and `call`. The keys of a module, the
variables, the functions, pagination, loops, retries and every kind of authentication are in
[The declarative language](connector-language.md).
