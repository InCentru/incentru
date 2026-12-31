# The declarative language

The reference for the language a declarative module is written in. A declarative module is a
`connector.json` and a logo, with no code: the file says how to authenticate, which requests each
action sends and how its output is built from the responses. Expressions are
[CEL](https://cel.dev). `"language": N` names the version the module is written in.
[Write a connector](write-a-connector.md) walks through writing one; [the connector
contract](connector-contract.md) describes the rest of the file.

## Language versions

| Version | What it has |
|---|---|
| 1 | The base language. Auth: `header`, `basic`, `oauth2_client_credentials`, `oauth2_password`, `jwt_bearer`, `error`. Requests with `query`, `headers` and `json`; `checks`, `vars` and `output`; the `test`, `discover`, `classify` and `search` operations. |
| 2 | Language 1, plus pagination, `for_each` loops, the auth types `query`, `oauth2_refresh_token`, `hmac`, `aws_sigv4` and `session`, client certificates (`client_cert`, `client_key`), `form`, raw and `multipart` bodies, XML and text responses, and retries. |
| 3 | Language 2, plus `preview`, `undo` and `undo_note` on actions: how incentru shows a change to a person before it runs; and `always_approve`, for a change that always waits for a person's approval. |
| 4 | Language 3, plus [`translations`](#translations): the module's text in other languages. |
| 5 | Language 4, plus [`index`](#index): the kinds of things the system holds, so incentru can list them on the machine. |
| 6 | Language 5, plus the task keys `description`, `family`, `recipe`, `inputs` and `steps`: jobs done in several steps, with inputs a person fills in, and the `steps` expression variable. See [Tasks](connector-contract.md#tasks). |
| 7 | Language 6, plus [`watches`](connector-contract.md#watches): what is worth telling a person about, which routines look for. |
| 8 | Language 7, plus the task key `fits`: the states of an account a task is for, such as an account that is turned off. See [Tasks](connector-contract.md#tasks). |
| 9 | Language 8, plus `undo` as `{"action": …, "input": {…}}`: an undo whose input is built from what the action returned, such as the id of what it created. |
| 10 | Language 9, plus the action keys `about` and `expert`: where a person finds the action in the app. See [Actions](connector-contract.md#actions). |
| 11 | Language 10, plus what "Someone is joining" needs: the recipe `someone_joining`, the task key `sign_in`, the step keys `admin` and `taken`, inputs of type `new_password`, a group's `admin` in the index and the watch topic `person_joining`. See [Tasks](connector-contract.md#tasks). |
| 12 | Language 11, plus a person's `outside` in the index and the watch topic `left_with_access`. |
| 13 | Language 12, plus the `sign_in` types `wordpress` and `nextcloud`: signing in with one button to a system that needs no registered app; a `note` by the button; and `recognise`, which tells the system from its address. See [Signing in](connector-contract.md#signing-in) and [Recognising a system](connector-contract.md#recognising-a-system). |
| 14 | Language 13, plus a task's `job`: which common job it does, so the same job in several systems is shown as one task; and `now` in a task's steps. See [Tasks](connector-contract.md#tasks). |
| 15 | Language 14, plus the recipe `changing_team` (Someone changes team), see [Recipes](connector-contract.md#recipes); and `partial` in an entry of the [index](#index). |
| 16 | Language 15, plus the request key [`sign_in_with`](#signing-in-for-one-request): a request of the connection test that signs in by itself, for example with another scope. |
| 17 | Language 16, plus `every` in an entry of the [index](#index): how often its list is worth reading. |
| 18 | Language 17, plus `ref` in an entry of the [index](#index), and `title` and `ref` as the `x-field` of an [action's input](connector-contract.md#the-form-of-an-action). |
| 19 | Language 18, plus `within` in an entry of the [index](#index), and `x-within` in an [action's input](connector-contract.md#the-form-of-an-action). |
| 20 | Language 19, plus [`says`](#says-the-change-in-one-sentence) on actions: the change in one sentence for the person who decides. |
| 21 | Language 20, plus `at_once` and `makes` on [actions](connector-contract.md#actions), and `x-query` in an [action's input](connector-contract.md#the-form-of-an-action). |
| 22 | Language 21, plus `parts` on [actions](connector-contract.md#actions): how a list that is longer than one answer is read on. |
| 23 | Language 22, plus [`script_signs`](connector-contract.md#recognising-a-script) for recognising systems in local scripts. |
| 24 | Language 23, plus `x-fact` in an [action's output](connector-contract.md#facts-that-come-when-asked-for): a fact that comes only when the action is asked for it, and that can be not known. |
| 25 | Language 24, plus `removes` and `turns_off` on [actions](connector-contract.md#actions): what kind of change an action makes. |
| 26 | Language 25, plus `quiet` on [watches](connector-contract.md#watches): what a person reads when the watch finds nothing. |
| 27 | Language 26, plus [`signs`](#signs-of-a-spam-sign-up) in a column of a task's table: possible signs of a spam sign-up. |
| 28 | Language 27, plus [words](connector-contract.md#words): `for` on a task, `like` on a person input, and a `family` or a watch `topic` that incentru does not know. |
| 29 | Language 28, plus `find` in an entry of the [index](#index): how the system is asked for a name. |
| 30 | Language 29, plus `detail` and `set` on the facts and `set`, `synced_from` and `key` in an entry of the [index](#index): what is the same detail in another system, and how it is changed. |

incentru reads every language version it has shipped. A module that uses a language 2 key must say
`"language": 2`; otherwise it is refused:

```text
paginate needs "language": 2
```

A module written in a newer language than the incentru that reads it is refused with the version
it needs:

```text
the module is written in declarative language 31, and this incentru reads declarative languages 1 to 30: update incentru to run it (this is incentru 0.5.0)
```

Write a module in the lowest language that has what it needs, so that older incentru releases can
run it.

## Translations

A module's text is written in English. `translations` carries it in other languages: one catalog
per language code, each mapping an English text of the module to the same text in that language.
The app shows the translation for the language it is in, and the English text where a catalog
has none.

```json
"language": 4,
"translations": {
  "ro": {
    "Manage the people in your Example Org directory.": "Gestionează oamenii din directorul Example Org.",
    "Access token": "Token de acces",
    "In {system}, list the people who joined this month.": "În {system}, listează oamenii care s-au alăturat luna aceasta."
  }
}
```

- A module with translations says `"language": 4`; older incentru releases refuse it with the
  version it needs. Built-in and declarative modules can carry translations; a wasm module cannot.
- A language code is two or three lower-case letters, such as `ro` or `de`. There is no `en`
  catalog: the module's own text is the English.
- A translation is never empty, and it keeps the `{…}` placeholders of its English text, such as
  `{system}` and `{name}`, in any order.
- What is translated is the text a person reads in the app: `description`; each connection
  field's `label`, `help`, `where`, `placeholder`, `link` label and option labels; the `setup`
  steps; the `problems` titles and fixes; the `sign_in` label; the privacy controls' `title` and
  `help`; the recommendations' `message` and `action`; the tasks' `title` and `request`; each
  action's `title` and `undo_note`; and the words a preview's rows show as written: the quoted
  texts a row's `field`, `before` or `after` can be (`'Account'`, `'active'` and `'suspended'`
  in the example under [Showing a change before it runs](#showing-a-change-before-it-runs)).
  Values a row takes from the input or the system are shown as they are.
- The words of the checks a connection test reports can be translated too: each quoted text that is
  a check's `title`, `detail` or `fix` as a whole, also as an argument of `probe`. A text joined from
  parts (`'Signed in as ' + who`) is shown in English. `integrations lint` doesn't ask for these.
- What is not translated: `name`, which is the system's name as people know it, and what the AI
  model reads: each action's `description` and its input and output schemas.
- A translation of a text the module no longer has is ignored, so a module keeps loading when its
  English changes. `integrations lint` reports such translations, and every text a catalog does
  not translate yet, so a catalog stays complete.

## Index

`index` says what kinds of things the system holds (people, groups, pages, posts, orders,
products, tickets, files, devices and so on) and which read action lists each. incentru lists
them every 15 minutes, or as often as an entry says, and keeps the list on the machine,
encrypted, so that people and things can be found across every system at once, a person's accounts
and things shown together, and changes noticed between two refreshes. See
[Find people and things](find.md) for what people see.

Every kind is described the same way: a title, its state, its dates, a few key facts and links to
things of other kinds.

```json
"language": 5,
"index": {
  "kinds": [
    {
      "kind": "person", "label": "Customers", "action": "list_customers",
      "input": {"per_page": "100"},
      "rows": "out.customers",
      "next": {"input": "page", "value": "out.next_page"},
      "since": {"input": "modified_after", "format": "rfc3339"},
      "fields": {"id": "row.id", "title": "row.first_name + ' ' + row.last_name",
                 "email": "row.email", "login": "row.username", "created": "row.date_created"}
    },
    {
      "kind": "order", "label": "Orders", "action": "list_orders",
      "rows": "out.orders",
      "fields": {"id": "row.id", "title": "'Order ' + string(row.number)", "state": "row.status",
                 "open": "row.status in ['pending', 'processing']", "created": "row.date_created",
                 "url": "row.link"},
      "facts": [{"label": "Total", "value": "row.total + ' ' + row.currency"}],
      "links": [{"label": "Customer", "kind": "person", "value": "row.billing.email"}]
    }
  ]
}
```

- `kind` is one of `person`, `group`, `page`, `post`, `comment`, `order`, `product`, `ticket`,
  `issue`, `task`, `file`, `device`, `licence`, `plugin`, `site`, `domain`, `dns_record`,
  `message`, `event` and `other`. `label` names the things for people; it is translatable.
- `action` is a `read_only` action of the module. `input` gives its input, each value a CEL
  expression with `conn` bound. `rows` is a CEL list of the listed items, with `out` (the
  action's output) bound.
- `next` pages through the list: the input key that asks for the next page, and a CEL value over
  `out` that is the next page's token. The list ends when the value is null, empty or the same as
  an earlier page's; a page with no rows does not end it.
- `since` lets a refresh ask only for what changed: the input key that takes a time, written as
  `rfc3339` (the default), `unix` or `unix_ms`. The whole list is still read every two hours, and
  only then can incentru tell that something was removed from such a list. A list without `since` is
  read whole at every refresh, so a thing that is no longer in it is noticed as removed at once.
- `partial` (language 15) is a CEL bool over `out`: whether the list leaves some things out, such as
  one of the last 30 days (`"true"`) or one where a part could not be read. Nothing that
  leaves such a list is seen as removed. One page that is partial is enough. A list that
  ends while the action's output has `more` set to true counts as partial by itself.
- `find` (language 29) looks for things of the entry by name. When somebody looks for a name the lists do
  not have, incentru asks each system that has it, for example
  `"find": {"input": {"search": "q", "per_page": "100"}}`. `input` is the whole input of the call, each value a
  CEL expression over `conn` and `q`, the text to look for; one of them has to read `q`. `action` is a
  `read_only` action, the entry's own when left out. The entry's `fields`, `facts` and `links` read its
  rows, so another action needs rows of the same shape, or a `rows` that gives them. The action is
  asked once, without paging, and has a few seconds to answer. Escape `q` where the system's search
  language needs it. A system without `find` is not asked.
- `every` (language 17) is how often the list is worth reading, from `15m` to `168h`, such as
  `"24h"`. Use it for a system that allows few calls, say a thousand a month. The list is never
  read more often than the setting for all systems says, and until it is read again its things stay
  as they were: none is seen as changed or removed. It is read at once when a person refreshes the
  system, and when the entry, the connection's settings or its limit change. After a failure it is
  tried again within the hour. With `since`, incentru asks for the changes each time and reads the
  whole list every seventh time, but at least once a week and at most every two hours. While it
  reads the lists, incentru asks for the schema that says what the fields hold (`classify`) at most
  once an hour, and no more often than the most frequent list when every entry has an `every`.
- `fields` map each standard field to a CEL value with `row` bound. Every kind may map `id`
  (required), `title` (required), `state`, `open` (a bool: whether it still needs something),
  `created`, `updated` (times as RFC 3339 text, with or without a colon in the offset, or seconds
  or milliseconds since 1970) and `url`. `conn` holds every setting of the connection form but
  the secrets; one that is not set is its default or null, so `present(conn.region)` is false
  rather than an error.
- Every kind but `person` may also map `ref` (language 18): what the system's other calls name the
  thing by when that is neither its id nor its title, such as an issue's number or a client ID. An
  input with `"x-field": "ref"` sends it. It is not shown, and a change of it is not noticed.
- Every kind but `person` may also map `within` (language 19): what the thing is inside, such as an
  issue's repository, as the value an action's input is sent for that other thing. An input with
  [`x-within`](connector-contract.md#the-form-of-an-action) needs it. It is not shown, and a change
  of it is not noticed.
- A `person` may also map `email`, `emails`, `login`, `off` (a bool: the account is turned off),
  `admin`, `groups`, `roles`, `two_step`, `last_sign_in` and `outside` (a bool: a customer, a
  subscriber or a contact rather than one of the organisation's own people; language 12), and needs
  a `title`, `email` or `login`. A field that is left out or null is shown as "not known", so give
  `false` only when the system says so: `null` for a second step nobody can read, never `false`.
  `outside` decides who counts as a customer in [Who has access](access.md), except that an
  administrator never does. Without it, everyone in a module of category `shop` counts as one, and
  so do people in a list labelled Customers, Contacts or Subscribers and people with only a
  customer's role. A shop that lists its staff with its customers therefore gives `false` for staff.
  A `group` may map `email`, `admin` (a bool: it gives administrator rights; language 11) and
  `members` (a list of the members' emails, logins or ids),
  or list its members with a `members` action whose input has `group` bound.
- Every kind may also map `synced_from` (language 30): the name of the system this one copies the
  thing's details from by itself, such as the directory a user is synced from, or `null`. The
  [comparison between systems](find.md#compare-systems) then says so, because a change made here
  would be undone by the next sync.
- Every kind but `person` and `group` may map `key` (language 30): a value that names the thing in
  other systems too, such as a serial number or an SKU. Two things of one kind with the same key in
  two systems are compared as one.
- `facts` are a few key facts worth showing and comparing, each a label and a CEL value shown as
  text: a price, who can open a file, a plugin's version. When one changes between two refreshes,
  the change is noticed. Give `null` when the system does not say, and `''` when it says that there
  is none: only the second one can be compared as empty.
- A fact's `detail` (language 30) is a word for what it says, such as `job_title` or `department`.
  Facts with the same word are the same detail in every system, whatever their labels are; without
  the word, facts with the same label are. `"detail": "none"` keeps a fact out of the comparison:
  use it for one that is only about this system, such as a role in it.
- `set` (language 30) says how a detail is changed: the `action` that does it and its whole `input`,
  each value a CEL expression over `id`, `value` (the text to set, `''` to leave the detail empty)
  and `conn`. A fact has its own `set`; the entry's `set` holds those of `title`, `email` and `login`.
  The input has to read both `id` and `value`. The action must change that detail alone, must say
  how it is undone (`undo`) and can't be one that only reads:

  ```json
  {"label": "Department", "detail": "department", "value": "row.department",
   "set": {"action": "update_person", "input": {"user_id": "id", "department": "value"}}}
  ```
- `links` point at things of other kinds: a label, the `kind` linked to, and a CEL string or list
  of the linked things' ids in the same system, or, for people, their email addresses or logins.
  An order's customer, a file's owner and a ticket's requester are links, and they put the order,
  the file and the ticket on that person's page.
- A value that fails on one row (a missing key, say) is left out for that row; one that does not
  compile is refused when the module is checked.
- A kind other than `person` and `group` may be listed more than once, each entry with its own
  label: issues and merge requests are both `issue`, coupons and shared mailboxes both `other`.
  Things are then told apart by entry as well as by id, so an issue and a merge request may share
  an id, and Find shows each label as its own group. Keep the first entry of a kind first: a
  thing of a later entry is known by that entry's label, and moving entries around makes the
  next refresh see their things as removed and added again. A module lists people once and groups
  once, and two entries with the same kind and label are refused.

### When the system refuses a list

Some kinds need a permission that not every connection has, such as an app registration's read
permission or an optional scope. When an entry's list fails with `permission_denied` (the
system answered 401 or 403) or `not_found`, the refresh goes on with the other entries: the
entry keeps what the last refresh found and nothing of it is seen as removed, and
`incentru index status` and the app's page of the system say that incentru may not read it
(or that the system has none, for `not_found`). When every entry is refused, the refresh fails,
since the connection's credentials are wrong. Any other error fails the refresh.

A plain 404 is a permanent error. For a feature some systems do not have, let the request accept
the 404 and give `not_found` with a [check](#checks) in its `after`:

```json
"ok_status": [404],
"after": [{"if": "r.list.status == 404", "error": "'This system has no shared drives'", "code": "not_found"}]
```

People are joined across systems by email address (in any case), then by login when they have no
different address, and never by name alone. A module with `index` says `"language": 5`; older
incentru releases refuse it with the version it needs. Built-in, declarative and wasm modules can
all have one.

## What expressions read

| Name | What it is |
|---|---|
| `conn` | the connection's values, its secrets resolved, each field's `default` (or null) beneath |
| `input` | the action's input, with its `defaults` beneath |
| `v` | the action's `vars`, evaluated in order |
| `r` | the responses so far, by request name: `{status, headers, body}`, and more for [pages](#pagination) and [loops](#loops) |
| `call` | `{idempotency_key}`, for systems that deduplicate requests by a key the client picks |
| `token` | the claims of the access token the test signed in with, in a connection test only |
| `body` | the response's body, in `error_message` |
| `resp` | a response, `{status, headers, body}`, in `ok_if`, the pagination expressions, `retry.wait_s` and the session's `token` and `expires_s` |
| `page` | the page being asked for, in a paginated request: `{index, number, offset, cursor, size}` |
| `item`, `index` | the item of a `for_each` loop and its position |
| `req`, `sig` | the request being signed, and its signature, in an `hmac` rule |
| `session` | `{token}`, in a `session` rule's `value` |
| `before` | what a `preview`'s read returned, or null, in `preview.target` and `preview.rows` |
| `steps` | in a task's steps: `steps.<key>` is `{ok, ran, out}` for each earlier step; see [Tasks](connector-contract.md#tasks) |

Header names in `headers` are lower case. Beside CEL's own functions, expressions can use
`present`, `text`, `first`, `get`, `obj`, `objects`, `seg` (one path segment, encoded),
`trimRight`, `regexReplace`, `merge`, `compact`, `joinPresent`, `linkNext`, `uniqueBy`, `walk`,
`toJSON`, `truthy`, `htmlText`, `textPart`, `odataQuote`, `host`, `origin`, `probe` and `asList`
(a list as it is, a single value as a list of one, null as an empty list). The bundled modules in
[`internal/connector/modules`](../internal/connector/modules) use them.

### Signs of a spam sign-up

With `"language": 27`, a task can show possible signs of spam in a column of `show.columns`:

```json
{"label": "Signs", "value": "signs(row.login, text(get(row, 'display_name'))).join(', ')"}
```

- `signs(value)` takes a string and returns `["promotional word"]` or an empty list. For an
  email address it checks only the part before the `@`. It never returns the word it found.
- `signs(login, displayName)` checks the login and adds `no display name` if the second string
  is blank, or `display name is the login` if the two match after trimming spaces. The example
  treats a missing or null display name as blank. Use the one-argument form when the system
  does not supply display names.

The example joins the labels with commas and leaves the column blank when there are none.
The signs are clues, not proof of spam.

`signs` works only in `show.columns`. The table is for the person: an AI tool does not get this
column, and gets signs only with a field that is
[Hidden, with hints](masking.md#hidden-with-hints).

### Working with large lists

Each expression may use up to 1,000,000 cost units, and fails with "actual cost limit exceeded"
beyond that. What a function costs for a list of *n* items decides how long a list it can take:

| Function | Cost grows with | 10,000 items |
|---|---|---|
| `map()`, `filter()`, `reverse()` | *n* | fit |
| `uniqueBy()` | one pass, hardly counted | fit |
| `sort()`, `sortBy()` | at most *n* log *n* | fit |
| `distinct()` | *n*², because it compares every pair | don't fit: the limit is reached at about 700 |

The work done for each item counts too, such as `text(row.name)` in
`rows.sortBy(row, text(row.name))`.

To drop repeated rows from a long list, use `uniqueBy(rows, "id")` instead of `distinct()`. It keeps
the first object for each value of `id`, and leaves out objects where `id` is missing, null or empty.

## Changes that always wait for approval

An action that changes something can carry `"always_approve": true`: every call an AI tool makes of
it waits until the user approves it in the app, whatever the owner's locks say, even with
`approve_changes` off. Use it for changes that cannot be taken back, such as a payment or a refund.
Dry runs still run at once. Language 3; not for a `read_only` action. The key belongs to the
connector contract, so a wasm module's action can carry it too.

```json
"refund_order": {
  "title": "Refund an order",
  "always_approve": true,
  ...
}
```

## Showing a change before it runs

### Says: the change in one sentence

`says` tells the change the way a colleague would, with names in place of ids. It is what a person
reads where they decide, in an approval and in the activity. Without it, incentru joins the action's
title with the names it knows: "Remove from a group: Felix Novak, sales".

```json
"set_sign_in": {
  "title": "Let someone sign in, or stop them",
  "says": [
    {"if": "input.can_sign_in", "text": "Let {user_id} sign in again"},
    {"text": "Stop {user_id} from signing in"}
  ]
}
```

- A string is one sentence. A list has several: the first whose `if`, a CEL expression over `input`,
  holds is used.
- `{<input>}` is what a person calls what that input holds: the name of the person or thing with that
  id, or else its value in words. `{target}` is the target of the action's `preview`.
- A title, a login or an email address is shown as it is. In an input whose `x-field` is `login`, a
  value of digits only is taken for an id, and so is one without an `@` where it is `email`.
- A sentence is not used when one of its parts is empty, or is an id incentru has no name for.
- Start with a verb, leave the system out (it is shown beside the sentence), and keep every `{…}` in
  the translations.

### Preview and undo

An action that changes something can say how incentru describes the change to a person before it
runs, and whether it can be undone. The keys are optional and none is
for a `read_only` action. `says` is language 20, the others language 3.

| Key | What it is |
|---|---|
| `preview` | `{read, input, target, rows}`, below |
| `undo` | the key of another action of the module that undoes this one, or `false` when nothing does. That action gets the input the step sent; to build its input another way, give `{"action": "<key>", "input": {"<field>": "<expression>"}}`, where each expression can read `input`, `out` (what the action returned) and `before` (language 9) |
| `undo_note` | a plain sentence for people: how to undo it, or why it cannot be. Without it, incentru says `Run "<that action's title>" to undo it.` or `This can't be undone.` |

With only a key, `incentru connector check` compares the two actions. It is an error when the undo's
action requires an input, without a default, that this action does not have. It is a warning when
this action has the input but can run without it, since the undo then fails whenever it was left out;
a default does not help, because the undo gets only what was sent. Build the input from `out`
instead. An action that creates something usually returns the new id, which its undo needs:

```json
"create_user": {"undo": {"action": "delete_user", "input": {"user_id": "out.id"}}}
```

A `preview` has these keys, each optional except that `input` needs `read`:

| Key | What it is |
|---|---|
| `read` | the key of a `read_only` action of the module, run first to find what the change replaces |
| `input` | a CEL object over `input` and `conn`: the read's input |
| `target` | a CEL string over `input`, `conn` and `before`: what the change touches, such as a person's name |
| `rows` | a CEL list over `input`, `conn` and `before`: one `{field, before, after}` object for each value the change sets |

`before` is the read's output, or null when there is no read or it failed. The preview is made
before the connection is used, so `conn` holds only the fields' defaults: do not rely on it.

```json
"suspend_user": {
  "title": "Suspend a person",
  "requests": [{"name": "s", "method": "POST", "path": "'/users/' + seg(input.id) + '/suspend'"}],
  "output": "{'ok': true}",
  "preview": {
    "read": "get_user",
    "input": "{'id': input.id}",
    "target": "before.name",
    "rows": "[{'field': 'Account', 'before': before.suspended ? 'suspended' : 'active', 'after': 'suspended'}]"
  },
  "undo": "unsuspend_user"
}
```

For a person called Ada Example this shows "Suspend a person: Ada Example, Account: active to
suspended", and that "Allow a person to sign in again" undoes it. Values in a row are shown as
text: null is empty and a list is its items joined with commas.

## Requests

Each action, and each of `test`, `discover`, `classify` and `search`, has `requests`, sent in
order. A request stays on the connection's base URL, goes through the same guarded network access
as every connector, and does not follow redirects.

| Key | What it is |
|---|---|
| `name` | what `r.<name>` is called |
| `method`, `path` | the method, and a CEL string relative to the base URL |
| `query` | CEL values by parameter; null and empty values are left out, a list repeats the parameter |
| `headers` | CEL strings by header, beside the module's own `headers` |
| `json` | a CEL value sent as the body |
| `ok_status` | statuses of 300 or more that do not fail the action |
| `ok_if` | a CEL bool over `resp`: when it holds, the response does not fail the action whatever its status |
| `optional` | the request never fails the action; when it cannot be sent, `r.<name>` is missing |
| `after` | checks run once the response is in, before the next request |
| `when` | a CEL bool: the request is skipped when it does not hold |
| `sign_in_with` | in `test` only: CEL values by name, laid over `v` for a sign-in of the request's own; see [Signing in for one request](#signing-in-for-one-request) |

```json
{"name": "create", "method": "POST", "path": "'/tickets'", "json": "{'subject': input.subject}",
 "ok_status": [409], "after": [{"if": "r.create.status == 409", "error": "'The ticket exists'"}]}
```

### Checks

A check refuses the operation when its `if` holds. The module's `checks` run before anything
else, an action's `checks` before its first request, and a request's `after` once its response is
in. `error` is a CEL string, the message given. `code` is the kind of error: `invalid_input` (the
default), `not_found`, `permission_denied`, `conflict`, `rate_limited`, `unreachable`, `timeout`,
`transient` or `permanent`.

```json
{"if": "r.create.status == 412", "error": "'The user exists'", "code": "conflict"}
```

### Bodies

A request has at most one body.

```json
{"form": {"grant": "'client'", "scope": "input.scope"}}
{"body": "'<ping/>'", "content_type": "application/xml"}
{"multipart": [
  {"name": "note", "value": "input.note"},
  {"name": "file", "value": "input.data", "filename": "'report.pdf'",
   "content_type": "application/pdf", "encoding": "base64"}
]}
```

- `json` is sent as JSON.
- `form` values are CEL, sent as `application/x-www-form-urlencoded`.
- `body` is a CEL string sent as it is; `content_type`, a plain string, is required with it.
- `multipart` parts are sent as `multipart/form-data`. A part has a `name`, a CEL `value`, and
  optionally a CEL `filename` (which makes it a file), a plain-string `content_type` and `"encoding": "base64"`,
  which sends the bytes `value` decodes to.

## Responses

A request's `response` says how its body is read into `body`.

- `json` (the default): parsed. A body that is not JSON is kept as a string.
- `text`: the body as a string.
- `xml`: an object holding the root element by its name. Names are local; namespaces are dropped.
  An element holding text only is that text. Any other element is an object of its children by
  name, its attributes as `@name` and its text, if any, as `#text`. Siblings of the same name make
  a list.

```xml
<users><user id="7"><name>Alex Example</name></user><user id="8"><name>Sam Example</name></user></users>
```

reads as

```json
{"users": {"user": [{"@id": "7", "name": "Alex Example"}, {"@id": "8", "name": "Sam Example"}]}}
```

An element that appears once is an object, not a list of one. `asList` makes both the same, and
`get` copes with an element that is absent:

```json
{"response": "xml", "name": "list", "method": "GET", "path": "'/users.xml'"}
```

```cel
asList(get(r.list.body, 'users.user')).map(u, {'id': u['@id'], 'name': u.name})
```

## Pagination

`paginate` fetches the pages of a list and gathers their items.

```json
{"name": "list", "method": "GET", "path": "'/users'",
 "query": {"offset": "page.offset", "limit": "page.size"},
 "paginate": {"type": "offset", "items": "objects(resp.body)", "size": "100", "limit": "input.max"}}
```

| Key | What it is |
|---|---|
| `type` | `page`, `offset`, `cursor`, `next_url` or `link` |
| `items` | a CEL list over `resp`: the items on one page |
| `next` | a CEL value over `resp`: the next cursor (`cursor`) or the next page's URL (`next_url`); null or empty ends |
| `start` | the first page's number (`page`, default 1) or offset (`offset`, default 0), an integer |
| `size` | a CEL int: the page size asked for |
| `limit` | a CEL int: the most items in all (default 1000, at most 10000) |
| `max_pages` | the most pages fetched (default 100, at most 1000) |
| `stop_if` | a CEL bool over `resp`: when it holds, that page is the last |

The request's expressions read `page`: `index` (0 for the first page), `number`, `offset`, `cursor`
(null on the first page) and `size`. The five types:

```json
{"type": "page", "items": "resp.body.rows", "size": "50"}
{"type": "offset", "items": "resp.body.rows", "size": "50"}
{"type": "cursor", "items": "resp.body.rows", "next": "get(resp.body, 'meta.next')", "size": "50"}
{"type": "next_url", "items": "resp.body.rows", "next": "get(resp.body, 'links.next')"}
{"type": "link", "items": "resp.body"}
```

- `page` asks for page numbers one after the other (`page.number`).
- `offset` asks for the offset after the items already read (`page.offset`).
- `cursor` passes the value `next` read from the last page as `page.cursor`.
- `next_url` asks for the URL `next` reads.
- `link` asks for the `rel="next"` URL of the `Link` header.

For `offset` and `cursor`, the last page asks only for what is left of the limit: `page.size`
shrinks. `page` and `offset` stop on an empty page or a page shorter than the size asked for.
`cursor`, `next_url` and `link` also stop on an empty page, and `cursor` and `next_url` when `next`
is null or empty.

A next URL is resolved against the page's URL and must stay on the API: the same scheme, host and
port, and a path under the base URL's path. Otherwise the request fails.

`r.<name>` is `{status, headers, body, items, pages, more, next}`:

- `status`, `headers` and `body` are the last page's.
- `items` is every page's items, cut to the limit.
- `pages` is how many pages were fetched.
- `more` says there is more to fetch.
- `next` is the next page number, offset, cursor or URL to continue from, and null when there is
  nothing more. For `page`, `cursor`, `next_url` and `link`, when the limit cuts a page, `next` continues
  after that page.

## Loops

`for_each` sends a request once for each item of a CEL list.

```json
{"name": "groups", "for_each": "r.list.items", "max_items": 500, "concurrency": 4,
 "method": "GET", "path": "'/users/' + seg(item.id) + '/groups'"}
```

| Key | What it is |
|---|---|
| `for_each` | a CEL list |
| `max_items` | the most items gone through (default 100, at most 1000) |
| `concurrency` | how many requests run at once (default 4, at most 16) |

`item` and `index` are bound in `when`, `path`, `query`, `headers`, the body and `paginate`, so each
is evaluated for each item. A request that paginates paginates for every item.

`r.<name>` is a list, in the items' order, of `{item, status, headers, body}`, and with the
[pagination fields](#pagination) when the request paginates. An item skipped by `when`, or whose
`optional` request fails, is left out, except one whose [own sign-in](#signing-in-for-one-request) was refused. The first failure stops the other requests and fails the
action. `after` checks run once, after every item.

## Retries

A module's top-level `retry` says when to wait and send a request again. Without it, a request is
sent once.

```json
"retry": {"status": [429, 503], "max_retries": 3, "backoff_s": 1, "max_wait_s": 60,
          "wait_s": "get(resp.body, 'retry_after')"}
```

| Key | What it is |
|---|---|
| `status` | the statuses that are tried again (default 429 and 503) |
| `max_retries` | how many times a request is tried again (default 3, at most 5) |
| `backoff_s` | the first wait in seconds (default 1), doubled each try, with up to 25% more at random |
| `max_wait_s` | the longest wait in seconds (default 60, at most 300) |
| `wait_s` | a CEL number over `resp`: the seconds the target asks to wait |

The wait is `wait_s` when it gives a number, else the `Retry-After` header (seconds or an HTTP
date), else the backoff. A wait longer than `max_wait_s`, or past the action's deadline, fails at
once as rate limited. Retries apply to every request, page and loop item, and to a session's
login.

## Authentication

`auth` is a list of rules. The first whose `when` holds applies.

```json
"auth": [
  {"when": "present(conn.api_token)", "type": "header", "header": "Authorization",
   "value": "'Bearer ' + text(conn.api_token)"},
  {"type": "error", "error": "'The connection needs an API token'"}
]
```

| Type | Version | Keys |
|---|---|---|
| `header` | 1 | `header`, `value` |
| `basic` | 1 | `username`, `password` |
| `oauth2_client_credentials` | 1 | `token_url`, `client_id`, `client_secret`, `scope`, `client_auth` |
| `oauth2_password` | 1 | the same as `oauth2_client_credentials`, and `username`, `password` |
| `jwt_bearer` | 1 | `service_account`, `subject`, `scope`, `token_url` |
| `error` | 1 | `error`: why the connection cannot authenticate |
| `query` | 2 | `param`, `value` |
| `oauth2_refresh_token` | 2 | `token_url`, `client_id`, `client_secret`, `refresh_token` |
| `hmac` | 2 | see below |
| `aws_sigv4` | 2 | see below |
| `session` | 2 | see below |

`client_auth` is `body` (the default: the client's id and secret go in the form) or `basic` (an
`Authorization` header). `query` adds `?param=value` to every request:

```json
{"type": "query", "param": "api_key", "value": "text(conn.api_key)"}
```

**oauth2_refresh_token** trades `refresh_token` for access tokens:

```json
{"type": "oauth2_refresh_token", "token_url": "text(conn.token_url)", "client_id": "text(conn.client_id)",
 "client_secret": "text(conn.client_secret)", "refresh_token": "text(conn.refresh_token)"}
```

When the provider returns a new refresh token, incentru uses it for every later refresh. For a
connection kept on the machine (see [Connections](connections.md)), it also saves the new token
into the connection, encrypted like the one it replaces, so a restart, another `incentru` command
or the app goes on with it. A token changed in the connection in the meantime is not
overwritten. For a connection from InCentru Cloud, incentru encrypts the new token under the
organisation's key and sends it back with the task's result; InCentru Cloud keeps it unless the
connection's token was changed in the meantime, so later runs on any node use it.

incentru sends one refresh at a time for each token endpoint and client, so two runs never send
the same refresh token, which such a provider can take for a stolen token.

**hmac** signs each request with a keyed hash:

```json
{"type": "hmac", "algorithm": "sha256", "key": "text(conn.secret)", "key_encoding": "base64",
 "headers": {"X-Timestamp": "req.timestamp"},
 "message": "req.method + '\\n' + req.path + '\\n' + req.timestamp + '\\n' + req.body",
 "header": "X-Signature", "value": "sig.hex"}
```

- `algorithm` is `sha256` (the default), `sha1` or `sha512`.
- `key` is a CEL string, and `key_encoding` says how it is written: `raw` (the default), `base64` or
  `hex`.
- `headers` are set first, over `req`; `message` is signed, over `req`; `header` carries `value`,
  over `req` and `sig`.
- `req` is `{method, path (encoded), query (encoded), body, timestamp (unix seconds), nonce (random
  hex), headers (lower-case names), host}`. The timestamp and nonce are the same throughout one
  request.
- `sig` is `{hex, base64}`, the signature of `message`.

**aws_sigv4** signs requests with AWS Signature Version 4: `access_key_id`, `secret_access_key`,
`session_token` (optional), `region` and `service`, all CEL strings. It signs the `Host` header and
every `X-Amz-` header; for `s3` it also sets `X-Amz-Content-Sha256`.

**session** signs in with a request, then sends what it returns with every request:

```json
{"type": "session", "login": {"path": "'/login'", "json": "{'user': text(conn.user), 'password': text(conn.password)}"},
 "token": "resp.body.token", "header": "X-Session", "value": "session.token", "expires_s": "resp.body.ttl"}
```

- `login` is a request, relative to the base URL; its method is `POST` by default, and it may have
  `json`, `form` or `body`.
- `token` is a CEL string over `resp`, the login's response. It is optional.
- `cookie`: `true` sends the cookies the login sets.
- `header` and `value` say how the token is sent: `header` defaults to `Authorization` and `value`,
  over `session` (`{token}`), to `'Bearer ' + session.token`.
- `expires_s` is a CEL number over `resp`: how long the session lasts, in seconds (default 600).

The session is reused until it expires, by connections whose login is the same request: the same
address, headers (the module's `headers` included), body and client certificate. So don't put a value
that changes every time, such as the time, in the login: each run would sign in again.

After a 401, the OAuth 2.0 rules and `session` sign in again once and send the request again once.

### Signing in for one request

A run signs in once, and every request uses that sign-in. Some systems refuse the whole sign-in when
one of the scopes it asks for is not allowed, without saying which. A request of `test` can sign in
by itself with `sign_in_with`, so the test can try one scope at a time and name each one that is
refused:

```json
"auth": [{"type": "jwt_bearer", "token_url": "conn.token_url", "service_account": "conn.service_account",
          "scope": "text(get(v, 'scope', 'users'))"}],
"test": {
  "requests": [
    {"name": "scopes", "for_each": "['users', 'files']", "method": "GET", "path": "'/' + item",
     "sign_in_with": {"scope": "item"}, "optional": true, "ok_if": "true"}
  ],
  "output": "{'ok': true, 'refused': r.scopes.filter(s, s.sign_in_refused).map(s, s.item)}"
}
```

Each value is CEL, over what the request's `path` reads, `item` and `index` included. The `auth`
rules, their `when` included, then read `v` with these values laid over it. Everything else in the
request reads `v` as it was, and the other requests keep the run's sign-in.

`r.<name>` has `sign_in_refused` as well:

| The request | `r.<name>` |
|---|---|
| signed in and was answered | the response, with `sign_in_refused` false |
| is `optional`, and its sign-in was refused | `sign_in_refused` true, `status` 401, and the `headers` and `body` of the answer to the sign-in |
| is `optional`, and the system was not reached or was too busy to sign it in | missing |

- A sign-in is refused when it is answered with HTTP 400, 401, 403 or 422, or when a `session` login
  returns no token.
- A refused sign-in fails the test when the request is not `optional`.
- In a [loop](#loops), an item whose sign-in was refused stays in the list. One whose response is a
  failure is left out as always, unless `ok_status` or `ok_if` allows it.
- A sign-in that can't be tried at all, because a key in the connection can't be read, fails the
  test.
- When every request of the test has `sign_in_with`, the test does not sign in otherwise, and `token`
  is empty.

`incentru connector check` refuses a name that no `auth` rule reads. A
[fixture](write-a-connector.md#fixtures) can refuse the sign-in of one request with `sign_in`.

### Client certificates

`client_cert` and `client_key` are CEL strings of PEM: a certificate presented to the target. They
go with any auth rule. `ca_cert` (a PEM to trust) and `verify_tls` are top-level keys too.

```json
"client_cert": "text(conn.client_cert)", "client_key": "text(conn.client_key)"
```

## Actions of your own

You can [add an action](integrations.md#add-an-action-it-lacks) to an installed integration without
changing the integration. It is one action object, as in `actions` of a module, in a file of
its own: `extras/<integration>/<key>.json` in the state directory. The key has lower-case letters,
digits and `_`, at most 36, and the action goes by `own_<key>`.

```json
{
  "title": "Reopen a ticket",
  "description": "Opens a closed ticket again.",
  "input_schema": {
    "type": "object",
    "properties": {"id": {"type": "integer", "description": "The ticket's number."}},
    "required": ["id"]
  },
  "require": ["id"],
  "requests": [
    {"name": "t", "method": "PATCH", "path": "'/tickets/' + seg(input.id)", "json": "{'state': 'open'}"}
  ],
  "output": "{'id': r.t.body.id, 'state': r.t.body.state}",
  "output_schema": {
    "type": "object",
    "properties": {"id": {"type": "integer"}, "state": {"type": "string"}}
  },
  "classes": {"id": "identifier", "state": "text"},
  "undo": false
}
```

The integration signs the requests in, repeats them and reads the system's errors. An added action is held to
more than a module's own:

- `output` is required, and `classes` says what each of its fields holds. A field without a class
  counts as personal. Where the integration has a class for the same field, the stricter one holds.
- A field AI tools read as it is, such as `state` or `count`, takes its value from the system's field of that
  name or of another such field, from an input, or from fixed text. The names of the output's fields are
  fixed text too. Otherwise a person's name could be shown by calling it `state`.
- Expressions compare only such fields, inputs with an `enum`, or a whole value with `''`, `null`, `true` or
  `false`. Any other comparison could confirm a guess at a hidden value.
- With `"read_only": true` it sends only GET and HEAD.
- `path` is fixed text in quotes, and each value in it is written `seg(...)`. It starts at the
  connection's address and can't leave it or name another server.
- It can't read a secret of the connection or set a header that signs in. The secrets aren't
  there when it runs either, and any that a system sends back are taken out of the answer.
- `undo` and the `read` of a `preview` name an action of the integration by its key and an added one
  as `own_<key>`.

## Limits

- At most 5000 HTTP requests per action run, pages, items and retries included.
- The per-key limits above: pages, items per list, loop items, concurrency and retries.
- At most 4 MiB per response.
- `timeout_s` is a CEL number: how long a request may take (default 30, at most 300).

## Editor support

A module may carry a `"$schema"` key. incentru accepts and ignores it, so editors can use it.

```console
$ incentru connector schema > connector.schema.json
```

prints the JSON Schema of `connector.json`. `incentru connector check <dir>` checks the language
version and every key.
