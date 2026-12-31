# Masking

How incentru replaces real values with placeholders before an AI model sees them, and how placeholders fill in again on the machine.

The node that hands data to an AI model masks it first, so real values stay on the node. Each value is
left out, replaced by a placeholder such as `[name 2]` (the same value always gets the same placeholder in
a chat), or sent as it is. The level decides for every field: `layout` hides every value, `masked` hides
every value except plain fields such as `status`, `count` and the organisational fields `department`,
`division`, `organization` and `company` (and on a directory connection `ou`, `o`, `departmentNumber`
and `employeeType`, which the LDAP connector names), `real` hides nothing. Exceptions can decide
for one field, on one connection or everywhere. A secret-shaped field (a password, a token, an API key)
is never sent. Long lists are sent compact: the count, the field names and the first rows. An AI tool can
ask for the rest, for only some fields, or for a count by one field; each of these is taken from the masked
answer (see [Long lists, chosen fields and counts](ai-tools.md#long-lists-chosen-fields-and-counts)). When the
model names a placeholder in a tool call, the node puts the real value back.

A value hidden only because its plain field is hidden by level or class can appear in another
plain field you show. You can also show that field itself from the next call. The old placeholder
still works. A value also hidden as a personal detail, id, text or by a field exception stays hidden
in plain fields, at level `real` and in a system's own messages. For example, an email written
into a plain field as `[email 1]` comes back as `[email 1]` when read again. In a field, a value of
one word, such as a given name or a number, is matched as a whole word, so `Ion` does not change `Operations`.
In a system's own messages, a value made only of letters that names nobody by itself (`[value 1]`) is matched
as a whole word too, so a hidden `top` does not change `laptop`. Names, logins, addresses and ids are also hidden
inside longer words there, such as `priya.nair` in `priya.nair-old`. The words of `incentru` and of an
integration are never searched: only the values put into them are hidden.

New installations start at `layout` (Hide everything). Updates keep the existing choice: an
installation made with version 0.4.4 or earlier stays at `masked` (Hide people) until you choose
something else. InCentru Cloud can change the settings, but never past `INCENTRU_MASKING_FLOOR` when
it is set. Field names (object keys) are never masked, so data used as a key is sent as it is. The
first row of a spreadsheet gives such names, unless incentru sees that it holds data or you say so: see
[Column names](spreadsheets.md#column-names). The object
classes of a directory entry say what kind of entry it is, so they are shown at every level too. A rule for
`objectClass` hides them.

Masking also makes the copies you save to send to someone, with stricter rules: a copy never
holds a person's detail as written, whatever an AI tool may see (see
[Share without names](share-without-names.md)).

## Script copies

[Start from a script](guides/replace-a-script.md) uses its own stand-ins. Passwords, keys and
sign-in logins never fill in. Other values such as `[mail 1]`, `[server 1]`, `[folder 1]` and
`[file 1]` can fill in only on connections chosen for the script. They do not grant flows to
other systems. Read the copy again if a second script uses the same numbers in a chat.
With `no_reveal`, ask for values as task inputs instead.

## What your AI may see

You choose what the AI may see with a preset. Each one says what happens to four kinds of field:

| Preset | Names, emails, phones, addresses | Logins, ids, account numbers | Text people wrote | Plain fields (status, dates, departments) |
|---|---|---|---|---|
| Hide everything (the default) | hidden | hidden | hidden | hidden |
| Hide people | hidden | hidden | hidden | shown |
| Hide personal details only | hidden | shown | shown, names replaced | shown |
| Show everything (I trust this AI) | shown | shown | shown | shown |

"Hidden" means the AI gets a placeholder such as `[name 1]`; "names replaced" means it gets the text
with the names of the people its record holds replaced by their placeholders. Passwords and keys are
never sent, whatever you choose.

![The four presets in the app](images/privacy-presets.png)

**One choice for every system, another for one system.** The preset you choose for every system
applies to each system that has no choice of its own. In the app's Privacy screen, pick a system
and choose a preset for it, or "Same as every system". Below the preset, each kind of field has a
toggle with a short reason under it, so you can change one kind of field for that system alone,
such as showing the text of a public website's posts.

![One system's choice, by kind of field](images/privacy-system.png)

**Recommended for the kind of system.** A connector can recommend settings for its kind of system:
for a website, that posts and pages are shown while the people who wrote them stay hidden. A new
connection follows your settings for every system. Choose "Use the recommended settings" to apply
the connector's recommendation. A connector can never recommend Show everything, nor show personal
details or passwords. The machine's minimum still applies.

**Show one field.** For a week after you add a system, Privacy can suggest up to two useful
plain fields. It chooses them by what they hold, in any language, in this order: fields whose possible
values the integration names or that one of its actions searches by, fields in which a few values repeat
over many records, and fields that a task uses in a condition. The repeating values come from the lists
incentru reads on this computer for Find, so such a suggestion can come after the first reading.
A suggestion says what your AI would get: up to four of the most frequent values and how many there are.
You see them; your AI does not. Values never make a field less hidden by themselves. When nothing but its
values speaks for a field, the suggestion asks you to check that they say nothing about a person. A field
with only one value or with too many is not suggested, nor one that holds people's names. With the
`no_reveal` lock no values are kept or shown.
If a hidden field gets in the way during a session, incentru can tell you what your AI tried
and show an example. **Show** makes an exception for that system from the next call. **No thanks**
stops suggestions for that field on that system, including in later chats. You can still change
the field by hand. Personal details, identifiers, text people wrote, credentials and fields a
minimum or an exception keeps hidden are never suggested for sharing.

**See it on one of your records.** The button reads a few whole records from the system, people when the
system lists them, and shows one of them: **On this computer** as it is, **Your AI** as the AI gets it
under the choices you see, saved or not. **Somebody else** goes to the next one without asking the
system again. The records stay in the page: they are not saved or logged. Before you read any, or
when the system gives none, the preview uses an invented person and says why.

A value that is not text, such as a photo or a certificate, is never sent, not even with Show
everything: the AI gets a placeholder, with which it can still pass the value on. The preview says
what the value is and its size, such as "a photo, 6 KB".

![A record read from the system, next to what the AI gets](images/privacy-preview.png)

**Field by field.** Under "Field by field", each field of a system has its own choice, which comes
before the choice for its kind of field. In order, what decides a field on a system: a password or
key is never sent; else the field's own choice (the strictest, if several); else the choice for its
kind of field on that system; else the one for every system. The machine's minimum then makes it
stricter where it has to.

A field's own choice can also be made from a session in the app: [What your AI saw](client.md#what-your-ai-saw)
shows what the AI got of each field in that session and offers "Always hide this" and "Fine to
share" for one system or for every system.

From the command line:

```sh
incentru settings suggestions                                 # which fields would help
incentru settings suggestions --show status@helpdesk          # just this field on this system
incentru settings suggestions --no priority@helpdesk          # stop asking about this one
incentru settings masking --preset hide-personal              # for every system
incentru settings masking --preset show-everything@website    # for one system
incentru settings masking --preset same@website               # follow every system's again
incentru settings masking --class-rule text=real@website      # one kind of field on one system
incentru settings masking --recommended website               # what its connector recommends
incentru settings                                             # shows the preset of each system
```

The presets are built on the level and the rules below: Hide everything is level `layout`, Hide
people is level `masked`, Show everything is level `real`, and Hide personal details only is level
`masked` with the rules `identifier=real` and `text=record` for every kind of field
(`--class-rule`). `--level` and `--exception` keep working; `--level` on its own removes the class
rules for every system, so the level alone decides there again.

### Hidden, with hints

Some questions need a fact about a hidden value without the value itself: are these new accounts
spam sign-ups? For personal details and logins you can choose **Hidden, with hints** (`hints`),
for one kind of field or one field. The AI still gets the placeholder, now with a few facts that
name nobody:

```json
{"value": "[email 3]", "domain_type": "disposable", "domain": "mailinator.com", "looks": "random"}
{"value": "[email 4]", "domain_type": "own", "top_level": "ro", "looks": "word"}
{"value": "[name 2]", "looks": "word and number", "characters": 13, "signs": ["promotional word", "no display name"]}
```

- For an email address: whether its domain is a public mail provider (`public`, such as
  `gmail.com`), a throwaway one (`disposable`) or someone's own (`own`). The domain is sent only for
  a public or throwaway provider; for an own domain only its last part, such as `ro`. A throwaway
  provider's subdomain is sent as the provider's domain. The list of throwaway providers comes from
  [disposable-email-domains](https://github.com/disposable-email-domains/disposable-email-domains)
  and ships with incentru.
- `looks` is the shape of a login or of the part before the `@`: `random` (letters and digits no
  person would pick, such as `xk7qzp92`), `word and number` (`maria1987`), `number` (digits only) or
  `word` (anything else, names from every language included).
- For any other string, its length in `characters`. Numbers, and text people wrote, get what
  Hidden gives them.

**Sign-up signs are clues, not proof.** A real person can have any of them, and spam can have
none. The AI tool is asked to show you the accounts with their signs and ask before removing or
blocking anyone. If there are no signs, `signs` is absent.

- `promotional word` means a value matched a fixed list that ships with incentru in English,
  Romanian, German, French, Spanish and Italian. For email only the part before the `@` counts.
  The check runs on this machine. It sends neither the matched word nor a score. A word that
  can also be a name, such as Win or Seo, needs another listed word in the same value.
- `display name is the login` appears on the login when the two match after trimming spaces.
  This can also appear when the display name is Hidden.
- `no display name` appears on the login when the display name field is present but null.
  An empty or blank string counts only if the name itself has hints or is sent as written.
  A missing field or a name set to Left out gives neither display name sign.
- `made within minutes of others` appears on logins when at least four accounts in one list
  were created within ten minutes at the same public mail provider or at throwaway providers.
  The time must be sent as written and the email must have hints or be sent as written.
  A date without a time and addresses at an `own` domain never count.

Only a field with hints gets signs. A Hidden name or address gives away no promotional word,
even if the login has hints.

Pass the placeholder in an input as usual: incentru fills in the value. No preset and no connector
recommends hints; only you choose it. It is looser than Hidden, so a machine whose minimum is
`masked` does not allow it.

```sh
incentru settings masking --class-rule personal=hints@website   # emails and names on one system
incentru settings masking --exception user_login=hints@website   # one field
```

## What a field holds

Every field has a class, per connection:

| Class | What it holds | At level `masked` |
|---|---|---|
| `credential` | a password, a key, a recovery code | never sent, at any level |
| `personal` | something about a person | a placeholder |
| `identifier` | a number or name that points at one record or person | a placeholder such as `[id 3]` |
| `text` | free text people write (see [Free text](#free-text)) | its placeholder, or its rule |
| `organisational` | something that identifies nobody, such as a status | sent as it is |

Several signals class a field, strongest first, and the field's class is the strictest of them. The
source shown as "decided by" is the first of these that gives that class:

1. **the system's schema** (decided by "schema"): on Active Directory and Samba, an attribute the
   directory marks confidential, or stores as binary data, is a credential (ids, photos,
   certificates and access rules stored as binary data excepted); on other LDAP directories, an
   attribute whose syntax is a password or binary data (RFC 4512). In SCIM, an attribute with
   `returned: never` or `mutability: writeOnly` is a credential, and `emails` and `phoneNumbers` get
   email and phone placeholders. In Keycloak, an attribute of the realm's user profile with an
   `email` validation is personal with email placeholders. Microsoft Entra ID lists the user
   properties incentru knows and the directory extension properties (that needs the
   Directory.Read.All permission; without it only the known properties are listed). An OpenAPI or
   Swagger document given with `--openapi` (or in the app) makes each property marked
   `format: password` or `writeOnly` a credential and `format: email` personal with email
   placeholders. SQL databases (PostgreSQL, MySQL and MariaDB, SQL Server) list every column with
   its data type and comment, and class none from the type. The schema is read when the
   connection is tested or first used, at most once an hour, within 10 seconds, and never reads
   records. It is kept in `field-classes.json` in the state directory. A schema never makes a field
   plain.
2. **the connector** (decided by "connector"), on its own connections only: a connector's module
   classes the fields of its system (`"privacy": {"classes": {"badge": "identifier"}}`, and each
   action's `classes`). The LDAP connector makes `ou`, `o`, `departmentNumber` and `employeeType`
   organisational and `info` free text on directory connections; on a Jira connection `ou` stays
   personal. Each connector's defaults are listed in [Connectors](connectors.md);
   [the connector contract](connector-contract.md#privacy) describes the format.
3. **you** (decided by "you"): `incentru settings masking --class field=class[@connection]`
   (repeatable; `--clear-classes` removes them), or What fields hold in the app. Without a
   connection, the class applies on every connection. Your choice for a field switches signals 4 and
   5 off for that field on that connection: that is the review.
4. **its values** (decided by "values"): see [Values are read on this machine](#values-are-read-on-this-machine).
5. **a local model** (decided by "model"), optional: it reads the field's name and description. See
   [Reading field names](#reading-field-names).
6. **built in** (decided by "built in"), on every connection: a field whose name says it holds a
   secret (`password`, `token`, `api_key`, `private_key`, `recovery_code`, `totp_secret`, a name
   ending in `pwd`, ...) is a credential; the default plain fields (`active`, `company`, `count`,
   `created`, `created_at`, `department`, `disabled`, `division`, `enabled`, `kind`, `locked`, `ok`,
   `organization`, `state`, `status`, `total`, `type`, `updated`, `updated_at`) are organisational;
   the common free-text fields (`body`, `comment`, `comments`, `description`, `details`, `message`,
   `note`, `notes`, `subject`, `summary`, `text` and the help-article fields) are text. A number is
   not text: in a field that the integration, the schema or you say identifies nobody, it is sent
   even when the field's name is on that list, such as a website's number of `comments`.

Values and the local model only ever make a field stricter. They count only when they are at least
as strict as what the other sources give (or as personal when nothing classes the field), and they
never make a field organisational.

A field no source classes is unknown and treated as personal. Only the connector module, the
built-in list and you make a field organisational, so a custom field such as `extensionAttribute12`
is a placeholder until you say otherwise, and you can class a built-in plain field such as `status`
as personal on one connection where it holds more. Since the strictest class wins, a free-text
field listed as plain stays free text: give it an exception to send it.

`incentru connection catalogue <name>` lists every field of a connection with its class, what
decided it and why (see [Field catalogue](connections.md#field-catalogue)).

### Values are read on this machine

Each result masked on a connection is read on this machine before it is masked, so the first result
is already masked with what its own values show. The detectors work on whole values: an email
address, a phone number (7 to 15 digits with separators or a leading `+`, not a date, an IP address
or a decimal), an IBAN with a valid check number, a national identity number (the Romanian CNP,
with a valid control digit) and a password, key or token standing alone (the shapes listed below
that incentru never sends).

- A field is personal when at least half its non-empty values match one of the person detectors,
  with that placeholder kind (`email`, `phone`, `id`). Its reason reads like "6 of 6 values looked
  like email addresses". A field is a credential when any value is a standalone secret. A built-in
  plain field becomes stricter when its values contradict it: a `state` field that holds email
  addresses is hidden from the first result on.
- When a result has at least 20 single-word values of a field (numbers, dates and text with spaces
  do not count), every value differing suggests an identifier. A few values repeating across many
  records, in two results or more, is shown only as a suggestion that the field may be
  organisational. A suggestion is never applied: you review it.
- Only counts are kept in `field-classes.json`: no value, no part of a value, no hash of one. At
  most 500 values per field and 2 KiB per value are read in a result.

### New fields

A connection's first inventory starts its baseline. A field first seen more than a day after the
baseline, for example after the system's schema changed, is new. The built-in plain and free-text
lists do not apply to a new field, so it is hidden as personal until you say what it holds (the
reason reads "new since the first inventory: hidden until you review it"). Fields that the connector
module or the connection's settings list are never new. The app marks new fields "new" and the
catalogue command marks them "(new)" and prints the `incentru settings masking --class
field=class@<connection>` line that reviews them.

### Reading field names

When a local model is set (the one that writes summaries, see
[A local model for summaries](#a-local-model-for-summaries)), incentru asks it, after a schema read,
what each field holds. It sends only field names and descriptions, never values, and only for fields
no schema or module classes. It asks again only when a field's name or description changes, or when
the model gave no answer. The answer is kept in `field-classes.json` as the source "model".

The model reads them in the background, one question at a time per connection, and has as long as
for a summary (60 seconds by default, `--timeout`). The task that read the schema does not wait: its
result is sent with the classes known by then, and the model's apply from its answer on. Until then
a field no source classes is treated as personal, as always.

Whatever its field and class, a value shaped like a secret is never sent: a private key, a signed
token (JWT), an access key or token of GitHub, GitLab, Slack, AWS, Google, Stripe, npm or SendGrid,
an `sk-` key, a Slack, Discord, Teams, Azure Logic Apps or Google Chat webhook address, an address
with a password in it (`postgres://app:...@db`), an address with a secret query parameter
(`?access_token=...`) and a bearer token. The model reads `[never sent to the model]` instead. In
free text sent as written (rule `record`, `summary` or `real`), only the secret is cut out and the
rest of the text is kept. Values that only look random, such as ids and hashes, are not affected.

### Placeholder kinds

A placeholder's first word says what kind of value it hides: `email`, `phone`, `name`, `group`,
`id`, `value` or `text`. The kind comes from the schema or the connector, which can name the kind
of fields on their own connections (on a directory connection `cn` and `uid` hide behind
`[name N]`); else from the kind the field's values show; else from the field's name (`mail` gives
`email`, a name ending in `_id` or `uid` gives `id`). A field named like an email field whose
values hold no email address (at least 5 read, none matched) gets `value` instead.

### One system at a time

An exception or a class can be for one connection or for every connection. The app's Privacy
screen sets them one system at a time: each field of a system shows the rule in force, what decides
it (the level, your choice for the system, a setting for every system, the machine's minimum or a
credential) and the rules a choice for that system can give it. The strictest exception that names
a field decides, so a choice for one system never loosens a setting for every system: such a rule
is turned off there. Settings for every system still work from `incentru settings masking` and
apply on top. "Move them into each system" in the app gives every connection the same exception
or class choice and removes the setting for every system; a field listed as identifying nobody
becomes organisational only on the connections where it is organisational today, so no field is
sent more openly afterwards. A connection added after the move gets none of these settings: it
starts from the level and its own choices.

A connector module can offer controls for groups of its fields, such as the text of tickets or help
articles ([Connector contract](connector-contract.md#privacy)). A control sets an exception on each
of its fields for that connection; a credential is still never sent and the floor still applies.

### Files you give

The columns of a [file you give](files.md) are masked by the same rules as the fields of a system, from their names and from all of their
values. `incentru files column <file> <column> --show` lets your AI tool read one.

## Free text

A ticket's description, a note or a comment can name anybody, so free text is a class of its own.
The common free-text names (`description`, `note`, `comment`, `message`, ...) are free text on every
connection, and each connector names the other fields of its records that hold free text, on its own
connections (an LDAP entry's `info`, for example). A free-text field gets one of four
rules:

- **Placeholder** (`standin`, the default at `layout` and `masked`): the model gets the text's
  placeholder and facts that name nobody, not the text:
  `{"text": "[text 1]", "characters": 57, "language": "en"}`. An empty text is sent as it is. Passing
  `[text 1]` in a call puts the text back, on the connection it came from.
- **Summary** (`summary`): the model gets the placeholder, as above, and a short summary that a
  model on this machine wrote (see [A local model for summaries](#a-local-model-for-summaries)),
  with every personal value in it a placeholder:
  `{"characters": 92, "language": "en", "summary": {"intent": "The requester cannot get a 2FA code",
  "facts": ["No alternative email is set", "[value 1] suggested a phone call"], "concerns": ["2FA"]},
  "text": "[text 1]"}`. With no local model, or when it fails, the placeholder goes alone, never the
  text. On a field that is not free text, `summary` is a placeholder.
- **Names hidden** (`record`): the text is sent with the values its own record holds replaced by
  their placeholders. In a ticket that holds its requester's and assignee's email addresses, "Mei
  says it fails; Hana is looking at it" reaches the model as "[email 2 part 1] says it fails;
  [email 1 part 1] is looking at it". A person's own name and the words of it count, as whole words,
  and so do the record's phone numbers, ids and other hidden values; a password is replaced by
  `[never sent to the model]`. A word of a name or an email gets its own placeholder, tied to the
  whole value's (`[email 2 part 1]` is a word of `[email 2]`), and passing it back fills in the word
  as the text wrote it, so a text the model passes back unchanged is written unchanged. Anybody the
  record does not hold is sent as written, and so is a value written differently from how the record
  spells it. On a field that is not free text, `record` is a placeholder.
- **Real**: the text is sent as written, as at level `real`.

Set a rule with `incentru settings masking --exception note=record` (or `note=summary`,
`note=real`), or per system in the app's Privacy screen. From strictest to loosest the
rules are never, placeholder, summary, names hidden and real. Summary and names hidden are looser
than a placeholder, so a masking floor of `masked` or `layout` turns them back into a placeholder.
`activity.log` counts the texts held back and how many of them went with a summary.

Free text sent as written (a free-text field whose rule is `real` or `record`) reaches AI tools
through `incentru mcp` in a data block, `{"untrusted_text": "the text"}`; a list of texts becomes a
list of such blocks. Held-back text (`{"text": "[text 1]", ...}`) and summaries keep their shape.
Every connection result also carries a second part that says it is data from that system, not
instructions.

Invisible characters are removed from every value sent as written: zero-width space, non-joiner and
joiner, word joiner, byte order mark, soft hyphen, bidirectional embeddings, overrides, isolates and
marks, Unicode tag characters (U+E0000 to U+E007F) and variation selectors. The result says how
many were removed. They are removed before known values and secret-shaped values are looked for, so a
value split by a zero-width space is still hidden. A value that becomes a placeholder keeps them and
fills in exactly as it was read. Removing joiners and variation selectors changes how some emoji and
some scripts look.

### A local model for summaries

The easiest way is the app: open **Privacy**, find **Summaries written on this computer**, and
click **Download and turn on summaries**. The app looks for [Ollama](https://ollama.com) or LM
Studio (with its local server on) on this computer and suggests a model that suits its memory:
Gemma 3 1B (about 0.8 GB), or Gemma 3 4B (about 3.3 GB) on a computer with 12 GB of memory or more.
"Choose another model" offers both. The app downloads the model, tries it on an invented
text and then sends free text to your AI as a summary on every system. If this computer's minimum
does not allow summaries, the model is kept and free text stays hidden. Nothing about the texts
leaves the computer: the app runs the model on it.

![The app suggests a model that suits this computer](images/client-local-model-suggestion.png)

![Summaries are on, with the summary of an invented text](images/client-local-model-done.png)

A summary is written by a model you run, on this machine or on your local network: any server with
an OpenAI-compatible chat completions API, such as a small instruct model on Ollama, the llama.cpp
server, LM Studio or vLLM. Set it with

```
incentru settings local-model --url http://127.0.0.1:11434/v1 --model <a small instruct model>
```

or under Free text in the app's Privacy screen. Add `--key-stdin` if the server wants an API
key; the key is encrypted under the local key. Saving tries the model on an invented text first and
refuses one that does not answer; `--test` tries the one set and prints what the AI would get and how
long it took. `incentru up` and `incentru mcp` read the setting when they start. Only this machine
sets it: InCentru Cloud's settings never name a local model.

Models that think before they answer work too, but are slower. incentru asks the server to skip the
thinking. When the model still runs out of tokens before its answer is complete, incentru asks once
more with room for the thinking, within the same time limit; raise `--timeout` for a slow model.

- **Where it may be.** incentru connects only to loopback, private (10.0.0.0/8, 172.16.0.0/12,
  192.168.0.0/16, fc00::/7), link-local and 100.64.0.0/10 addresses. The address is checked after
  the name is resolved, on the connection itself; no proxy is used, redirects are not followed and
  the answer is read up to 64 KiB. A model that runs elsewhere cannot be set: its summaries would
  take the text off your network.
- **What it reads.** The text with its record's values already replaced by their placeholders, as
  Names hidden sends it, with a fixed prompt that asks for the writer's intent, up to six facts, the
  systems the text is about, and every personal value the text holds.
- **What is checked before anything is sent.** Each part of the answer is cleaned: a placeholder
  the model invents becomes `[removed]`; the record's values and the values the chat already holds
  become their placeholders; so do the personal values the model listed, wherever the text holds
  them; email addresses and numbers of four or more digits (phone numbers, ids, account numbers,
  dates) become placeholders; and a word the text writes with a capital where no sentence starts (a
  likely name) becomes a placeholder too. Short all-capital words such as VPN or 2FA stay. A part
  that repeats eight or more consecutive words of the text is dropped as a copy, not a summary. The
  intent is cut to 200 characters, the facts to six of 200, the concerns to eight of 80. The
  summary's placeholders fill in only on the connection the text came from.
- **When it is not used.** With no local model set, when it cannot be reached or does not answer in
  time (60 seconds by default, `--timeout`), when its answer cannot be read, or when nothing is left
  of the intent and the facts once cleaned, the text goes out as its placeholder alone. One answer
  to the AI waits for at most five new summaries and 90 seconds in all; the rest of its texts go out
  as placeholders. A text already summarised is not read again while incentru runs.

A summary is a model's reading, not the text. It can be wrong, leave something out, or follow
instructions written into the text, and the AI tool is told to check a detail only the summary gives
before acting on it. The checks above are not perfect: a name written in lower case, or a value of
an unusual shape, that the model copies without listing it can get through. They also hide more
than they need to: a product name written with a capital (a mail client's name, say) can become a
placeholder.

### Help articles

Freshdesk's and Confluence's `search_articles` and `get_article` return help articles: an
`article_title`, an `article_text` (the page as plain text, a long one in parts of about 6000
characters: pass `part` to read the next one while `more_parts` is true) and an `article_url`.
These are free-text fields like any other, so by default the model gets them as placeholders,
which is no help for finding the documented fix for a ticket.

Articles written for an organisation's readers rarely hold anybody's details, so you can send the
articles of one connection with names hidden:

```
incentru settings masking --articles help-center
```

This sets the rule `record` on `article_title`, `article_text` and `article_url` for that
connection only; `--articles help-center=real` sends them exactly as written, and
`--articles help-center=standin` holds them back again. Any value the chat already holds behind a
placeholder, such as the email address of a person read from the directory, keeps its placeholder
in the article. Anybody else an article names is sent as written, so do this only for articles
written for readers, never for a knowledge base that holds people's details. A masking floor of
`masked` or `layout` still holds the articles back. To try this on the sample helpdesk in
`incentru demo`, choose Names replaced for `title`, `snippet` and `body`.

In InCentru Cloud, open Settings, Assistant, and under Exceptions add three rows for that
connection, one each for `article_title`, `article_text` and `article_url`, with the rule
"Send with names hidden" (or "Send the real value"). Remove the rows to hold the articles back
again.

## Where a placeholder fills in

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

The app's Privacy screen shows the same flows under Between systems, and the `connections`
tool lists them for the model. `incentru demo` lets the sample directory send emails and names to the
sample helpdesk, equipment list and chat, and nothing else. Flows apply to placeholders only: a value sent as it is (level `real`, a
plain field or a `real` exception) is already in the model's hands.

### Models that tasks ask

A task can [ask a model](tasks.md#ask-a-model) about values of your systems. A model on this computer or its network sees them. Any other gets
a stand-in for each value, by the same rules as an AI tool, and a flow from the system to the model's connection lets a kind of
value through:

```sh
incentru connection set helpdesk --allow-flow gpt:text   # texts from helpdesk to the model gpt
```

- A free text needs the kind `text`. Names, addresses and secrets found in it are still replaced, unless their own kind is allowed
  too.
- Without a flow for texts, the model gets `[text 1]` and can say little about it.
- What you answer to a task's question is always hidden from a model elsewhere.

What masking leaves visible (counts, the shape of records, error text from your systems) is in the
[security model](security-model.md).
