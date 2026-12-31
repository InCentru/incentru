# The connector contract

A connector is a module: one directory that holds `connector.json` and a logo. The file says
everything incentru needs to show the connector, run it and mask what it returns. This page is the
reference for every key; [Write a connector](write-a-connector.md) walks through writing one, and
[Connectors](connectors.md) lists the bundled ones.

The contract's types are the Go package [`contract`](../contract/contract.go), which depends on
the standard library only, so tooling written for connectors can use it or mirror it.

## Kinds of module

Every module has the same identity, connection form, actions, field classes and logo. What runs the
actions depends on its `kind`:

| Kind | What runs it | Version key |
|---|---|---|
| `builtin` | a connector written in Go and compiled into incentru under the module's key | none |
| `declarative` | incentru itself, from `connector.json` alone: no code | `language`: the declarative language version |
| `wasm` | a WebAssembly module, `connector.wasm` in the module's directory, run in a sandbox | `host`: the host API version |

This version of incentru reads contract 1, declarative languages 1 to 30, and host API 1, and runs
all three kinds. [WebAssembly connectors](wasm-connectors.md) describes the sandbox and the host
API.

## Versions

`contract` is the version of this contract the file follows. Keys may be added within a version,
and incentru ignores none silently: an unknown key is an error. A change that breaks existing
modules bumps `contract`. `language` and `host` version the declarative language and the
WebAssembly host API the same way. incentru refuses a module whose versions it does not read, and
says which ones it reads.

The declarative language has versions 1 to 6, described in
[The declarative language](connector-language.md#language-versions). incentru reads every version
it has shipped, and refuses a module written in a newer one with a version error that names the
versions it reads.

## Identity

| Key | Required | What it is |
|---|---|---|
| `contract` | yes | `1` |
| `kind` | yes | `builtin`, `declarative` or `wasm` |
| `language` | declarative; optional in wasm | `1` or `2`: in a wasm module, the version of the connection-level request keys it carries |
| `host` | wasm | `1` |
| `key` | yes | lower-case letters, digits and `_`, starting with a letter, 2 to 41 characters; how connections name the connector |
| `name` | yes | the system's name as people know it, such as `Example Helpdesk` |
| `version` | yes | the module's own semantic version, such as `1.2.0` |
| `publisher` | yes | who publishes the module |
| `category` | yes | one of `directory`, `identity`, `database`, `helpdesk`, `issues`, `chat`, `code`, `mail`, `http`, `alerts`, `monitoring`, `assets`, `hr`, `documents`, `ai`, `utility`, `website`, `shop`, `payments`, `crm`, `accounting` |
| `description` | yes | one line, at most 140 characters |
| `docs` | no | an https link to the module's documentation |
| `logo` | yes | the path of an SVG file inside the module's directory |
| `signature` | no | reserved: `{"key_id": ..., "value": ...}`. incentru does not read it, and the check warns that it is not verified |

**The logo** is at most 16 KiB of well-formed SVG with a `viewBox`. It has no `<script>`,
`<foreignObject>` or `<image>`, no event attributes (`onload`, ...) and no links outside itself
(every `href` starts with `#`). The app serves it with a policy that lets it load nothing.

The app draws the logo in one colour, the text colour of the light or dark theme, from its shape:
whatever is opaque is drawn. So draw it in a single colour on a transparent background, at about
24×24. If a brand's guidelines don't let you use its mark to name the system, draw a neutral glyph
or show initials. A logo that contains text is shown as the system's initials in the app's own
font, since text in an image can't use it. [Logos](logos.md) lists the marks the built-in connectors
use.

## Connection form

```json
"connection": {
  "fields": [
    {"key": "base_url", "label": "Helpdesk address", "type": "url", "required": true, "group": "simple",
     "help": "The address you open Example Helpdesk at.", "placeholder": "https://helpdesk.example.org",
     "pattern": "^https://"}
  ],
  "setup": ["Create a helpdesk account for incentru with the agent role."]
}
```

| Field key | What it is |
|---|---|
| `key` | lower-case letters, digits and `_`; unique in the form |
| `label` | what the form calls it |
| `type` | `string` (the default), `text` (several lines), `url`, `integer`, `number`, `boolean`, `select`, `list`, `json` |
| `required` | a connection cannot work without it; required fields are in the `simple` group |
| `group` | `simple` (the default) or `advanced`: timeouts, TLS, tuning |
| `help` | what it is and where to find it in the system |
| `placeholder` | an example value |
| `where` | where to find the value in the system, as the path through its menus: "Users → Profile → Application passwords". The form shows it under "Where do I find this?" |
| `link` | a link to the system's page for the value, such as the one that makes a token: `{"label": "Create one in Example", "url": "{base_url}/profile/tokens"}`. The URL starts with `https://` or a `{key}` of another field that is not secret, which takes that field's value; the link shows once those fields are filled in |
| `secret` | the value goes to the secret store and is never shown again. A field whose name says it holds a secret (`password`, `token`, `api_key`, a name ending in `pwd`, ...) must be secret |
| `default` | the value when the connection leaves the field out; a secret has none |
| `pattern` | a regular expression a string value matches |
| `min`, `max` | bounds of a number, or of a string's length |
| `options` | a `select` field's choices: `[{"value": "tls", "label": "TLS"}]` |

`setup` lists the steps to take in the system before a connection works: which account to create
and the least rights the actions need.

A step is plain text. The app shows an `https://` address in it as a link. A command that ends the
step after a colon gets a button that copies it: "Paste this line: `curl -fsSL
https://example.org/setup.sh -o setup.sh && bash setup.sh`", without the backticks. A command is
recognised by its options (`-o`, `--all`), so write no full stop after it. A list of `https://`
addresses joined by commas, such as scopes, is copied the same way.

A script that sets up the system can print the form's values as one block. Pasted into any field of
the form, it fills in every field it names:

```
----- incentru: example_helpdesk -----
base_url: https://helpdesk.example.org
api_token: example
----- end -----
```

The first line names the connectors the block is for, separated by commas. Each line after it is a
field's `key`, a colon, a space and the value. A value holds no spaces or line breaks (write
a space inside JSON text as `\u0020`), so a long line that a terminal broke is joined again.

### Problems

When a connection's test fails, the app and `incentru connection test` say in plain words what
went wrong and how to fix it. incentru has an explanation for each kind of failure; `problems`
replaces its title, its fix or both with words that fit the system. `{name}` becomes the
module's name.

```json
"problems": {
  "denied": {"title": "{name} did not accept the token.",
             "fix": "Create a new token under Profile → Tokens, and check that the account is an agent."}
}
```

| Kind | When |
|---|---|
| `address_unknown` | the address's name is not known |
| `refused` | nothing answers at the address and port |
| `timeout` | the address does not answer in time |
| `certificate` | the site's security certificate is not trusted |
| `unreachable` | the address cannot be reached for another reason |
| `denied` | the system does not accept the sign-in |
| `not_found` | the address answers, but not as the system |
| `invalid` | a setting is missing or in the wrong form |
| `rate_limited` | the system asks to slow down |
| `transient` | the system has a passing problem |
| `failed` | any other failure |

### Signing in

`sign_in` lets a person connect by signing in on the system's own page instead of pasting a token
or password. `type` says how the system does it:

| `type` | What it is |
|---|---|
| `oauth` | OAuth 2.0 authorization code with PKCE, the default. The system's maker registers incentru as an app |
| `wordpress` | the site makes an application password on its own page. Needs `"language": 13` |
| `nextcloud` | Nextcloud's login flow v2, which makes an app password. Needs `"language": 13` |

#### OAuth

Register incentru with the system as a public (desktop
or installed) app that may send the browser back to `http://127.0.0.1` on any port, and to
`http://localhost` if the system tells them apart. When the app signs in through a paired server, the
sign-in page must be reachable from the app's computer and the token address from the server.

```json
"sign_in": {
  "label": "Sign in with Example",
  "authorize_url": "{base_url}/oauth/authorize",
  "token_url": "{base_url}/oauth/token",
  "client_id": "incentru",
  "scopes": ["tickets:read", "tickets:write"],
  "store": {"refresh_token": "api_token"}
}
```

| Key | What it is |
|---|---|
| `label` | the button's text; "Sign in with" and the module's name when left out |
| `note` | one sentence shown by the button, such as what the sign-in it gives cannot do. Any type may have one. Needs `"language": 13` |
| `authorize_url`, `token_url` | the system's sign-in page and token address: `https://`, or starting with a `{key}` of a field that is not secret, for a system each customer runs at their own address |
| `client_id` | the app's client ID; may hold `{key}` placeholders |
| `client_secret` | the secret of a public app, for systems that hand one out even to those; it is not a secret there |
| `scopes` | the rights asked for |
| `params` | further parameters of the sign-in page's address, such as `{"access_type": "offline"}` |
| `store` | which keys of the token response go into which fields. A token goes into a secret field |

The token response is read on the machine and the token stored encrypted there, as a typed one
would be: the browser only holds a reference to it until the connection is saved. The sign-in is
offered when the app is opened on the computer incentru runs on; elsewhere the form asks for
the token.

#### WordPress and Nextcloud

These two need no registered app: the person approves on the site itself, which makes a password
for incentru alone. It can be taken back there without changing the person's own password.

```json
"sign_in": {
  "type": "wordpress",
  "address": "{base_url}",
  "note": "It can do what your own account can do on the site.",
  "store": {"username": "username", "password": "app_password"}
}
```

| Key | What it is |
|---|---|
| `address` | the site's address, usually `{base_url}`. When it is exactly one `{key}`, that field takes the address the site really answers at, such as the one with `www.` |
| `store` | the fields that take the `username` and the `password`; both are needed, and the password goes into a secret field |

`label` and `note` work as above, and the OAuth keys are refused. `type: "wordpress"` also suits a
module for a WordPress plugin whose API takes application passwords, such as a shop's: name its two
fields in `store`.

Both ask the site first whether it offers this. When it does not, the form says why and asks for
the password instead: a WordPress older than 7.0, application passwords turned off, a closed API, an
address that is not encrypted (except on the local network), or no login flow. WordPress sends the
browser back to this computer, so that button needs the app opened on it. Nextcloud does not, so its
button works anywhere. See [Signing in with one
button](security-model.md#signing-in-with-one-button) for who sees the password.

## Recognising a script

In language 23 a module can declare `script_signs`. Each sign describes one way to recognise
a system locally. Translate `is` in the module's catalog.

```json
"script_signs": [{
  "is": "an example directory",
  "words": ["directory-client", "*-DirectoryUser"],
  "addresses": ["directory.example.org", "*.directory.example.org"],
  "paths": ["/directory/v1/"],
  "options": {"--host": "host", "--password": "password"},
  "set": {"directory_type": "standard"}
}]
```

Give at least one of `words`, `addresses` or `paths`. Words match whole commands or module
names in any case, with at least three letters and an optional `*` at one end. Addresses
match a scheme ending in `://`, a host or a host suffix starting with `*.`. Paths match part
of a web address. The path can also follow a variable, as in `"$SITE/directory/v1/users"`
or `base + "/directory/v1/users"`. The address that variable holds then goes to the same system.

When several signs fit one address, the most specific one wins:

1. A path. A longer path wins over a shorter one: `/api/v4/posts` over `/api/v4/`.
2. A word, when its command or client is given the address as its first argument or after a name such as
   `--server` or `url=`, or when a variable named by the word holds it.
3. A whole host.
4. A host suffix. A longer one wins over a shorter one.
5. A scheme.

So `/wiki/rest/api/` wins over `*.example.org`. When one variable is followed by the paths of two systems,
both are listed. An address that goes to a system this way is not listed under `rest` as well. A word inside
a web address does not count.

Options map the argument after a switch to a connection field. A secret
field marks that value as a sign-in. Fixed settings in `set` must name non-secret fields.
Use `given` for a file the person supplies, and `rest` for addresses no other sign claims.
These lists contain no expressions and cannot run code.

## Recognising a system

`recognise` lets incentru say which system answers at an address a person typed ("This is a
WordPress site with a shop.") and fill in its form. Any kind of module may have it. It needs
`"language": 13`.

```json
"recognise": {
  "is": "a WooCommerce shop",
  "with": "a shop",
  "on": "wordpress",
  "home": "text.contains('/plugins/woocommerce/')",
  "path": "/wp-json/?_fields=namespaces",
  "if": "'wc/v3' in get(body, 'namespaces', [])",
  "set": {"base_url": "address"}
}
```

| Key | What it is |
|---|---|
| `is` | the system in a sentence, with its article: "This is a WordPress site." Required, and translatable |
| `home` | true when the page at the address shows the system |
| `path`, `if` | one more page of the site, starting with `/`, and what is true of it when the system is there. It is read only when `home` does not say so, so give `home` when you can |
| `on`, `with` | for a part of another system: the key of that system's connector, and how the part reads after it ("with a shop"). It is looked for only where that system was found |
| `set` | the fields the address fills in, none of them secret. Left out, `base_url` takes `address` |

A module needs `home`, or `path` and `if`, or all three. `home`, `if` and the values of `set` are CEL
with the [helper functions](connector-language.md) and these variables, all about one page:

| Variable | What it is |
|---|---|
| `status` | the answer's status, such as `200` |
| `headers` | its headers, with names in lower case |
| `text` | the page as text, at most its first 1 MiB |
| `body` | the page as JSON, or `null` when it is not JSON or is longer than 1 MiB |
| `host` | the host that answered, such as `acme.helpdesk.example` |
| `address` | the address of the site or the folder the system is in, without a slash at the end |

They see no connection. A rule that fails counts as "not this system". Look for something only this
system shows: a rule that is true of other sites names the wrong system. Ask for a short page: the whole
`/wp-json/` of a site with many plugins is longer than 1 MiB, and `?_fields=namespaces` keeps the one
list the rule above reads.

incentru reads only the address the person typed, and where its first page sends: at most 16 pages,
within 12 seconds, with no cookie and no sign-in. A site on the internet can't send it to an address
on the local network. The marketplace's index carries the rule, so incentru also recognises a system whose
integration is not installed yet.

## Actions

```json
"actions": {
  "list_tickets": {
    "title": "List tickets",
    "description": "Lists the tickets in a status, newest first.",
    "read_only": true,
    "input_schema": {"type": "object", "properties": {"status": {"type": "string"}}},
    "output_schema": {"type": "object", "properties": {"tickets": {"type": "array", "items": {...}}}},
    "classes": {"assignee": "personal"}
  }
}
```

A declarative module's actions can also carry `preview`, `undo` and `undo_note`, which say how to
show a change before it runs and how to undo it, and `says`, the change in one sentence; see
[Showing a change before it runs](connector-language.md#showing-a-change-before-it-runs) and
[Say the change in one sentence](connector-language.md#says-the-change-in-one-sentence).

| Key | What it is |
|---|---|
| `title`, `description` | what the action does, for people and AI tools |
| `read_only` | the action only reads. Actions that change the target wait for approval where the owner asks for it, and are skipped in a dry run |
| `always_approve` | every change the action makes waits for the user's approval in the app, whatever the owner's locks say: for changes that cannot be taken back. Not for a `read_only` action; a declarative module needs language 3 (see [Changes that always wait for approval](connector-language.md#changes-that-always-wait-for-approval)) |
| `input_schema` | a JSON Schema object describing the input; AI tools get it as the tool's input. Every name in `required` is described in `properties` |
| `output_schema` | a JSON Schema object describing the output |
| `classes` | what the output's fields hold, by lower-case name (see [Privacy](#privacy)) |
| `about` | what the action is about: a kind from the index, such as `page`, or the label of one of the module's index lists. The app groups a system's actions by it. Give it only where the app can't tell: without it, an action is about the list it fills, else the first person or thing its form takes, else the list its key names (`create_coupon` and Coupons). Needs language 10 |
| `expert` | the action asks for something only a specialist knows, such as a raw request, a query or a directory name. The app shows it apart, under "For experts". Needs language 10 |
| `at_once` | how many of the action may run at the same time in a task that goes through a list, from 1 to 8. Without it they run one after another, which every system can take. Needs language 21 |
| `makes` | the action makes something new. Give it only where the key does not say so: an action named `create` or `add`, or whose name starts with `create_`, counts as one. A task then says "will be made" and not "will change". Needs language 21 |
| `removes`, `turns_off` | the action removes something, or turns it off. Give one only where the key does not say so: an action with a word such as `delete`, `remove`, `revoke` or `cancel` in its key counts as one that removes, and one with `disable`, `deactivate`, `suspend`, `block`, `lock`, `archive` or `turn_off` as one that turns off. A task's [`stop_if`](tasks.md#stop-when-too-much-would-change) counts by it. Not for a `read_only` action or one that `makes`. Needs language 25 |
| `parts` | how a list that is longer than one answer is read on, as `{"ask": "page", "first": "", "next": "next"}`: the input that asks for a part, what it holds for the first one, and the output that holds what to ask for next. Give it only where the names do not say so: an output `next_page` goes into an input `page` (and `next_cursor` into `cursor`, `next_offset` into `offset`), and `more` with an input `offset` skips what was read. A task that reads a [table](tasks.md#tables) reads every part. Needs language 22; only for `read_only` actions |

A declarative action adds the keys of the declarative language (`defaults`, `require`, `checks`,
`vars`, `requests`, `output`); see [The declarative language](connector-language.md).
Its `input_schema`'s `required` is its `require`.

A declarative module's top-level keys, beside the identity and the form: `base_url`, `timeout_s`,
`verify_tls`, `ca_cert`, `client_cert` and `client_key` (a client certificate), `auth`, `headers`,
`retry`, `checks`, `error_message`, and the `test`, `discover`, `classify` and `search`
operations. `$schema` may name a JSON Schema for editors; incentru ignores it. Each is described in
[The declarative language](connector-language.md).

## Capabilities

Besides its actions a connector may have optional operations. A module lists the ones it has in
`capabilities`, and the app shows them:

| Capability | What it does |
|---|---|
| `test` | checks that a connection works: it reaches the system and signs in. It may return `system_version`, the version of the system it reached, which incentru compares with the versions the release was tested against (see [Integrations](integrations.md#tested-system-versions)) |
| `discover` | describes the system's structure (entity kinds, attributes, containers), never records |
| `classify` | reads from the system's schema the fields it can return and, where the schema says, what they hold, such as the attributes it marks confidential |
| `search` | looks up entities by text, for pickers |
| `poll` | reports what changed since a cursor, for triggers |

A declarative module has `test`, `discover`, `classify` and `search` when it has the matching sections. A
builtin module has what its Go code implements, and the check compares the two.

## Privacy

```json
"privacy": {
  "classes": {"requester_email": "personal", "id": "identifier"},
  "kinds": {"cn": "name"},
  "outside_content": true,
  "controls": [
    {
      "key": "ticket_text",
      "title": "Ticket text",
      "help": "How the model reads what people write in tickets.",
      "fields": ["subject", "description"],
      "rules": ["standin", "summary", "record", "real"],
      "default": "summary"
    }
  ],
  "preset": "hide-people",
  "defaults": {"text": {"rule": "record", "why": "Tickets name the people who raised them."}}
}
```

- **`classes`** give fields a class, by lower-case name: `credential` (never sent), `personal`,
  `identifier`, `text` (free text a person wrote) or `organisational` (identifies nobody, sent as it
  is at the `masked` level). An action's `classes` add to the module's.
- **`kinds`** name the placeholder a field's value hides behind: `email`, `phone`, `name`, `group`,
  `id` or `value`. Without one, the field's name decides.
- **`outside_content`** says the system holds text that people outside an AI session can write,
  such as tickets and messages; a connection can say otherwise.
- **`controls`** are choices the owner makes for a group of fields at once, on each connection,
  shown above the connection's fields in the app's Privacy screen. `key` is lower-case and
  unique in the module; `title` and `help` are what the owner reads; `fields` are lower-case
  output fields; `rules` are the rules offered, in order, from `never` (left out), `standin` (a
  placeholder), `hints` (a placeholder with facts that name nobody, for personal details and
  identifiers: see [Masking](masking.md#hidden-with-hints)), `summary` (a summary written on the machine), `record` (the text with the people
  the record holds as placeholders) and `real` (as written). A control with `never` among its rules
  can keep an entity's records from the model altogether. Choosing a rule sets it on each field for
  that connection; a credential is still never sent and the machine's minimum still applies. The
  check refuses a control without a key, title, fields or rules, an unknown rule, a key used twice,
  `hints` as its `default` or on a field classed `text` or `organisational`, and a field that is a credential, has a secret-shaped name or is not an output field of any
  action (or named in `classes`).
- **`preset`** is the privacy preset recommended for the module's connections: `hide-everything`,
  `hide-people` or `hide-personal` ([Masking](masking.md#what-your-ai-may-see)). `show-everything`
  is refused: only the owner chooses it.
- **`defaults`** change the preset for one kind of field, by class: `identifier`, `text` or
  `organisational`, each with a `rule` (`never`, `standin` or `real`; for `text` also `summary` or
  `record`) and a `why`, one short sentence the owner reads under the toggle. Personal details and
  credentials keep the preset's rule.
- A control's **`default`** is the rule recommended for it, one of its `rules`.

New connections follow the owner's choice for every system, initially Hide everything. The app
can suggest up to two plain fields the recommendation would show. A field is suggested when its schema
has an `enum`, when a reading action takes it as an input and lists records with a field of that name (dates and
`x-kind` inputs don't count),
or when a ready-made task uses it in a condition. Its `title` is the name the person reads. A missing
preset means Hide people for this purpose. The owner can apply the full recommendation with "Use the recommended
settings". Recommended per kind of system
(`category`):

| Category | Recommended |
|---|---|
| directory, identity, hr, database, helpdesk, chat, mail, shop, payments, crm, accounting | `hide-people` |
| issues, code, monitoring, alerts, assets | `hide-personal` |
| website | `hide-people`, with `defaults` showing the text of public posts and pages (`real`) |
| documents | `hide-people`, with a control for page and article text defaulting to `record` |

A module's classes and kinds apply **on its own connections only**. A field's class comes from:

1. what the system's schema says, where the connector can read it (`classify`);
2. the connector's module, on its own connections;
3. you, in the app or with `incentru settings masking --class`;
4. values profiled on this machine;
5. an optional local model's reading of the field's name and description;
6. incentru's defaults, on every connection: secret-shaped names are credentials, the default plain
   fields (`status`, `count`, `department`, ...) are organisational and the common free-text fields
   (`description`, `note`, `comment`, ...) are text ([Masking](masking.md#what-a-field-holds) lists
   them).

The strictest class wins (values and the local model only make a field stricter), and a credential is never sent, whatever any source says. A field no
source classes is personal. Every field an action's `output_schema` names that holds values (an
object with properties, or a list of such objects, is a container and takes the classes of the
fields inside) has a class from the action, the module or the defaults.

### The `classify` section

A declarative module can read its system's schema with a `classify` section. It is written like
`discover`: `requests` and `output`. The output is `{"fields": [...]}`, one entry per field the
system can return:

```json
"classify": {
  "requests": [{"name": "profile", "method": "GET", "path": "'/users/profile'"}],
  "output": "{'fields': objects(get(r.profile.body, 'attributes', [])).map(a, {'name': text(a.name), 'description': text(get(a, 'displayName', '')), 'class': 'email' in get(a, 'validations', {}) ? 'personal' : '', 'kind': 'email' in get(a, 'validations', {}) ? 'email' : ''})}"
}
```

This one reads a user profile that lists `attributes`, and classes those checked as email
addresses. The bundled `scim`, `keycloak` and `entra_id` modules have complete examples. An entry
has these keys:

| Key | What it is |
|---|---|
| `name` | the field's name; names are matched in lower case |
| `type`, `description` | what the schema says, shown in the catalogue |
| `class` | `credential`, `personal`, `identifier`, `text` or `organisational`, only where the schema says what the field holds |
| `why` | the reason for `class` |
| `kind` | the placeholder kind: `email`, `phone`, `name`, `group`, `id` or `value` |

A field with no `class` is listed only: it appears in the field catalogue and takes its class from
the other signals. A field listed twice keeps the stricter class. The schema is read when the
connection is tested or first used, at most once an hour and within 10 seconds, and never reads
records. A module with the section lists `"classify"` in its capabilities, and the check requires
the two to agree.

## Recommendations

`recommendations` are next steps the app suggests on a connection of the module, each when one
of the connection's settings is in a given state. The app shows them with its own
recommendations, on the connection's page and in the Checklist in Settings, with a button that
opens the connection.

```json
"recommendations": [
  {"key": "region", "message": "Choose the region your account is in, so requests stay in it.",
   "action": "Edit connection", "field": "region", "when": "empty"},
  {"key": "legacy-api", "message": "The legacy API is going away: switch the API version to v2.",
   "field": "api_version", "when": "equals", "value": "v1"}
]
```

| Key | What it is |
|---|---|
| `key` | names the recommendation, lower case and unique in the module |
| `message` | what the owner reads: one short sentence, what to do and why; the app puts the connection's name before it |
| `action` | the button's label; `Open the system` when left out |
| `field` | the key of a setting in `connection.fields` |
| `when` | `empty` (the setting has no value), `set` (it has one) or `equals` (it is `value`) |
| `value` | the value, for `equals` |

A secret setting may be checked only for `empty` or `set`: its value never reaches a
recommendation.

## Tasks

`tasks` are jobs people commonly want done in the system. A task is one of two things, or both:

- a **request**: text the person copies into their AI tool. The app lists requests on Tasks for
  each connection of the module, with a button that copies them. A task with only a request is a
  suggestion; incentru does not run it.
- **steps**: actions incentru runs itself, one after the other, after showing the person every
  change and getting their OK. The person fills in the task's inputs first. Tasks with steps are
  run from the app, from `incentru tasks`, or by an AI tool through `run_task`, always under the
  owner's locks and approvals (see [Tasks](tasks.md)).

A task needs a request, steps or both. Tasks with `inputs`, `steps`, `recipe`, `description` or
`family` need `"language": 6`.

A task that does a job other systems have too can name it with `job` (language 14). incentru then shows the
job once, and runs each system's task on the systems the person chooses:

| `job` | The inputs the task declares, with these keys and types |
|---|---|
| `set_password` | `person` (person, required), `password` (password, required) |
| `unlock`, `turn_on`, `turn_off` | `person` (person, required) |
| `change_groups` | `person` (person, required), `add_to` (group), `remove_from` (group) |
| `add_person` | any: a new account needs different things in each system, so the person chooses one |

Such a task has steps and no `recipe`, and may have optional inputs of its own, which take their defaults
when the job runs. It may not require anything else. Without `job`, incentru knows the job of a
task about one person by a usual key, such as `new_password`, `reset_password`, `unlock`, `offboard` or
`change_groups`.

```json
"tasks": [
  {"key": "unlock", "title": "Unlock an account",
   "request": "In {system}, unlock the account of Mei Chen and tell me when it's done.",
   "actions": ["search", "unlock"]},
  {"key": "close_ticket_for_leaver", "title": "Close a leaver's open tickets",
   "description": "Find the tickets a person asked for and close them with a note.",
   "family": "helpdesk",
   "inputs": [
     {"key": "person", "label": "Who is leaving", "type": "person", "required": true},
     {"key": "note", "label": "Note for the tickets", "type": "long_text",
      "default": "Closed because the requester has left Example Org."}
   ],
   "steps": [
     {"key": "find", "title": "Find their open tickets", "action": "list_tickets",
      "input": {"requester": "input.person.email", "status": "'open'"},
      "show": {"label": "Open tickets", "rows": "out.tickets",
               "columns": [{"label": "Ticket", "value": "row.id"},
                           {"label": "Subject", "value": "row.subject"}]}},
     {"key": "close", "title": "Close each ticket", "action": "close_ticket",
      "when": "input.person.found && steps.find.ok",
      "each": "steps.find.out.tickets",
      "input": {"ticket_id": "item.id", "comment": "input.note"},
      "expect": "out.status == 'closed'",
      "undo": {"action": "reopen_ticket", "input": {"ticket_id": "input.ticket_id"}}},
     {"key": "check", "title": "Check nothing is left open", "action": "list_tickets",
      "wait_days": 1, "optional": true, "off": true,
      "input": {"requester": "input.person.email", "status": "'open'"},
      "show": {"label": "Still open", "value": "size(out.tickets)"}}
   ]}
]
```

| Key | What it is |
|---|---|
| `key` | names the task: lower-case letters, digits and `_`, unique in the module |
| `title` | what the person wants, in a few words; at most 60 characters |
| `description` | one sentence on what the task does; at most 140 characters |
| `family` | where the app groups it: `website`, `shop`, `people`, `files`, `helpdesk`, `messages`, `devices` or `reports` |
| `recipe` | the key of a ready-made task this one joins (see [Recipes](#recipes)) |
| `for` | up to 4 words for what the task does, such as `["book_room"]` (see [Words](#words)). Needs `"language": 28` |
| `request` | the text that is copied; at most 400 characters. `{system}` is replaced by the connection's name, and no other `{...}` is allowed. Optional when the task has steps |
| `actions` | the keys of the actions the request uses. When one of them changes something, the app says the change waits for approval |
| `inputs` | what the person fills in; at most 8 |
| `steps` | what incentru runs; at most 16 |
| `sign_in` | a CEL text over `conn`: the address where a new person signs in, for the welcome message. Only on a task that joins `someone_joining`. Needs `"language": 11` |
| `fits` | the states of an account the task is for: `off` (turned off or suspended) or `two_step_off` (signs in without a second step). Needs `"language": 8` |

A module has at most 24 tasks.

On the page of a person or a thing, the app offers the tasks that have an input of its kind and
run on a system it is in, with that input already filled in. A task with `fits` is also offered on
the person's account in this system when the account is in one of those states, such as
`"fits": ["off"]` on a task that turns an account back on.

### Inputs

Each input has a `key` (lower-case letters, digits and `_`), a `label` and optional `help`, `required`
and `default`. `type` is one of:

| Type | What the person gives |
|---|---|
| `text`, `long_text` | words |
| `number`, `yes_no`, `date`, `datetime` | a number, a yes or no, a day, a day and time |
| `list` | several values |
| `choice` | one of `options` (required for this type) |
| `period` | `{from, to}`, with the options `this_month`, `last_month`, `last_7_days` and `last_30_days` |
| `password` | a secret. It is never written down, so a task that asks for one runs at once and cannot be scheduled |
| `new_password` | nothing: incentru makes a password, a different one for each system, just before the step that sends it, and shows it to the person once. A step may only pass it on as it is (`"password": "input.password"`). Needs `"language": 11` |
| an index kind, such as `person`, `order`, `page`, `file`, `device` | a person or thing picked from the list incentru keeps ([Find people and things](find.md)) |

A `datetime` reaches the steps as RFC 3339 text with seconds and a time zone, such as
`2026-12-20T09:00:00+02:00`. When the person gives a day and time without a time zone, as the form in
the app does, it is the time on this computer's clock, with the offset it has on that day, so summer
time counts. A value that already has a time zone stays as given. For a system that takes a time on its
own clock, without a time zone, a step passes on the day and time as they were typed with
`input.at.substring(0, 16)`.

A `number` or `yes_no` left empty, with no `default`, reads as `0` or `false` in the steps'
expressions. Where a step only passes it on (`input.days`, `int(input.days)`), the step leaves it out
instead, so the action's own `defaults` apply, and the form shows that default.

An input that a step's expression compares with part of a field, as `u.email.contains(input.word)` or
`u.created >= input.since` do, is a filter. An AI tool can't give it where the privacy settings hide that field
from it; the person can. There is nothing to declare. Comparing whole values (`==`, `!=`, `in`) is not a filter,
so write `u.email == input.email` where the whole value is meant. Make a filter optional, so that an AI tool can
run the task without it. See
[Tasks with a filter of their own](security-model.md#tasks-with-a-filter-of-their-own).

### Steps

A step runs one action of the module. Its keys:

| Key | What it is |
|---|---|
| `key` | names the step: lower-case letters, digits and `_`, unique in the task |
| `title` | what the step does, at most 60 characters |
| `action` | the action it runs |
| `input` | the action's input: each key is a [CEL](connector-language.md) expression |
| `when` | a CEL expression that must be true for the step to run |
| `each` | a CEL list (at most 200 items); the step runs once per item, with `item` bound. A longer list is cut, and the person sees how many of how many are included |
| `optional`, `off` | the person may turn the step off; with `off` it starts turned off |
| `expect` | a CEL expression over `out`; when false the step counts as failed, which makes it a check |
| `after_failure` | the step runs even when an earlier step of the task failed. A failure in another system never stops a task's steps |
| `wait_days` | wait 1 to 90 days after the step before it before running |
| `admin` | the step gives administrator rights. It must be `optional` and `off`, so it runs only when the person ticks it, and the check names what is left out. Needs `"language": 11` |
| `taken` | for a step that only reads: a CEL text over `input` and `out` that gives the login or address already in use in the system, or `""` when it is free. The task doesn't start while one is in use. Needs `"language": 11` |
| `undo` | `{action, input}` that takes the step back; `input` can read `input` (as the step sent it), `out` and `before` |
| `show` | for a step that only reads: `{label, value}`, or `{label, rows, columns: [{label, value}]}` for a table; `rows` is a CEL list over `out`, and each column's `value` reads its row as `row` (not `item`) and can call [`signs`](connector-language.md#signs-of-a-spam-sign-up) |

Expressions read:

| Name | What it is |
|---|---|
| `input` | the task's inputs, bound for this connection. A `person` becomes `{found, name, email, login, id, groups}` of their account in this system; a thing becomes `{found, id, title, state, url, system, kind}`. Other inputs are their values |
| `steps.<key>` | an earlier step: `{ok, ran, out}`. For a step with `each`, `out` is a list. Naming a step that does not come earlier is an error |
| `conn` | the connection's settings, without secrets |
| `item` | the current item of `each` |
| `out` | the step's own output, in `expect` and `undo` |
| `now` | the time the task was worked out, the same in every step of a run, as RFC 3339 text such as `2026-12-18T08:00:00+01:00`. `day(now, -30)` is the date 30 days ago. Needs `"language": 14` |

`now` is the time at which the person was shown what the task will do. It stays the same for the whole
run, also when the task starts later or a step waits with `wait_days`, so every step counts from the
same day. For example, a step that finds the deals nobody has changed for 30 days:

```json
{"key": "find", "title": "Find the quiet deals", "action": "list_deals", "input": {"changed_before": "day(now, -30)"}}
```

[Watches](#watches) says more about `day(...)`.

A step that is not `undo`-able in the task can still be taken back: when its action declares
`"undo": "<key>"`, that action undoes it, with the input the step sent, or with the input the
action's `{"action", "input"}` undo builds from the step's `input`, `out` and `before` (language
9). An `undo` must name an action that changes something, and a step whose action says
`"undo": false` has none. A password the run no longer keeps is left out of the undo's input when
the undo action's `input_schema` does not list that field, so it does not stop the undo. A step's
`undo` without `input` also gets the input the step sent, so `incentru connector check` refuses it
when its action requires an input the step does not give.

An action that changes something may return `"changed": false` when the system already was as
asked, such as adding someone to a group they are already in. incentru then keeps no undo for that
step, and the step shows "Nothing changed: it was already so.": undoing the task leaves the system
as it was before the task ran.

Before anything changes, incentru runs the reads that come before the first change, and shows a
preview of every step's change. A step that depends on an earlier one is shown as "worked out when
it runs".

### Sending email

A connection can carry reports, the morning summary and messages when its module has an action `send`
whose inputs include `to`, `subject` and `body`. `to` is given as a list when its type allows an
`array`, otherwise as one text with a comma between addresses. When the input `attachments` is there
too, a report's PDF goes along, as `{name, content_type, data}` with `data` in base64.

A module that sends mail only from an address its owner must choose declares the connection field
`mail_from`. Until that field is filled in, incentru does not offer the connection for email.

### Recipes

A recipe is a ready-made task that incentru ships, with its own title, inputs and place in the
app: `update_website` (Update the website safely), `refund_order` (Refund an order),
`someone_leaving` (Someone is leaving), `someone_joining` (Someone is joining), `changing_team` (Someone changes team), `announcement` (Send an announcement) and `report` (Monthly
report). A module joins one with `recipe`, and contributes the steps that do that job in its system.
Incentru puts the steps of every connection that joined into one task, and asks the recipe's inputs
once. A joining task takes the recipe's inputs and declares none of its own. One more ready-made
task, `administrators` (Who is an administrator?), has no steps and can't be joined: incentru
answers it from the list of people it keeps.

```json
{"key": "turn_off_account", "title": "Turn off their account", "recipe": "someone_leaving",
 "steps": [
   {"key": "disable", "title": "Turn off the account", "action": "disable_user",
    "when": "input.person.found", "input": {"id": "input.person.id"}},
   {"key": "groups", "title": "Remove them from each group", "action": "remove_from_group",
    "optional": true, "when": "input.person.found",
    "each": "input.person.groups",
    "input": {"group": "item", "id": "input.person.id"}}
 ]}
```

A task that joins `someone_joining` makes the account of a new person:

```json
{"key": "joining", "title": "Make their account", "recipe": "someone_joining",
 "sign_in": "conn.base_url",
 "steps": [
   {"key": "login", "title": "Check that the login is free", "action": "find_user",
    "input": {"login": "input.login"}, "taken": "out.found ? input.login : ''"},
   {"key": "create", "title": "Make the account", "action": "create_user",
    "input": {"name": "input.first_name + ' ' + input.last_name", "login": "input.login",
              "email": "input.email", "password": "input.password"},
    "undo": {"action": "delete_user", "input": {"id": "out.id"}}},
   {"key": "groups", "title": "Add them to the same groups", "action": "add_to_group",
    "optional": true, "each": "input.colleague.groups",
    "input": {"group": "item", "id": "steps.create.out.id"}},
   {"key": "admin", "title": "Give them administrator rights", "action": "add_to_group",
    "optional": true, "off": true, "admin": true, "each": "input.colleague.admin_groups",
    "input": {"group": "item", "id": "steps.create.out.id"}}
 ]}
```

- Its inputs are `first_name`, `last_name`, `login`, `email`, `colleague`, `device`, `start` and
  `password`. `login` and `email` are always filled in. Where people sign in with their address,
  `login` is the address. A login that starts with `@`, such as `@ada:example.org`, is not one.
- `colleague` is the person's account in this system, with `admin` (whether it has administrator
  rights), `admin_groups` and `roles` besides the fields every `person` has. `groups` and `roles` leave
  out the ones that give administrator rights: use `admin` and `admin_groups` for those, in a step with
  `admin`.
- incentru knows a group gives administrator rights from its name, or from `admin` in the group's
  fields in the module's `index`, which also needs `"language": 11`.
- incentru looks for the login and the address in its list of the system's people, and the task does not
  start here while one is in use. It compares only what a step that changes something passes on directly, as
  `input.login` or `input.email`. A task that adds someone who is already there, for example to channels,
  finds them in a step that reads and passes on the id it found. Add a step with `taken` when the
  system can say it itself.
- The action that makes the account may return `login`, when the system signs people in with another
  name than it was given, and `must_change: true` when it asks for a new password at the first sign-in.
  When the person may not sign in, it returns `can_sign_in: false`: incentru then shows no password for
  the system and leaves it out of the welcome message.

A task that joins `changing_team` moves someone from the groups of one team to those of another. It needs
`"language": 15`:

```json
{"key": "changing", "title": "Change their groups", "recipe": "changing_team",
 "steps": [
   {"key": "leave", "title": "Take them out of the old team's groups", "action": "remove_from_group",
    "optional": true, "each": "input.person.old_groups",
    "input": {"group": "item", "id": "input.person.id"}},
   {"key": "leave_admin", "title": "Take away their administrator rights", "action": "remove_from_group",
    "optional": true, "after_failure": true, "each": "input.person.old_admin_groups",
    "input": {"group": "item", "id": "input.person.id"}},
   {"key": "join", "title": "Add them to the new team's groups", "action": "add_to_group",
    "optional": true, "after_failure": true, "each": "input.person.new_groups",
    "input": {"group": "item", "id": "input.person.id"}},
   {"key": "join_admin", "title": "Give them administrator rights", "action": "add_to_group",
    "optional": true, "off": true, "admin": true, "after_failure": true, "each": "input.person.new_admin_groups",
    "input": {"group": "item", "id": "input.person.id"}}
 ]}
```

- Its inputs are `person` and `colleague`, someone in the new team. incentru compares the two and gives the
  steps four lists of group ids on `input.person`, so a module never works them out itself:
- [Bring someone up to date](tasks.md#bring-someone-up-to-date) uses the same steps to change the groups of one
  person, when they read nothing of `input.colleague` and no earlier step. Without them it uses the module's own task that takes a
  `person` and a group as `add_to` or `remove_from`.

  | List | The groups |
  |---|---|
  | `old_groups` | the person is in and the colleague is not |
  | `old_admin_groups` | the same, for those that give administrator rights |
  | `new_groups` | the colleague is in and the person is not |
  | `new_admin_groups` | the same, for those that give administrator rights. A step that changes something with it needs `admin` |

- The lists come from the module's `index`, which must say who is in which group: `members` of a group, or
  `groups` of a person. A system is left out when either has no account there, when the colleague's is turned
  off, or when incentru could not read every person, every group and who is in each. An `index` that asks for
  the members of one group at a time reads those of 500 groups, so a system with more is left out: give
  `groups` on the person or `members` on the group's row where the system can.
- Leave groups out of the `index` that the system fills by a rule: nobody can be added to them or taken out.
- Both actions should return `"changed": false` when the group already is as asked, name each other in `undo`,
  and have a `preview` that names the group.
- `after_failure` on the later steps adds the new groups also when one of the old ones can't be left.

A task that joins `report` may only have steps that read: every step shows its result with `show`,
and the results appear at once. The ready-made reports `helpdesk_report` (Weekly helpdesk report)
and `website_report` (Website report) take their parts from the tasks that join `report`: a task
joins only `report`, and its `family` (or, without one, the module's `category`) says which reports
show it. Each system's reads become a section of the report's page:

- a `show` with `value` is one figure;
- a `show` whose `rows` is a list written out, such as `[out]`, is one figure per column;
- any other table is a short list, of at most 10 rows.

Use the period input's `from` and `to` in the steps' input (`input.period.from`): incentru runs the
steps again for the period before and compares each figure that is a number. See
[Reports](reports.md).

### Words

A task's `for` says in a word what it is for. A task that asks for every system with the word runs it, and tasks of
several systems with the same word are shown as one. The keys of the jobs and the recipes above are words too: a task with
that `job` or `recipe` has the word already.

```json
{"key": "book", "title": "Book a meeting room", "for": ["book_room"],
 "inputs": [{"key": "room", "label": "Which room", "type": "text", "required": true}],
 "steps": [{"key": "book", "title": "Book the room", "action": "book", "input": {"name": "input.room"}}]}
```

- A word is lower-case letters, digits and `_`, 2 to 41 characters, starting with a letter. incentru need not know it: modules
  that use the same one work together.
- The task declares its own inputs. For a word incentru describes, those the word requires must be among them, with the same key
  and type. For any other word, the inputs with the same key and type in every system are asked once.
- `family` and a watch's `topic` can be words incentru does not know, with `"language": 28`. They then show the word itself as
  the title.
- An input of type `person` can have `like`, the key of another `person` input: the steps then get the four lists of groups
  described under [Recipes](#recipes) on it. Needs `"language": 28`.

### Writing the words

The titles, labels, help and descriptions are read by people who have never opened the system's
admin screens. Use plain words and the system's own names for things, write a title as what the
person wants ("Unlock an account"), and a label as what to fill in ("Who is leaving"). Use invented
names in examples. `translations` can carry each of these texts in other languages.

### The form of an action

People run every action from a form incentru makes from its `input_schema`. The form shows the inputs
in the order the file has them, the required ones first, so write them in the order a person fills
them in. At most four inputs show at once unless more are required; the others, and those that say
which part of a list to read or take an object, are under "More options".

These keywords in a property are for the form and for the tasks people make. AI tools never get them, and an older incentru
ignores them, so they need no language version, except where the table says so:

| Keyword | What it is |
|---|---|
| `title` | the label: what to fill in, in at most four words and 40 characters. Without it the label is the key in words |
| `x-help` | the help under the label, for a person. Without it, the `description`, which is written for the AI tool |
| `x-options` | names an `enum`'s values for people, as `{"so_so": "Not sure"}`. Without it, the value in words. For a list whose `items` have an `enum`, the person ticks the values, and `x-options` names those |
| `x-kind` | the value is picked from the index: `person` or another kind. A list of kinds, such as `["page", "post"]`, takes any of them; `person` stands on its own. With `"type": "array"` the person can pick several |
| `x-list` | the label of the index list to pick from, for a module that has several lists of one kind |
| `x-field` | which of the picked thing's values is sent: `id`, `email` or `login`; `email` for people, `id` for other kinds. For anything but a person also `title`, or `ref`, which the list must map (both `"language": 18`) |
| `x-within` | the key of the input that holds what the picked thing is inside, such as the repository of an issue. Every list the input picks from must map `within` (`"language": 19`) |
| `x-more` | `true` puts the input under "More options", `false` keeps it out |
| `x-long` | `true` gives a text a field of several lines |
| `x-query` | the text has a grammar of its own: `ldap` for an LDAP filter, `dn` for a distinguished name, `sql` for a statement. A person's task that puts a value into it escapes the value, and puts none into `sql` (`"language": 21`) |

`"format": "date"` and `"format": "date-time"` give a calendar.

A change without a `preview` of its own is shown to the person as its form is: the inputs by their
`title`, choices by their names, and a picked thing by its name in the index. `title`, `x-help` and
`x-options` can also stand in the properties inside an object or a list's `items`; `title` and
`x-options` name those values in the same preview. `translations` can carry all of them.

```json
"input_schema": {
  "type": "object",
  "properties": {
    "order_id": {"title": "Order", "type": "integer", "x-kind": "order", "description": "the order's id"},
    "note": {"title": "Note", "x-long": true, "type": "string", "description": "the text of the note"},
    "to_customer": {"title": "Tell the customer", "x-help": "Also sends the note to the customer.",
                    "type": "boolean", "description": "true emails the note to the customer"}
  },
  "required": ["order_id", "note"]
}
```

Some calls name a thing by something other than its id. `"x-field": "title"` sends the title of the
picked thing, and `"x-field": "ref"` the `ref` of its [index entry](connector-language.md#index).
What a person types instead of picking is sent as they typed it.

```json
"language": 18,
"input_schema": {
  "type": "object",
  "properties": {
    "repository": {"title": "Repository", "type": "string", "x-kind": "other", "x-list": "Repositories",
                   "x-field": "title", "description": "the repository, as owner/name"},
    "client_id": {"title": "Client", "type": "string", "x-kind": "other", "x-list": "Clients",
                  "x-field": "ref", "description": "the client ID"}
  }
}
```

A number often says which thing is meant only together with the place it is in: issue 12 of one
repository is not issue 12 of another. Such an action takes both, and `x-within` on the issue names
the input that holds the repository. In the index, the issue's `within` is the value that input is
sent, here `row.repository` as `owner/name`:

```json
"language": 19,
"input_schema": {
  "type": "object",
  "properties": {
    "issue_number": {"title": "Issue", "type": "integer", "x-kind": "issue", "x-list": "Issues",
                     "x-field": "ref", "x-within": "repository", "description": "the issue's number"},
    "repository": {"title": "Repository", "type": "string", "x-kind": "other", "x-list": "Repositories",
                   "x-field": "title", "description": "the repository, as owner/name"}
  },
  "required": ["issue_number", "repository"]
}
```

- Picking the issue fills in the repository. With a repository filled in, only its issues are offered.
- A picked issue that is not in the repository of the form is refused before anything is sent. So is
  one whose `within` is empty. A repository typed by the title that only one thing in its list has
  counts as that one, and is sent as the value the input takes.
- A number a person types is sent as they typed it, for the repository in the form.
- In a list from a file, a number needs the repository too, in a column of its own or the same for
  all the rows. A title that only one issue has is enough on its own.
- In a task a person makes, a number from an earlier step needs its repository from the same place.

`x-within` is for the action's own inputs, not for a value inside an object or a list. `connector
check` refuses an input that sends a `ref` from a list that maps `within` and has no `x-within`.

What an action that reads returns is shown in the order of its `output_schema`, names first and ids
last, so describe the fields a person wants to see first. A row links to the person or thing when the
index has it.

### An answer in sentences

To put a plain answer above a step's table or value, declare `says` in the action's
`output_schema` and return an array of strings under that key. For example:

```json
"output_schema": {"type": "object", "properties": {
  "says": {"type": "array", "items": {"type": "string"}},
  "count": {"type": "integer"}
}}
```

With `{"says": ["All three orders shipped."], "count": 3}`, the person reads “All three
orders shipped.” first. Write each sentence as plain text in the language the person should
read. incentru displays the strings in order, without translating them or interpreting markup.
Keep them short and leave out secrets.

The same declaration can go in the `items` of a top-level list of objects. If the whole
answer has no nonblank sentences, incentru uses the sentences from the first 200 rows of
each such list, in row order. When the whole answer has sentences, those alone appear above
the table. Without sentences the step's usual table or value stands on its own. When several
connections answer together, a sentence that doesn't contain its connection's name starts with it.

### Facts that come when asked for

Some systems keep the same thing in different places, and some don't keep it at all: when somebody last
signed in, for example. An action can give such things as facts. A list input asks for them by name, and
each comes back under its own name:

```json
"input_schema": {"type": "object", "properties": {
  "facts": {"title": "Facts", "type": "array", "items": {"type": "string", "enum": ["last_sign_in", "turned_off"]},
            "x-options": {"last_sign_in": "Last sign-in", "turned_off": "Turned off"}}}},
"output_schema": {"type": "object", "properties": {
  "people": {"type": "array", "items": {"type": "object", "properties": {
    "last_sign_in": {"title": "Last sign-in", "type": ["string", "null"], "format": "date-time", "x-fact": "facts"},
    "turned_off": {"title": "Turned off", "type": ["boolean", "null"], "x-fact": "facts"}}}},
  "not_kept": {"type": "object"}}}
```

`x-fact` (`"language": 24`) is the key of the input that asks. It tells incentru three things:

- The property is there only when the input names it. A task that reads it without asking for it is
  refused when it is saved.
- `null` means that the system doesn't say. A task's condition on a fact that is `null` doesn't hold, not
  even `is_not`, except for `empty`, and the task's check says how many things were left out for that.
  Never give a stand-in such as `0`, 1970 or `false`.
- `not_kept` in the output has `true` under the name of each fact that the system keeps for nobody, as in
  `{"last_sign_in": true}`, so that a task can say so.

## Translations

`translations` carries the module's text in other languages, and the app shows it in the
language it is in. See [Translations](connector-language.md#translations) for the format.

## Index

`index` says what kinds of things the system holds and which read action lists each, so incentru
can keep a list of them on the machine for Find, a person's page and noticed changes. Any kind of
module can have one. See [Index](connector-language.md#index) for the format.

## Watches

`watches` says what is worth telling a person about that incentru can look for in the system, such
as paid orders that have not shipped. [Routines](routines.md) run them: on a schedule, as part of
the morning check, or as soon as the index notices a change. A watch finds items, and the person
reads one sentence about them. Watches need `"language": 7`; a module may have 16.

```json
"watches": [
  {"key": "not_shipped", "title": "Paid orders not shipped", "topic": "orders_not_shipped",
   "read": {"action": "orders_to_ship", "input": {"status": "'processing'"},
            "items": "out.orders.filter(o, o.age_days >= 2)"},
   "says": "{count} paid orders haven't shipped in 2 days", "fix": "complete_shipped"},
  {"key": "paid", "title": "Paid orders", "topic": "paid_order",
   "index": {"kind": "order", "changes": ["added", "state_changed"], "if": "item.state == 'processing'"},
   "says": "{count} new paid orders"}
]
```

| Key | What it is |
|---|---|
| `key` | Lower-case letters, digits and `_`, unique in the module. |
| `title` | What the watch looks for, in a few words (at most 60 characters). Translatable. |
| `topic` | Optional. What it is about, one of the topics below. The ready-made routines pick watches by topic, so a watch with a topic joins them on every connection of the module. |
| `read` | Find the items with a read-only action: `action`, its `input` (each value CEL, with `conn` and `now` bound), `items` (a CEL list over `out`; `out.items` when left out) and `when` (a CEL bool over `out` and `items`: it found something; `size(items) > 0` when left out). |
| `index` | Or find them in the index incentru keeps: `kind` (one of the kinds the module's index lists), `changes` (kinds of noticed change: `added`, `removed`, `state_changed`, `fact_changed`, `turned_off`, `turned_on`, `admin_given`, `admin_taken`, `groups_changed`, `roles_changed`) and `if` (a CEL bool over `item`: `{id, title, state, facts}`, the facts by label, and `now`). With `changes`, the watch finds records that changed so, and a routine can start at once; without them it finds the records there are now. |
| `says` | The sentence the person reads, at most 120 characters. `{count}` is the number of items and `{system}` the connection's name; nothing else is filled in, so no value read from the system reaches the sentence. Translatable. |
| `fix` | Optional. The key of a task of the module, or of a ready-made task, that deals with what was found. |
| `quiet` | Optional. What the person reads when they run the watch and it finds nothing: `one` when it looked at one thing and `many` for several, with the same limits and placeholders as `says`. Here `{count}` is how many things it looked at. With `read`, `count` gives that number (CEL over `out`); with `index`, incentru counts the records of the kind. Without `quiet`, incentru says it in general words. Translatable. Needs `"language": 26` |

Give exactly one of `read` and `index`. The check refuses a watch whose action changes something,
an unknown topic or change, and a sentence with other placeholders, and compiles every expression.
Expressions may use `fact(item, "Total")` (a fact's value, or `""`) and `amount("740.00 EUR")` (the
first number in a text, here `740.0`). `now` is the time the watch runs, as RFC 3339 text such as
`2026-12-18T08:00:00+01:00`, and `timestamp(now)` gives it as a time to compute with. `day(...)`
gives the calendar day of a time as text such as `2026-12-17`, for inputs that take a date:
`day(now, -1)` is yesterday, `day(now, 30)` the day 30 days from now, and
`day(timestamp(now) - duration("12h"))` the day 12 hours ago, in UTC. A time given as text keeps
its own offset, and a date such as `2026-12-01` is that day. `first_name(item.title)` and
`last_name(item.title)` split a person's name: the last word is the last name.

```json
"read": {"action": "failing_runs", "input": {"since": "day(now, -1)"}}
```

The topics:

| Topic | What it means |
|---|---|
| `site_down` | When a website stops answering |
| `site_expiring` | When a certificate or domain is about to run out |
| `dns_changed` | When DNS records change |
| `broken_links` | When new broken links appear |
| `orders_not_shipped` | When paid orders have not shipped |
| `paid_order` | When an order is paid |
| `low_stock` | When stock runs low |
| `new_admin` | When someone becomes an admin |
| `public_files` | When files are open to anyone |
| `person_leaving` | When someone is marked as leaving |
| `person_joining` | When someone new is about to join. The item's title is the person's full name, and its fact `First day` is a date such as `2027-01-11`. Needs `"language": 11` |
| `left_with_access` | When someone who left can still use a system. Needs `"language": 12` |
| `backup_old` | When the newest backup is missing or old |
| `no_two_step` | When accounts have no 2-step sign-in |
| `unused_accounts` | When accounts go unused for 90 days |
| `sign_in_expiring` | When a sign-in secret, token or certificate is about to run out |
| `storage_full` | When storage is nearly full |
| `tickets_waiting` | When tickets wait over a day |
| `unhappy_customers` | When customers rate support badly |
| `runs_failing` | When automatic runs or pipelines fail |
| `security_alerts` | When a security problem is found in code |
| `stale_changes` | When pull requests sit untouched |
| `warranty_ending` | When warranties are about to end |
| `audit_due` | When audits are due |
| `unused_licences` | When paid licences or seats go unused |
| `incidents_open` | When incidents are open |
| `alerts_firing` | When monitoring alerts fire |

With `"language": 28` a topic can also be a word of your own, such as `visitor_waiting`. A routine can watch for it like for
the others.

## What the check checks

`incentru connector check <dir>` reads the module, and runs its fixtures in `tests/*.json` against a
local server ([Test a connector](write-a-connector.md#8-test-it)); it contacts no other system. It
exits 1 on any error.

**Errors**

- The file parses, with no unknown key, and its `contract`, `kind` and `language` or `host` are
  ones this incentru reads.
- The identity is complete and well formed, as in the table above.
- The logo exists and is safe, as above.
- The form: unique, well-formed keys; known types and groups; required fields in `simple`; a label
  and help on every field; secret-shaped names marked secret; no default on a secret; options on a
  select; patterns that compile; defaults that fit their type; a label on each link, and link and
  sign-in addresses that start with `https://` or a `{key}`, whose placeholders name fields that
  are not secret; known problem kinds, each with a title or a fix; a sign-in with a client ID and
  a `store` whose tokens go into secret fields.
- Actions: at least one; a title and a description on each; `input_schema` and `output_schema`
  are objects of type `object` whose required names are described; every output field has a class;
  classes and kinds are known names; a secret-shaped field is classed credential; the
  [form's keywords](#the-form-of-an-action) and `about` name kinds, lists and values that exist.
- `recognise`: what it is, and `home`, or `path` with `if`; a path on the same site; expressions that
  compile with the page's variables alone; `set` names fields of the form that are not secret.
- Capabilities: known names, and exactly the ones the connector has.
- Tasks: a request, steps or both; unique keys; known actions; a title, and a description and
  family that are within their limits; a known recipe, and a joining task with no inputs of its
  own; known input types, with options on a choice; at most 8 inputs and 16 steps; `wait_days`
  from 1 to 90; an expression that names `steps.x` only for an earlier step; an `undo` that names
  an action that changes something, and none on a step whose action says `undo: false`; `show`
  only on a step that reads; a task that joins `report` with no step that changes something. Every
  step expression compiles, and a required input of the step's action that the step does not map
  and that has no default is an error.
- Builtin: a connector of that key is compiled into incentru, with the same actions, and the module
  has no declarative keys.
- Declarative: every expression compiles; every `conn.x` an expression reads is a field of the
  form; a field a check refuses to go without is required; each action's `input_schema` requires
  exactly what its `require` names and describes each of its `defaults`.
- WebAssembly: a `host` version; of the declarative keys, only the connection-level request keys
  (`base_url`, `timeout_s`, `verify_tls`, `ca_cert`, `client_cert`, `client_key`, `retry`, `auth`,
  `headers`, `error_message`), whose expressions compile; `connector.wasm` is there, at most 32 MiB,
  compiles, imports only what host API 1 offers and exports what it needs; its `describe` answers,
  within 5 seconds, with exactly the actions and capabilities `connector.json` declares; and each
  fixture in `tests/*.json` gives the output or error it expects. See
  [WebAssembly connectors](wasm-connectors.md#check-and-fixtures).

**Warnings**

- A form with no setup steps.
- Inputs with no `title`, and a `title` over four words or 40 characters. `--strict` makes every warning
  fail.
- A step that maps a key its action's input schema does not describe.
- An `organisational` class on a name that reads like a person's detail (mail, phone, name, user,
  login).
- One field given different classes by different actions (the strictest applies to all).
- A required field with a default.
- A `signature`, which is not verified.
