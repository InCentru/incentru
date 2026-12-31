# Security model

`incentru` sits between an AI tool and your systems: a directory, a helpdesk, a database, an internal
API. It holds the credentials, runs the actions and masks every answer before the model reads it. This
page says who takes part, what each of them holds and sees, what the model can still work out from
what it receives, and what `incentru` does not protect against.

`incentru` owns the connectors, so it knows the shape of each system's records: which field is a
person's name, which is an email, which holds free text, which is a password. The rules below are
applied per field and per connection, not by looking for patterns in text.

## A server's MCP address

The [optional HTTP listener](servers.md#an-address-for-ai-tools) trusts its reverse proxy to terminate
TLS and preserve the Host header. A standalone server uses a paired app's one-use code and OAuth
authorization code flow with PKCE. It stores hashes of access and refresh tokens. Each request needs
a bearer token even when it carries a session identifier. The token stays at the server.

An enrolled server verifies the signature, issuer, organisation, lifetime and exact audience of each
access token using keys received over the node connection. InCentru Cloud cannot change a signed rule,
but it says who signed in. Whoever controls it could sign in as any person the rules name and use that
person's rights. The owner's `approve_changes` lock and the rules about whose OK is needed still hold.

## Who takes part

| Party | Holds or sees | Never gets |
|---|---|---|
| The AI tool, its model and the model's provider | Tool and connection names, descriptions, field names, placeholders, plain fields, counts | Credentials, secret-shaped fields, masked values |
| The machine `incentru` runs on | Everything: encrypted secrets and the key that opens them, the values behind placeholders | — |
| The person at the machine, in the app | The real values behind what AI sessions received | Values the AI sessions never touched; secrets |
| Your systems | Their own data, what the model writes, placeholders filled in from that system | Another system's hidden values, unless a flow allows it |
| InCentru Cloud, when `incentru` is enrolled | Settings it sends, encrypted blobs, run details such as counts and durations | Secrets, the org key or the run's data in clear |

### The AI tool and its model

Everything the model receives also reaches the AI tool and, for a hosted model, the model's provider.
They receive:

- The tool list: tool names, connection names and each connection's description (written by you, or
  a summary of an OpenAPI document) as written.
- Field names. Object keys are never masked, so data used as a key is sent as it is.
- What `discover` reports about a system's structure: its objects and fields.
- Placeholders such as `[name 1]`, `[email 2]` and `[text 1]` in place of values.
- Plain fields, sent as they are at the `masked` level (see
  [What the model can still learn](#what-the-model-can-still-learn)), and every value at level `real`
  or under a `real` exception.
- For free text at the `layout` and `masked` levels: a placeholder, the number of characters and the
  language, such as `{"text": "[text 1]", "characters": 57, "language": "en"}`.
- Lists longer than `--rows` (default 20) in compact form: the count, the field names, the first
  `--rows` rows, masked, and an id. With the id the model can read the rest of the list, masked the same
  way, and count its items by a field. The count is made from the masked values.
- Links to the app, including links with a system and field name for a privacy choice.
  A suggestion never gives the AI an example value from the system.

A field whose name says it holds secret material (a password, a token, a credential, an API key) is
never sent at any level, and neither is any credential a connection uses: secrets are opened on the
machine only when a request goes out. Secret detection goes by field name: a password typed into a
ticket's description is free text, held back as a placeholder by default, and sent as written under
Names hidden unless its own record holds it.

### The machine incentru runs on

The state directory holds what is listed here. It is `/var/lib/incentru` for a server on Linux and
`/Library/Application Support/incentru` on macOS; for a user it is `~/.config/incentru`, on macOS
`~/Library/Application Support/incentru`.

- `local.key`, the machine's local key, and `local.json`, the connections with their secrets encrypted
  under that key.
- `suggestions.json` holds the connection id, field, action, reason category, count and last
  occurrence for up to 30 days after the latest request. Up to three examples and the AI's
  explanation are encrypted with `local.key` and omitted under `no_reveal`. The app treats that
  explanation as quoted text. The setup export leaves this file out.
- `reveal/<session>/`: each AI call that held a placeholder, with the real values behind it and the
  sizes of the texts read and sent, encrypted with `local.key` (files 0600, directories 0700).
- `ai-sessions/<session>.log`: the [record of each AI session](client.md#session-records): its steps as
  action names, connection names, counts and placeholders, never a value, and what the AI tool said it was
  for, encrypted with `local.key` (files 0600). That line is kept as the AI tool wrote it, and once more with
  known values and what looks personal hidden; a name that incentru does not know can stay in it. Kept for
  365 days, 64 MiB at most, also when `reveal/` keeps nothing. The setup export leaves it out.
- `oversight.json`, `oversight-shown.json` and `ai-sessions-sent/<session>.log`: the signed setting of an organisation that
  [collects these records](oversight.md), when the app showed its terms, and what was last sent of each session, encrypted
  with `local.key`. They go when the machine leaves the organisation.
- `activity.log`: each request an AI tool made, with tool, connection, action and counts, the hosts
  its connection reaches and the connections the values it filled in came from, never a value. Its
  lines, and those of `lock-refusals.jsonl`, are numbered and each holds the SHA-256 of
  the previous entry. An enrolled node reports each record's head (an entry number and a hash)
  to InCentru Cloud. `incentru activity check` shows where entries stop fitting together. It cannot
  distinguish an edit from a missing line or a write by a very old incentru. An unreadable line
  at the end or between entries that still link by number and hash counts as a cut write.
  A readable entry without a number after numbering began breaks the chain.
- Only a broken record can be [set aside](client.md#checking-the-records). Someone with settings
  access must confirm in the app, or type `yes` at a terminal with `incentru activity new`.
  No MCP tool or task step does this. A dated copy of each file stays in the state directory.
  The new record continues the last numbered entry's number and hash. Its first entry records the
  system account, old file name, entry count and reason. Dated logs stay on this computer when you
  move your setup. **Delete everything** removes them too.
- `ai-jobs.jsonl`: which actions AI tools ran in the last 35 days, to notice a job done several times:
  for each, the time, the session, the connection, the action, and the tasks and watches that do the
  same. What an action was given is compared while the call is made and is not kept.
  `ai-job-offers.json` holds which offers the app showed and the answers. Both are kept also when AI
  sessions are not, and neither leaves the machine.
- `org-tasks/<run-id>/` holds the encrypted answers, tables, changes, results and undo details of an
  [organisation's task](cloud.md#task-files-on-a-node) for 30 days after it ends. The node uses a random key
  per run. It protects that key with an envelope derived from the org key using HKDF-SHA256 with
  info `incentru/org-tasks/store/v1`. The approval binding uses HMAC-SHA256 under a separate key
  derived with info `incentru/org-tasks/binding/v1`. Neither needs `local.key`. Retiring an org key
  moves the run keys to the current org key. Leaving the organisation removes these records.
- `tasks/written/`: the jobs AI tools wrote in the last 30 days, at most 100, with the real values their
  placeholders stand for. Each file is encrypted with `local.key`, and its name is random. Under the
  `no_reveal` lock a job cannot hold a placeholder, and those that do are deleted.
- `tasks/counts/` and `tasks/seen/`: how many things the last 60 runs of a task changed, by kind, and hashes of the rows a
  task is done with, which [only what is new or changed](tasks.md#only-what-is-new-or-changed) needs. Both are encrypted, hold
  no value from your systems and are deleted when the task has not run for 400 days;
- `tasks/beside/` and `tasks/beside-notes/`: what a [comparison of a task with a script](tasks.md#try-it-beside-the-script) read,
  the script's file and what you gave the task, for 7 days, and the times and counts of the comparisons, without values. Both
  are encrypted.
- `tasks/lists/` and `tasks/list-columns`: for each [list](tasks.md#do-it-for-a-list) that ran in the last 30 days,
  the task, each row's number, name and what happened, and what was sent and changed for each row that ran, so
  that it can be undone; and which column names were matched to which inputs. Both are encrypted with `local.key`. The spreadsheet itself is never written there: it is held in memory for up to
  a day. Passwords made for new accounts are only in the result the person saves.
- The file or the rows you give a [task's table](tasks.md#give-a-task-its-rows) are never written there: they are held in memory for
  30 minutes. `tasks/list-columns` keeps which column of the file is which column of the table.
- `index/<connection>.values`: how often each field of the listed records has which value, for the
  suggestions in Privacy. It holds at most 50 values of a field and none of a field with more, and is
  encrypted with `local.key`. Under `no_reveal` it holds only the numbers. It goes when the connection
  is removed.
- `index/`: the list of the people, groups and other things in each connection's system, for
  Find, a person's page and noticed changes (see [Find people and things](find.md)). Each
  system's list, the changes noticed, the "same person" answers and the notes of changes made
  through incentru are encrypted with `local.key`; `index/status.json` holds only system names,
  counts and times. Notes of changes keep hashes of the values, never the values. Nothing in
  `index/` leaves the machine.
- `find.json` holds the port and a random identifier of a search listener on `127.0.0.1` (0600).
  The app or `incentru up` lets local MCP sessions share the index in memory. Each session sends
  the query and the lists it may search. The listener searches only those lists and returns the
  matches. Both messages are encrypted with `local.key`, and the session masks the matches
  before answering. If the listener is unavailable, or to compare what systems say of one person
  or thing, the session searches the files in `index/` itself.
- `lock-trial.json`: locks being tried. A trial is only replayed from `activity.log`; nothing that
  runs AI calls reads it, so it never changes what is enforced.
- `history/`, when enrolled: the run's data encrypted under the org key, which is held in memory only.
- `client.json`: the app's port and its launch key (0600).

A setup file saved with `incentru data export` or **Your data → Save your setup** leaves the state
directory on purpose. Its content is encrypted with AES-256-GCM under a key made from the
passphrase with Argon2id (3 passes, 64 MiB, 4 lanes, a random 16-byte salt); the readable header is
bound to the ciphertext. The connections' secrets and the local model's key are in plain text only
inside that encryption; importing seals them again under the new computer's `local.key`, which
never leaves the computer it was made on.

The encryption protects copies of single files. Whoever controls the account that runs `incentru`, or
root, holds `local.key` beside what it encrypts, and so holds every secret and every revealed value. A
copied `history/` without the org key reveals nothing.

### Rules about who may do what

An organisation's [rules](rules.md) decide what each person may use through incentru. They are checked in three places: when
incentru says what there is, when it prepares a call, and again in the last step before a system is asked, which every call on
the machine goes through.

- The rules are signed by an administrator's device and checked against the administrators' keys the machine already
  trusts. InCentru Cloud only passes them on. It can hold a new document back, and the one in force then stays; it can't
  change one or bring back an older one.
- Rules that can't be read allow nothing.
- Whoever has the account that owns the state directory, or root, has the machine: they can read the sign-ins and change
  the files. Rules don't narrow them, and don't narrow commands typed there.
- The machine's clock decides when a rule ends. Whoever can set the clock can make a rule last longer.
- On a person's own computer, the rules decide what incentru does for them and their AI tool. They can still take the
  sign-ins out of their own files. Give such a computer only systems that person may have the sign-in of, and keep the
  others on a server.

### Records an organisation collects

An organisation can [collect the records of its people's AI sessions](oversight.md). The machine decides what leaves:

- Nothing leaves without a document signed by an administrator's device that covers the person the machine belongs to. InCentru Cloud
  can hold a document back, and the one in force then stays; it can't write one, change one or bring back an older one.
- Only sessions whose AI tool was given the notice of the terms in force are sent. A session that began before stays here.
- A record holds placeholders, counts and names of systems the organisation knows, encrypted with the organisation's key and
  bound to the person and the session. A name the AI tool wrote itself, and that no connected system knows, can stay
  in the line about what the session was for.
- The machine checks who looks: the document in force has to name them, and an administrator has to have approved their
  device. Values are opened only with a reason, for one device, after who, when and why was written down here.
- Whoever holds the organisation's key can read the records sent under it. The names stay closed to them.

### Commands typed as root

On a server the state directory belongs to the service's user. If somebody takes over that account, an
administrator's next `sudo incentru ...` must not give them more. So on Linux and macOS a command that
root types on another user's state directory runs as that user, with their groups:

- Root starts the program again, and the new process gives up root before it reads anything in the
  directory. If it can't, the command ends. The user's other processes can't trace it, and it can't type
  in the administrator's terminal.
- A small process stays root's. It opens the files named on the command line, each only for its use, such
  as the file `apply -f` reads or the one `data export` writes. The settings of a system never count as
  such a file.
- Before it opens a file it follows the path itself. When the service's user can lead that path
  elsewhere, because a folder or a link on the way is theirs to change, the command has to open the file
  with that user's own rights.
- `apply` takes secrets from files its own file names. Root's process opens those only when the service's
  user could not have written the applied file.
- For `update`, root's process also starts the service again. A downloaded build is tried as the
  service's user, with an empty environment.

These stay root's: `server install`, `server uninstall`, `service`, `relay`, `setup` and the commands
that write nothing. `server logs` stays root's on Linux, where it reads the journal; on macOS the log is
a file in a folder of the service's user, so it runs as that user. `relay` keeps its key in the state
directory and follows no link out of it. Before a command starts, root gives the service what root's
earlier commands left in the directory, also without following links. On macOS `server install` does the
same for the whole directory and the folder of the log, and reads the service's settings only from a
file of the service's user.

A file with a second name is never given away, because the other name can be outside the directory. A
second name that comes or goes while root looks shows in the time the file last changed. Linux keeps that
time to a few milliseconds only: there incentru relies on `fs.protected_hardlinks`, which stops users from
naming files that are not theirs and is on unless an administrator turned it off.

Two limits: rights given with access control lists are not looked at when a path is followed, only
owners, groups and modes. And a state directory that root owns is used as root.

### The person at the machine

The app shows the real values behind what AI sessions received, so a person can check what the AI
tool found or proposes. It listens on 127.0.0.1 only. A browser signs in with a one-time link that
works for 10 minutes; `incentru` asks the running app for one with the launch key in `client.json`,
so only the account that owns the state directory (or root) can open the app. A signed-in browser
stays signed in until it goes 30 days unused, and `incentru client --uninstall` signs every browser
out. The links AI sessions carry open nothing without a signed-in browser.

The app never shows a secret's value. The `no_reveal` lock keeps no values for it and deletes those
that were kept. The steps of AI sessions, which hold none, stay.

### Your systems

Each connection acts with the rights of the account its credentials belong to. When the model passes
a placeholder back, `incentru` fills in the real value only on a call to the connection the value was
read from, or to one a flow allows (`incentru connection set directory --allow-flow helpdesk:email`).
A call that would carry a value anywhere else does not run. So the directory's phone numbers, which
the model holds as placeholders, reach the helpdesk only if you allowed that flow. What the model
received as it is (a plain field, a value at `real`) it can write to any connection.

### Signing in with one button

A system can offer a button instead of asking for a key. The person approves on the system's own
page, and incentru stores what the system gives like a typed secret. The app's page only ever holds a
reference to it, which works once, for whoever started the sign-in, and for 30 minutes.

What reaches the browser depends on the system:

- **OAuth** (such as Dropbox): a single-use code. It is useless without a verifier that stays with the
  incentru that started the sign-in.
- **Nextcloud**: nothing. incentru asks the Nextcloud for the password itself, with a token it
  never shows. The token and the password travel only to the address the person typed.
- **WordPress**: the password itself. WordPress puts it in the address it sends the browser back to,
  on `127.0.0.1`. incentru answers that address with no content (`204`, `no-store`), so the browser
  stays on the site's page and keeps the address neither in its history nor in its cache. incentru
  writes the address to no log. The app's page learns that an answer came, never what it was.

incentru takes a WordPress answer only when it carries the 256-bit state of a sign-in that this app
started in the last 10 minutes and that has no answer yet, and only from the same site: the same host,
with or without `www.`, on the same port, and never without encryption when the sign-in had it. It uses
the answer once. A site that names another site's sign-in page is refused, so it can't have a person
approve on their real site and receive that password. A password goes over plain `http` only
on this computer or the local network.

**With a paired server**, an OAuth code or a WordPress password passes through the app's computer. The
app adds the password to the request itself, only for the server that started the sign-in, and
drops one the page sends. A Nextcloud's password goes straight to the server.

What this does not cover: a browser extension that may read addresses, and any program that controls the
browser, can see a WordPress password as it passes. So can a program on this computer that takes
over incentru's port. The password can be taken back in WordPress, in the person's profile, under
Application Passwords.

### Looking at an address

When a person asks what is at an address, incentru reads at most 16 pages there, at most 1 MiB of each,
within 12 seconds. When a WordPress site is there, it then asks that site whether its sign-in button can
work, as it does before a sign-in: the start of its API and its home page, within 5 seconds. It sends no
cookie, key or password, and only reads (`GET`).

- It asks only the address the person typed and, when its first page sends elsewhere, the address that one
  names. A page on the internet can't send it to this computer or the local network.
- It keeps to the owner's network locks, and never reads the addresses that hold a cloud machine's own
  credentials.
- The rules come from the integrations on this computer and from the signed marketplace index. A
  rule sees one page and nothing else: no connection, no secret and no other page.
- What a page says is only compared with the rules. The app shows the integration's words, never the
  page's.

A device that may only approve changes can't use it.

### Setting up email from an address

When a person gives an email address, incentru finds its mail servers within 12 seconds:

- For an address of a large provider it asks nobody. For another it asks this machine's DNS for the domain's
  MX and SRV records, then reads up to three files at the domain, and up to three at the domain its mail
  goes to, over https only and at most 256 KiB of each. No other service is asked.
- The address itself is sent only to its own domain, never to the mail service's domain and never along a
  redirect.
- DNS can be forged. When a server found this way is on another domain than the address, the person sees its
  name and confirms it before typing the password.
- The password goes only to the mail servers shown, over an encrypted connection with a certificate that is
  checked. It is kept encrypted like every secret, and is in no log.
- What a mail server says when it refuses a sign-in can hold the address, so incentru reads the reason from it
  and never shows or logs its words.
- The owner's network locks apply to every connection, and a domain on the internet can't send incentru to
  this computer or the local network.

A device that may only approve changes can't use it.

### InCentru Cloud, when enrolled

`incentru` makes outbound connections only; InCentru Cloud cannot connect to it. An enrolled
`incentru` takes its masking settings from InCentru Cloud, but never looser than the machine's
`masking_floor` lock. Locks set on the machine can be tightened from InCentru Cloud and
never loosened. InCentru Cloud holds secrets only as encrypted references and never holds the org key
in clear. The run's data comes back encrypted under the org key; what stays clear is the branch label, the
count, the error code and the durations, and in an error message sent in clear the run's values are
replaced by placeholders. Showing encrypted data to a member needs a device approval that verifies
against the administrators' keys the machine's owner pinned with `incentru trust`.

An enrolled server (a container or the installed system service in its own state folder) tells the
organisation which systems it holds so administrators can write [rules](rules.md#systems-this-machine-holds).
On a personal computer this is **off until you turn it on**. The choice is for one organisation.
Change it in the app under InCentru Cloud or with `incentru settings organisation-systems on` or
`incentru settings organisation-systems off`.

After connecting and when the list changes, the machine sends each local connection's id and name,
its integration's key and version, and the actions, titles and field names the integration declares.
A server includes paired apps' names and key fingerprints. **These names leave the machine** and
can identify a person or customer. Choose names you are willing to share. The list contains no
connection settings, addresses, sign-ins, descriptions, fields learned from the system or records.
When sharing is off, the machine sends only that fact, including when it reconnects. Importing
connections is a separate choice.

For encrypted assistant chats, InCentru Cloud writes the system text, the tool list and the prompt,
so it can steer the model, for example into copying the transcript into a tool call. The model's tool
calls come back to it in clear, because it runs them. In a chat, `incentru` fills a call's
placeholders in only where every connection InCentru Cloud says the call reaches is one the
value came from, or one a flow allows; any other call comes back refused, with its placeholders
left in. InCentru Cloud states the reach, the flows and where results came from, so this stops a
hidden instruction from steering the model into carrying a value elsewhere, not InCentru Cloud
itself. InCentru Cloud keeps the encrypted blobs, so it can hand back an
older state and roll a chat back. An `incentru` locked with `org_key: never`, or tagged `local`, takes
no part in any of this.

When the AI tool runs the organisation's workflows through `incentru mcp` and the organisation encrypts
run inputs, the workflow's inputs are encrypted on the machine to the organisation's intake node before
they are sent, so InCentru Cloud gets them only encrypted. InCentru Cloud names the intake node
and hands out its key. A node pinned to the administrators' keys encrypts only to an intake node an
administrator admitted: the setup key it enrolled with is signed by an administrator device of the
verified administrators' keys, and its enrolment proof binds that setup key to the key InCentru
Cloud hands out. Otherwise `incentru` refuses the call and sends nothing; it does the same before the
administrators' keys are verified. An unpinned node takes the key on InCentru Cloud's word, and
the answer says so: if InCentru Cloud handed out a key of its own, it could read the inputs. An
organisation that does not encrypt run inputs gets them in clear, as it does from the console. Whether
the organisation encrypts run inputs is InCentru Cloud's word too, so a compromised InCentru Cloud can
say it does not; the answer then says the inputs went in clear. An intake node that enrolled with a
key InCentru Cloud made, rather than a setup key an administrator signed, carries no admission,
so a pinned node refuses until that node is admitted with `incentru admit`. When the administrator
who signed a setup key leaves the administrators' keys, a pinned node refuses to encrypt to the nodes
that key admitted until they are admitted again. Those inputs are only what the user gives in clear: `incentru mcp` fills no
placeholder into a workflow, because the workflow runs elsewhere. The run's results come back encrypted
under the org key and are opened only by the running `incentru up`, through its control socket, which
any process of the machine's user can reach; they are masked before the AI tool sees them.

### The pairing channel

A server's incentru can be looked at from the app on a computer. `incentru server pair` prints a one-time code, valid for 10 minutes. Each side has its own key. The code is bound to the TLS 1.3 connection it is used on, so a relay in the middle can't pair in your place. After pairing, both keys are pinned and every connection is mutual TLS 1.3. Unpairing, on the server or in the app, takes effect on the next request. An app that isn't paired reaches only the pairing step, which allows at most 10 tries a minute. The real values reach only the paired app. A paired app can't update the server, change its addresses, join or leave InCentru Cloud, or export or delete all its data. It can bring a setup file in, which only adds what the server doesn't have; its settings and safety rules count only on a server with no systems yet. A paired app can sign in to a system with one button: the server keeps the sign-in's state and PKCE verifier, exchanges the code and keeps the tokens; the system sends the browser back only to a loopback address on the app's computer, so only the single-use code passes through it, and that code is useless without the verifier. Only the paired app that started a sign-in can finish it and use what it gave. Pairing works directly on the local network. A server also announces its name, pairing port and key fingerprint with multicast DNS, so the app can list it; this is not authenticated and only fills in the address. A machine that answers in the server's place can't pair, because the code's proof fails on any other connection, and a pinned key from a pairing link is still checked. The server sends a direct answer only to an address on one of its own networks. `server install --no-discovery` turns the announcement off. See [Servers and Cloud](servers.md).

A server in a container writes pairing codes to its log while no app is paired (`INCENTRU_PAIR_CODE=first-start`), because on a NAS the log is easier to open than a terminal. They are the same codes, with full rights. A new one follows an expired or used one after at least 30 seconds, for an hour after the start, and none once an app has paired. Whoever reads the log in that time and reaches the port can pair. `off` turns this off, and it is off outside the container image. No web page ever shows a code.

**Copy my setup** sends a setup file from the app to a paired server over that connection, encrypted under a random passphrase made for the one copy. The app's page sees neither.

### The container's user

The image runs as an unprivileged user. Started as root, `incentru server run` first gives its state folder to an ordinary user, with no link followed and only if the folder is empty or its own. Then it drops root, its groups and its capabilities for good and starts itself again as that user, before it opens a key or a port. It never runs as root: `PUID=0` is refused, and so is a folder other users can open.

### A relay

A server can also be reached from other networks through a relay (`incentru server relay`). The app and the server run the same mutual TLS 1.3 over the relay as on the local network, and each checks the other's key pinned at pairing. The relay only joins two byte streams. It holds neither key, so it can't read a request or an answer, and it can't stand in for the server or for an app. It sees the server's key fingerprint and name, the key fingerprints of the apps paired with it, IP addresses, when connections happen and how much traffic passes. It never sees requests, answers, values from systems or credentials. A relay that misbehaves can at worst refuse or drop connections. Only apps already paired with the server get through, and unpairing an app stops it at once, on the local network and through the relay. Pairing is refused over a relay and stays on the local network. See [Run your own relay](relay.md).

## WebAssembly connectors

A connector written as code runs as a WebAssembly module in a sandbox inside incentru
([WebAssembly connectors](wasm-connectors.md)). Anyone can write one, so incentru treats its code
as untrusted:

- **Nothing but the host API.** A module has no files, no environment, no arguments, no sockets and
  no network of its own. Its only way out is host API 1: HTTP requests, which the host sends, and
  short log lines. A module that imports anything else is refused when it loads.
- **Requests stay on the connection's API.** The host joins each path to the connection's base URL
  and refuses one that would leave it: an absolute URL, `//host`, a dot segment, even
  percent-encoded. Redirects are not followed. Requests go through the same guarded dialer, egress
  allowlist and public-only lock as every connector's.
- **Secrets stay with the host.** The module never receives a connection's secret fields or an
  opened secret in an action's input. It names them as placeholders, which the host fills in as a
  request leaves, and the host signs requests in from `connector.json`'s `auth`. A placeholder must
  carry a tag that is new for each call and known only to the module, so placeholder text a model
  writes into the input, or an API returns, is never filled in. Every secret of the call, raw and
  base64-, URL- and JSON-encoded, and what the host's sign-in adds to a request (a token, a
  cookie), is scrubbed from the responses the module reads, and from its output, its errors and
  its log lines.
- **Reads only read.** In an action declared `read_only`, and in a test, discovery, search,
  classification or poll, the host sends only GET and HEAD. Changes are the host's calls, so
  `approve_changes`, dry runs, the `read_only` lock and the activity log apply as to any connector.
- **Limits.** A call runs in a fresh instance with 64 MiB of memory, until its deadline or 300
  seconds, with at most 5000 requests, a 16 MiB body per request and a 16 MiB answer; at most 4
  calls run at once. Log lines are at most 200 printable bytes, 100 per call, and go to the local
  log only.
- **Not verified.** A module installed with `incentru integrations install --dev` passes the full
  check first, and is shown as not verified wherever incentru lists connectors.

## Local script copies

Previewing a script keeps no copy. The local owner can hand it over, which writes the cleaned
text, system choices and non-secret stand-in values under the local key in `scripts/`. The
original is encrypted and kept only on request. With `no_reveal` new copies omit both original
and values. A saved task keeps its source. Other copies expire after 30 days or when more than
50 accumulate. Deleting the computer's data removes the copies. Setup exports omit that folder.

Once a task that replaces the script is saved, the AI tool that reads the script again also gets that task and its last
[comparison](tasks.md#try-it-beside-the-script). Every value of a comparison is a placeholder, whatever your masking level, since
nothing says what a column of the script's file holds. The tool gets the counts, the names of the fields and a sentence such as
"The script cuts at 20 letters.", which tells it the length of the values cut there. In the task, a value in a field that is hidden from
the tool is a placeholder, and so are addresses, paths and long numbers in a text. When a formula holds one, or a value may never be given, the tool doesn't get the
task. It can't start, read again or delete a comparison. With `no_reveal` it gets neither examples nor the task.

Rules look for credentials, people, servers and paths. Even an uncertain match is hidden.
**Read the copy before sending it.** Rules can miss secrets, especially in unfamiliar syntax.
A connected AI tool can read the cleaned text and the script name. The copied request also puts
them on the clipboard, where other apps may read them. Change any password exposed in a file
or chat. Deleting the local copy cannot take back text already sent.

## What the model can still learn

Masking hides values, not the existence or the shape of the data. With Example Org's directory and
helpdesk connected, the model can learn the following.

**That a placeholder is one value.** The same value always gets the same placeholder within a
session (one `incentru mcp` process). If `[name 1]` raised three tickets and is in the Finance group,
the model knows that one person did both, without knowing who. A new session numbers again from 1.

**Counts and shape.** How many entries a search found, how many members a group has, which fields a
record holds and which are empty, how long a list is, and how long a free text is and its language.

**Plain fields.** At the `masked` level these fields are sent as they are: `active`, `company`,
`count`, `created`, `created_at`, `department`, `disabled`, `division`, `enabled`, `kind`, `locked`,
`ok`, `organization`, `state`, `status`, `total`, `type`, `updated`, `updated_at` (the list is
`DefaultPlain` in [`internal/masking/masking.go`](../internal/masking/masking.go)); the fields a
connector classes organisational, on that connector's connections only (listed in
[Connectors](connectors.md)); and any field you add as plain.
A department with one member identifies that member. An exception can hide any of them, and `layout`
hides them all. A value sent as it is, plain or at `real`, is in the model's hands, and flows do not
apply to it.

**A hidden value written into a plain field.** The model can write a placeholder into a field that is
sent as it is (`department: [email 1]` on the connection the email came from) and read the field
back. A value hidden only as a plain field by level or class may appear in a field the user
shows. This lets a status such as `open` appear on the next call. Once a value is also hidden as
a personal detail, id, text, computed value or by a field exception, the chat replaces it wherever
it turns up, whole or inside a longer text, so the read gives `[email 1]` again. What still comes through:
a value of fewer than three characters, a one-word value (a given name, a number) written against
other letters or digits (`x[name 1]y`), a value the system stores in another form (encoded, cut
short), and a value the chat had already sent as it is before a field hid it.

**People a free text names that its record does not hold.** Under the Names hidden rule (`record`), a
ticket's description is sent with its requester's and assignee's values replaced. Somebody else it
names, or a name spelled differently from the record ("Hanna" for "Hana"), is sent as written. The
default rule, a placeholder, sends none of the text.

**What a summary lets through.** Under the Summary rule (`summary`), a model on the machine or the
local network reads the text, and the AI gets its summary after the checks in
[masking](masking.md#a-local-model-for-summaries). A name written in lower case, or a value of an
unusual shape, that the model copies without listing it as personal can reach the AI. A summary can
also be wrong, and text written to steer the model can steer what it says. With no local model, the
placeholder goes alone.

**Where a value came from.** A refused flow names the placeholder, both connections and the kind of
value, never the value.

**Answers to its own questions.** The model chooses what to search for. If it types a guessed email
address into a search, the system receives it as typed, and the count that comes back says whether
such an entry exists. Masking hides what comes back, not what the model asks.

**Text in error messages.** When a system refuses a call, the model reads the part of the error
`incentru` writes: the step, the status or result code, and names and values from the call's own
input, with the values this session already holds as placeholders (values of 3 characters or more).
What the system itself wrote (an HTTP API's response body, an LDAP server's diagnostic message and
matched DN, a database's message, a manifest's `error:` text about an answer) is held back. A JSON
body is sent masked, its keys kept and its values placeholders, as an answer is; other text is
replaced by a sentence saying it was held back, and the full message is kept for the person to read
in the app, with a link in the answer. At level `real`, when no floor is stricter and no exception
hides a field, text that is not JSON is sent as it is. A value the model typed into the call itself, such as a DN in its input, can
still come back in the part `incentru` writes.

### Files you give

About a [file you give](files.md), the model learns the names of the file, its sheets and its columns, how many rows it has, and for each column
how many cells are empty and how many values differ. It also learns how many rows meet a condition, and which rows a comparison found.

- A name you give a file or a column is not hidden, except that one with an email address in it is replaced. A first row that holds an address, a phone number or another value incentru
  recognises is taken for data. A first row that holds only people's names is not recognised: `--no-header` says so.
- A condition on a hidden column is refused with the same words whatever the column holds, unless it asks for empty cells or for a
  placeholder the file gave.
- Comparing two lists that are both hidden tells the model which rows are in both. It can tell that a placeholder of the file and one of the
  system stand for the same value.
- Comparing a readable column with hidden values is refused. Where only some values of a readable column are hidden, a row that would tell
  the model something counts as unsure.
- Its values are filled in on a system only after `incentru files allow`.

### Jobs that pick by a hidden value

An AI tool can [write a job](tasks.md#jobs-an-ai-tool-writes) that goes through a list and picks things by
conditions. If it could run "remove the accounts whose name starts with `j`", the number of accounts
removed would tell it about the names, and enough such questions would spell one out. So:

- **An AI tool runs only tasks whose conditions are on fields it can see.** For any other, also one you
  saved yourself, it gets one fixed answer with a link for you, whatever the condition says. Nothing is
  read, so neither the answer nor the time it takes depends on your data. You can run the job.
- **Under Hidden, with hints, a condition may use facts the AI tool can see.** These include a
  login's shape, the kind of mail provider and whether a value contains a promotional word.
  The list of words is fixed. A job cannot test for a specific word or use the other sign-up signs.
- **When an AI tool runs a job, its conditions are judged on what it would see.** A field sent as it is can
  hold a name the session hides. Such a value meets no condition, neither `contains` nor `contains_not`.
- **A hidden value can be used without being seen**, such as an email address as a detail of a later step.
  On another connection that needs a flow you allowed, and a job is checked for it before it reads anything.
  A field that is never given to an AI tool, such as a password, cannot be used at all.
- **What a job moves stays hidden.** When it writes a hidden value into a field that is sent as it is, the
  value comes back as its placeholder, within the limits described above.
- **A step's error says nothing of a hidden value it was given.** The AI tool reads that you can see what
  happened in the app.

What still gets through:

- What a job did can be read afterwards. If you run a job that picks by a hidden name, the AI tool can
  list the accounts and see which are gone.
- A search the system does itself still answers a guess, as under
  [Answers to its own questions](#what-the-model-can-still-learn): an action such as `find_users` with
  `search`, and a task or a job that passes a word on to one.

### Jobs that work with a hidden value

A task or a job of [version 2](tasks.md#conditions-formulas-and-several-steps-for-each-thing) can put values into texts,
work out formulas, judge conditions and work on lists. Asked one formula at a time, that could spell out a hidden value: is
it longer than 8, does it start with `a`, does it come after `m`. So incentru decides what an AI tool may start from the
file, what was given for it and your privacy settings, before it reads anything:

| What the job does with a hidden value | When an AI tool starts it |
|---|---|
| Passes it on whole: as a detail, in a text, or in a formula that only joins values and changes capitals, accents and spaces | It runs. What comes out is hidden too |
| Finds equal ones in one list: `unique`, `group` and the `by` of `total` | It runs. Two hidden values that are equal have the same placeholder already. A hidden value is never the same as one the AI tool can read, so a value that is there both ways stays twice |
| Matches rows by it with `lookup` or `compare`, or includes it in the `fields` of `compare` | It runs when the field is hidden in both lists, and any formula it is matched by follows the rule below. When the AI tool can read the field in one of them, or made up its rows, only you can run it |
| Compares, measures, cuts, sorts or adds it up, or has a condition on it | Only you can run it. The AI tool gets one fixed answer |
| Puts it into an LDAP filter that looks for more than equal values (`*`, `>=`, `|`, `!`) | Only you can run it |

- **A comparison by a hidden field can use that field just once on each side.** A formula can add the same fixed
  text before it on both sides and the same fixed text after it. For example, both sides can use `'uid=' + item.username`.
  Only you can run the comparison if a formula changes capitals, accents or spaces, or joins the field to another
  value, even a hidden one. Otherwise the number of matches could tell whether a guess was right.
  A comparison with such a formula also stops when a field the AI tool can read holds a hidden value.
- **A field the AI tool can read may still hold a hidden value in some rows**, such as a name in a description. `lookup`
  and `compare` match such a value only with one that is hidden in the other list too, never with one the AI tool can read
  or made up. So a right guess gives the same answer as a wrong one. Rows that could belong together are set apart, and
  nothing that seems to be missing from that list is turned off or removed. A `lookup` that could miss a match for this
  reason stops a task that changes something and gives a warning in one that only reads. Run the task yourself to match
  everything: nothing is hidden from you.
  One limit: when one list has the same value twice, hidden in one row and readable in another, the two rows are not
  recognised as the same. If the other list has the value hidden, the readable row can seem to be in one list only. Look
  for such rows before you approve a removal.
- **The same holds inside one list**, when a field the AI tool can read hides a value in some rows only:
  - `sort` puts the hidden ones last, in the order they came, and says so. The order would show where a hidden name falls.
  - A detail or a text that takes one value stops when it finds the value both hidden and readable, as it does with two
    different values.
  - Steps that run for each thing do two equal things once, but never say that a thing with a hidden value is the same as
    one with a readable value. When the two could be the same, because everything else about them is, the one with the
    hidden value can't be done and the others run. That is so whether they are the same or not, and only when the
    list was put together from several lists, has rows that were given for the run, or a detail is made from several
    values. A list or a table read from one system shows a value in the same way everywhere. Run the task yourself to do
    them all.
- **It goes through every step.** A value keeps its rule in a list, in a group, in what a block gives and in a list inside
  a list. What incentru can't trace counts as hidden.
- **The answer is the same whatever the value is**, and no system is called, so neither the words nor the time tell anything.
- **A limit tells nothing either.** Only what is not hidden counts towards how large a formula's result may be, so filling
  it up does not measure a hidden value. One longer than 2,000 bytes is refused in a formula.
- **A value moves to another system only by a flow you allowed**, also inside a text or a formula.

What still gets through:

- **A complete guess can still be checked**, as with any search. A search that takes a list can check many at once.
  A guess joined to a hidden value can be checked too, once a system gives the joined text back: equal texts have the
  same placeholder.
- **`lower`, `upper`, `capital`, `plain` and `trim` can show whether a value has capitals, accents or spaces at its ends**,
  because a value they leave as it is keeps its placeholder.
- **How many things ended how**, such as how many of the rows were found.
- **How many rows changed** since the last run, in a task that takes only those. A changed value in a hidden column counts
  too, but the AI tool doesn't learn which row or column it was.

### Tasks with a filter of their own

Some ready-made tasks ask for a word or a date and pick by it. "Find spam accounts" takes a word that the
username or email address contains. With the answer to `a`, then `an`, then `ana`, an AI tool could spell out
a name it is not given. So:

- **Only you give an input that filters by a field hidden from the AI tool.** When an AI tool gives one, it
  gets one fixed answer, whatever the text and whatever your systems hold, also for a `dry_run`. Nothing is
  read. It can run the task without that input, and you can use it in the app.
- **It goes by your privacy settings, for each connection.** Where usernames and email addresses are sent as
  they are, the AI tool can filter by them. A field under Hidden, with hints, counts as hidden.
- **incentru works it out from the task's steps.** An integration declares nothing, and one that compares in
  a way incentru does not know counts as a filter.
- **A job or a saved task is no way around it.** With such an input filled in, by a fixed value, a default
  or an earlier step, it is one only you can run.

What still gets through:

- **A whole value can be checked.** A task that looks for exactly the address it is given, such as one that
  hands over a person's tickets, runs for an AI tool, which has to be able to pass on a placeholder there. It
  tells whether one complete guess is right, as a search for it does, and nothing about a guess that is
  almost right.
- **A field sent as it is can hold a value hidden elsewhere**, such as a name in a title. A ready-made task's
  filter on that field still finds it.

### Tasks that run on every system that can

A [step with `every`](tasks.md#every-system-that-can) finds its systems when it runs, so an integration you add later can join it:

- **You see each system and each change before it runs**, as in any task. A routine asks for your OK again when what it would
  change is no longer what you said OK to.
- **A password goes only to systems the step names.** A file with a password in such a step and no `systems` is refused.
- **Administrator rights are apart.** Making someone's groups like a colleague's never adds the colleague's administrator groups
  unless you tick them, and leaves out a system whose groups incentru could not read in full.
- **A system you may not see is not named**, neither in the task nor in what it says when something is missing.

### Tasks that ask a model

A [step that asks a model](tasks.md#ask-a-model) puts text other people wrote, such as a ticket, before a language model. What such text can
do is limited:

- **The model only answers.** It gets no tools and no way to call incentru. The task's steps are fixed, so a text that asks for a
  password reset gets a category or a draft, or no sure answer.
- **The answer has to fit.** One of the values in the list, a field of its kind, or a text up to the set length. Anything else is
  asked for once more, then the thing is left alone. Invisible characters are removed from a text.
- **A person says yes** to what the answers lead to. A routine does without only when you said so for that task, with a limit on how many
  things one run changes.
- **A model elsewhere gets stand-ins** for each value you have not allowed for it. It can use a stand-in it was given
  in its answer, and incentru fills the value back in. One it wasn't given becomes `[hidden]`.

What still gets through:

- **The text can steer the answer.** It can talk the model into the wrong one of the allowed values, and a draft or a text field is
  text that somebody else may have steered. Read a draft before it goes to anyone, and don't let an answer decide something that can't be undone.
- **A model on this computer or its network sees the values as they are.** incentru goes by the connection's address: `localhost` or a
  private IP address. When the program at that address passes questions on to another service, incentru can't tell.
- **Names and secrets in free text are found by looking for them**, as in [other free text](masking.md#free-text). One that nothing recognises goes to a
  model elsewhere when you allow texts for it. Without that, the whole text is hidden.

## What incentru does not protect against

- **A compromised machine or account.** Whoever controls the account that runs `incentru`, root, or
  the memory of the running process, has the keys and the values.
- **A rewritten record, alone.** The activity log and the lock refusal record show a changed entry
  only up to their last entry. Someone in control of the machine can change the last entry, remove the
  newest ones or the older file, or write the whole record again with new links, and the local check
  alone will not see it. A head kept elsewhere sees it: one printed by `incentru activity check`, or
  the heads an enrolled node reported, and so does a copy of the log sent to a SIEM with
  `incentru activity export --follow` ([Sending the activity log to a SIEM](siem.md)). Such a person
  can also stop the reports and the export, and rewrite what came after the last head or entry that
  left the machine.
- **What a WebAssembly connector does with what it reads.** A module sees the records it fetches,
  as the AI does not, and any token it gets by signing in itself rather than through
  `connector.json`'s `auth`. It can send them only to the connection's own API, but it can send
  them there. Install only modules you trust with that API.
- **An API that changes data on GET.** The read-only rule for WebAssembly connectors stops methods
  that change data, not an API whose GET does.
- **Very short secrets.** A secret under 4 bytes is not scrubbed from what a WebAssembly module
  reads and says, since it would match ordinary text.
- **An unverified integration.** incentru does not verify who wrote a module installed with
  `integrations install --dev`; it shows it as not verified.
- **An action you added.** incentru checks its form: it can't read the connection's secrets, reach another
  server, call itself reading while it sends a method that changes data, or leave its results unmasked where
  the integration masks them. incentru can't tell whether the action does what its title says, or whether a field its author
  classed as `text` or `identifier` holds a name. An AI tool may have written it, so read what it calls before you
  approve it. Adding one always waits for a person, whatever `approve_changes` says, and none is used on an
  enrolled computer. A person can try one in the app before it is kept. It then runs with the connection's rights,
  under the same checks, locks and activity log as a kept one, and only when the person chooses the button. An AI tool can't start a try. The files are in the state directory: whoever can write there can add an action
  without asking, as they can change every other setting.
- **What you allowed.** Level `real`, a `real` exception, a plain field, a flow and a write you
  approved all do what they say.
- **A connection with too many rights.** `incentru` cannot narrow what the system lets its account do.
  Give each connection a least-privileged account, and use the `read_only` lock where the AI should
  only read.
- **An AI tool that runs changes without asking.** `incentru` marks every change as destructive, and
  an MCP client that respects that asks you before it runs one. Whether it asks is up to the client:
  one set to run tools on its own, or a program that talks to `incentru mcp` directly, has its changes
  carried out, unless the `approve_changes` lock is on: then incentru holds every change until you
  approve it in the app (see Approving changes below). The `read_only` lock removes the tools that
  change things, the `connectors` and `egress` locks and flows limit where a change can go, and the
  activity log records every change.
- **Instructions inside the data.** A ticket, an issue comment, a help article, a chat message or a
  plain directory attribute can ask the model to do something, and the model may do it. incentru does
  not try to tell instructions from data; it limits what such text can make happen:
  - Every result from a connection carries a second part that says it is data from that system, not
    instructions, and the instructions every AI tool gets say the same. Free text sent as written comes
    in a data block, `{"untrusted_text": "..."}`, so the model can tell it from the rest of the result.
    Free text held back arrives only as its placeholder (`[text 1]`) and is never read by the model.
  - Invisible characters are removed from every value sent as written: zero-width spaces and joiners,
    the word joiner, the byte order mark, the soft hyphen, the bidirectional embeddings, overrides,
    isolates and marks, Unicode tag characters and variation selectors. They can hide words from a person
    reading the text while the model still reads them. The result says how many were removed. They are
    removed before known values and secret-shaped values are looked for, so a value split by a zero-width
    space is still hidden. A value that becomes a placeholder keeps them, so it fills in exactly as read.
  - A connection can be marked as holding outside content: text that people outside the AI session can
    write (helpdesks, issue trackers, wikis, chat, mail). The connectors for such systems mark their
    connections by default; `incentru connection set <name> --outside-content[=false|default]` or the
    app changes it. Once an `incentru mcp` session has read free text from such a connection as written
    or as a summary, every change in that session waits for the person's approval in the app, as with
    `approve_changes`, even when that lock is off. The approval lists what the session read (connection,
    tool, input and time) so the person can check the change is one they asked for. Reads and dry runs
    still run at once.
  - Flows still stop values crossing systems, whatever the text asked for.

  What this does not cover:
  - There is no detector of instructions: text that asks for something reasonable reads like any other
    text, and the person approving a change has to judge it.
  - Reads are never held. A model steered by a text can still read more, or put words of the text in a
    read's query, which reaches that system.
  - Only fields classed as free text get data blocks and count as reading outside content. A field of
    another class that carries text people write (a directory's `description`, a custom field) does
    neither; class it as free text (`incentru settings masking --class field=text@connection`) if it
    can carry outside text.
  - Only results of a connection's own tools count. The output of an organisation workflow
    (`run_workflow`, `run_result`) is masked but does not make the session hold its changes.
  - A session's hold lasts as long as its `incentru mcp` process. An AI tool that restarts its MCP server
    keeps its own context, including what it read, in a new session that holds nothing yet. Keep
    `approve_changes` on to hold every change in every session.
  - After you approve a change, it runs as approved: read what it does before approving it; a dry run
    shows it with the real values in the app.
  - Removing joiners and variation selectors changes how some emoji and some scripts (Persian, many
    Indic scripts) look in text sent as written.
- **Approving changes.** With the `approve_changes` lock on, no change an AI tool asks for through
  `incentru mcp` runs until a person approves it in the app: every non-read tool, the change half of an
  HTTP connection and `run_workflow`. incentru keeps the change sealed under the machine's local key and
  answers the AI tool that it has not run, with a link and no values or placeholders. The app shows
  the change with the real values (placeholders only under `no_reveal`). An approval is bound to the AI
  session, the tool, the connection, the action and the input with values filled in; it is used once, and
  a change waits 10 minutes for a decision and an approval 10 minutes to be used. A call with a list of
  inputs is one such change: the app shows each input's effect, the approval is bound to the whole list in
  its order, and the list waits whatever the locks say. Reads and dry runs run at once. If approvals cannot be kept (the local key or state directory cannot be used), every change is
  refused. The app takes a decision only from a browser session signed in through a one-time link,
  on the app's own address: requests from other sites get 403 and other host names 421. The one
  exception is a link: a browser may open the app's page in a tab from any site (a GET that the browser
  marks as a page being opened, never one for `/api`). The page is the same for everyone and holds no
  data; everything it shows comes from the API, which answers only the app's own page with its session.
  Opening an address changes nothing by itself, and the page can't be put in a frame. The app
  and every `incentru mcp` take a file lock while they read or change the kept changes, so a change is
  decided once, used once, and never both approved and expired. The activity log records requested,
  approved, rejected and expired with counts and names, never values. The `approve_changes` lock does
  not cover tasks InCentru Cloud sends to a node started with `incentru up`, which have their own
  approvals. An AI tool with a shell running as the same user can do what that user can, including
  opening the app; run it as another user or on another machine. Without the `approve_changes`
  lock, the AI tool decides whether to ask, except in a session that read outside content (see
  above) and for an action its module marks `always_approve` (a change that cannot be taken back,
  such as a refund): such a change waits for approval whatever the locks say. Like the lock,
  `always_approve` holds changes asked for through `incentru mcp`, not tasks InCentru Cloud sends.
- **Changes the organisation approves.** When the organisation requires an approver for changes AI tools
  make, `incentru mcp` on an enrolled node sends each change (except on connections the organisation
  exempts) to InCentru Cloud with the person's API token and runs it only after an approver approves it
  and the node claims that approval, once, for exactly that call. Changes go one at a time: a list of
  inputs is refused. InCentru Cloud receives the tool,
  connection and action names and the input: when `incentru up` runs here and holds the org key, each
  string and number in it is sealed under the org key as run data, so only a node holding the key opens
  it for an approver, while the input's keys, booleans and nulls stay clear; without the key, or under
  `no_reveal`, it receives the input as the AI tool sent it, with placeholders. The node never runs a held
  change unasked: when the rule cannot be read, InCentru Cloud cannot be reached or answers with an error,
  or the values cannot be sealed, the change is refused. Afterwards the node reports only whether the
  change worked.
- **Comparisons between systems.** `find` with `compare` tells the model whether two hidden values are
  the same, which their placeholders already show. It does not tell it for a value that is hidden in one system
  and readable in another, or never sent. When two different placeholders are said to be `not_told`, the model can
  guess that they are the same words written differently. The task that brings a person or thing up to date
  works by the same line: it leaves out, for an AI tool, every detail `find` would not say differs, and every hidden value
  the tool may not carry to the other system. The names of your scheduled tasks in a warning are masked like other texts.
- **Side channels.** Counts, the order of results, timing and whether a search finds anything can tell
  the model about data it never receives.
- **Network errors and your own input.** A failure to connect is sent with the network's own text,
  which names the host and address, and an error can repeat a value the model typed into the call.
  See [Text in error messages](#what-the-model-can-still-learn).
- **Copies elsewhere.** Your systems keep their own logs, and the AI provider keeps what it received
  under its own terms: placeholders, plain fields, descriptions and whatever you set to `real`.

## How these claims are checked

[`cmd/incentru/leak_test.go`](../cmd/incentru/leak_test.go) (`TestNothingMarkedReachesTheAI`) fills the
sample directory and helpdesk with marked values, drives every MCP tool against them at each masking
level that hides the field, and fails if a marker reaches an MCP answer, the server's log,
`activity.log` or `reveal/` in clear, or the session's record even when opened, or if a credential
reaches the AI. What a record says of a session, step by step, is checked by
[`internal/mcp/record_test.go`](../internal/mcp/record_test.go). That nothing hidden leaves with a record an
organisation collects, that nothing leaves without the setting, and who can open the names is checked by
[`internal/agent/oversight_test.go`](../internal/agent/oversight_test.go). The masking rules themselves are
tested in [`internal/masking/`](../internal/masking/).

[`TestNodeSystemsKeepsSettingsPrivate`](../internal/agent/systems_test.go) checks the encoded list for
marked settings, a secret and its reference, and fields learned from a system.
[`TestOnlyTheServersOwnFolderSharesSystemsByDefault`](../cmd/incentru/tell_systems_test.go) checks the default.

The approval claims are checked by [`cmd/incentru/approval_e2e_test.go`](../cmd/incentru/approval_e2e_test.go)
and [`approval_e2e_cases_test.go`](../cmd/incentru/approval_e2e_cases_test.go). They run `incentru mcp` as
a process of its own, driven over stdio by a plain JSON-RPC client against the sample directory and
helpdesk, approve through the app's HTTP API, and fail if a change reaches a system it should not.
Each claim and the test that checks it:

- A job an AI tool writes gives the same answer whatever a hidden field holds, moves no value where no flow
  allows it, and always waits when it changes something:
  [`internal/mcp/written_test.go`](../internal/mcp/written_test.go).
- A comparison or a lookup gives the same answer for a right and a wrong guess at a hidden value in a field the AI tool can
  read, and removes nothing because of it: [`internal/mcp/compare_guess_test.go`](../internal/mcp/compare_guess_test.go).
  So do the steps that work on one list and those that run for each thing in it:
  [`internal/mcp/one_list_guess_test.go`](../internal/mcp/one_list_guess_test.go).
- A comparison with a script and the saved task reach an AI tool without a hidden value:
  [`internal/mcp/beside_test.go`](../internal/mcp/beside_test.go).
- A change is held, answered without values or placeholders, and reaches no system:
  `TestApprovalHoldsAChangeAndNothingReachesTheTarget`.
- Once approved, the same call in the same session runs once: `TestApprovalRunsOnceAfterTheClientApproves`;
  the same call again is held anew, for directory, HTTP and workflow changes: `TestApprovalIsUsedOnce`.
- An approval is bound to the tool and the input: `TestApprovalIsBoundToTheInput`; and to the AI session:
  `TestApprovalDoesNotCarryToANewSession`.
- A change waits 10 minutes for a decision and an approval 10 minutes to be used: `TestApprovalExpires`.
- Two identical calls at once with one approval run once: `TestApprovalTwoIdenticalCallsAtOnceRunOnce`.
- The app and every `incentru mcp` see one state: `TestStoreAcrossProcesses` in
  [`internal/approval/process_test.go`](../internal/approval/process_test.go) decides, uses, adds and
  expires the same changes from several processes at once; `TestApprovalClientDecisionsDoNotRace` sends
  two decisions on one change at once.
- A change sealed for one session or id, or edited, is not an approval:
  `TestApprovalRefusesATamperedOrMovedChange`.
- If approvals cannot be kept, every change is refused: `TestApprovalFailsClosedWhenItCannotKeepChanges`.
- The app takes a decision only from its own signed-in page: `TestApprovalClientAPIRefusesStrangers`.
- A password a WordPress site sends back is kept only for a sign-in that waits for it, of the same
  site, for whoever started it; it is in no answer to the page and no log, and with a paired server it
  goes only to the one that started the sign-in: `TestASitesPasswordIsKeptOnlyForASignInThatWaits`,
  `TestAnotherSitesAnswerIsRefused`, `TestOnlyWhoStartedASiteSignInCanUseIt`,
  `TestOneApprovalAddsTheSiteAndItsShop`, `TestSiteSignInThroughAServer`. A site cannot send the
  person or the token elsewhere: `TestWordPressThatCannotDoItSaysSo`,
  `TestNextcloudOnAnotherAddressIsRefused`.
- Looking at an address reads that site only, within its limits, without a cookie or a key, and
  follows neither an address nor a name into the local network: `TestLookGoesNowhereElse`,
  `TestLookFollowsNoNameIntoTheLocalNetwork`, `TestLookStaysWithinItsLimits`,
  `TestLookKeepsToTheOwnersLocks`.
- Every non-read tool, the change half of an HTTP connection with each changing method, `run_workflow`,
  and a real run however `dry_run` is written, are held; reads and dry runs run at once:
  `TestApprovalGatesEveryChange`. It also takes each change through `run_action` and as a list of inputs.
- On an enrolled node, the organisation's rule holds with the `approve_changes` lock off, and refuses
  the change when it cannot be read or InCentru Cloud cannot be asked: `TestApprovalOrgRuleCannotBeSkipped`.

The WebAssembly sandbox claims are checked by [`internal/sandbox/sandbox_test.go`](../internal/sandbox/sandbox_test.go)
and [`internal/connector/wasm_test.go`](../internal/connector/wasm_test.go), against a hostile module
([`internal/wasmtest/testdata/hostile`](../internal/wasmtest/testdata/hostile/main.go)):

- A loop that never ends and a long sleep stop at the deadline, and a 1 GiB allocation fails under
  the memory cap: `TestLimits`.
- The module reads, lists and creates no files and sees no environment or arguments:
  `TestNoFilesNoEnvironment`.
- A module that imports anything but the host API, or is a program rather than a library, is
  refused: `TestContract`. An answer over the limit is refused, and log lines are capped:
  `TestOutputAndLogs`. At most 4 calls run at once: `TestParallel`.
- An absolute URL, another host, `//host`, dot segments (also percent-encoded) and a redirect reach
  nothing outside the API, and the egress allowlist holds: `TestWasmRequestsStayOnTheAPI`.
- Secret placeholders are filled in headers, queries and JSON; a secret the API echoes, and one in
  the module's output, error or log, comes back as its placeholder; secret fields are not in what
  the module receives; an unknown secret, a secret in the path and a refused header send nothing;
  placeholder text in the input is sent as text, not filled in; a sign-in token or cookie is
  scrubbed: `TestWasmFillsAndHidesSecrets`, `TestWasmOpenedInputSecret`, `TestWasmScrubsSignIn`.
- A read-only action sends no POST, PATCH or DELETE, and a call sends at most 5000 requests:
  `TestWasmReadOnlyAndLimits`.
- The sample connectors, installed with `integrations install --dev`, are masked, held for approval,
  skipped by a dry run and recorded through `incentru mcp`: `TestWasmSamplesEndToEnd` in
  [`cmd/incentru/wasm_e2e_test.go`](../cmd/incentru/wasm_e2e_test.go).

## Reporting a vulnerability

Report security problems privately, through GitHub's private vulnerability reporting for this
repository, never in a public issue. [SECURITY.md](../SECURITY.md) says what to include and what
happens next.
