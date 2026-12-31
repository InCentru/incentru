# Integration releases

Integrations for particular systems (Keycloak, GitLab, Jira and others) are released from the
[integrations repository](https://github.com/InCentru/integrations), each with its own version.
This page describes what a release is made of and how incentru checks one. To write a module, see
[Write a connector](write-a-connector.md).

## What an integration can be

An integration is a [declarative module](connector-language.md) or a
[WebAssembly module](wasm-connectors.md), and nothing else: no native programs, no scripts, no
external MCP servers. A declarative module is data that incentru's engine runs. A WebAssembly module
runs in incentru's sandbox and reaches its system only through the host API, under the connection's
limits. Installing an integration therefore never runs code of its own on the machine outside
that sandbox.

A module says what it needs: `kind`, plus `language` (declarative) or `host` (WebAssembly). An
incentru that reads an older language or host API refuses the module and says to update.

## How a release is made

Each integration has a directory in the repository: `connector.json`, its logo, `README.md`,
`CHANGELOG.md`, fixtures in `tests/`, live scenarios in `tests/live/`, and `compat.json`, the system
versions it is tested against. A WebAssembly module has its source and a `build.json` instead of a
built `connector.wasm`.

When a new version reaches the main branch, the release workflow:

1. tests the module: its fixtures, and its live scenarios against each system version in
   `compat.json`, started in containers (see [Test it](write-a-connector.md#8-test-it));
2. builds a WebAssembly module's code from its source, in the container image `build.json` pins
   by digest;
3. packs the bundle and writes the release document with the test results;
4. signs the release document, publishes the release under the tag `<key>/v<version>`, and
   publishes a new signed index.

What is signed is what the workflow built and tested from the tagged source: the release document
names the commit, and holds the hash of every file in the bundle.

## The files of a release

| File | What it is |
|---|---|
| `<key>-<version>.tar.gz` | The bundle: `connector.json`, the logo, `connector.wasm` (WebAssembly only), `README.md`, `CHANGELOG.md` and `tests/*.json`. |
| `<key>-<version>.release.json` | The release document. |
| `<key>-<version>.release.json.sig` | Its signature. |

The bundle is reproducible: its entries are sorted, and carry no times, owners or modes of their own.

A bundle holds at most 1,000 files, including test fixtures. The files together can take up to
40 MiB. The same limits apply to the files installed from a folder. The compressed bundle also
has a limit of 40 MiB.

incentru 0.5.0 and earlier accept at most 200 files. Before publishing a larger bundle, make sure
the integration requires an incentru release that supports it. Older clients check every release
in the marketplace index and reject the entire index if even one release exceeds their limit.

The release document (schema `incentru-integration-release/1`):

```json
{
  "schema": "incentru-integration-release/1",
  "key": "keycloak", "version": "1.3.0", "name": "Keycloak", "kind": "declarative",
  "contract": 1, "language": 2, "category": "identity", "description": "...", "publisher": "...",
  "source": {"repository": "https://github.com/InCentru/integrations", "tag": "keycloak/v1.3.0", "commit": "<40 hex>"},
  "bundle": {"name": "keycloak-1.3.0.tar.gz", "sha256": "<64 hex>", "size": 18234},
  "files": [{"path": "connector.json", "sha256": "<64 hex>", "size": 40211}],
  "digest": "<64 hex>",
  "compatibility": {
    "system": "Keycloak",
    "results": [
      {"system_version": "26.8.2", "mode": "live", "result": "pass", "date": "2026-01-02", "incentru": "v0.3.0"},
      {"api": "Admin REST API", "mode": "fixtures", "result": "pass", "date": "2026-01-02", "incentru": "v0.3.0"}
    ]
  },
  "released": "2026-01-02T03:04:05Z"
}
```

- `digest` is the digest a node reports for the module, so a control plane can tell which release
  a node runs.
- `compatibility` lists one result per system version tested live, and one for the API version
  the fixtures were written for. A system with no container (a hosted service) is tested only
  against fixtures, and its result says so. A version known not to work carries
  `"expected": "fail"`.
- A WebAssembly release adds `"build": {"image": "<name>@sha256:..."}`, the image that built it.

## Signatures

A `.sig` file is `{"key_id": "...", "signature": "<base64>"}`: an Ed25519 signature over the
schema name, a newline, and the document with its insignificant whitespace removed. The marketplace
key's public half is part of every incentru build (`internal/marketplace/marketplace_keys.json`);
the private half is held by the integrations repository's release workflow, which signs only after
a maintainer approves the run.

To check a release by hand, from a checkout of incentru:

```console
$ go run ./tools/integrations verify -release keycloak-1.3.0.release.json -bundle keycloak-1.3.0.tar.gz
keycloak 1.3.0 verified: 9 files, built from 0123456789abcdef0123456789abcdef01234567
```

incentru refuses a release signed by a key it does not trust, a document changed after signing, a
bundle whose hash differs from the document's, and a bundle holding any file the document does not
list or whose hash differs.

## The index

The index carries [script signs](connector-contract.md#recognising-a-script), translated system
names and the names of secret fields. This lets the app recognise a system before its integration
is installed. A release declaring signs requires an incentru release that reads language 23.

`https://github.com/InCentru/integrations/releases/download/index/index.json`, with
`index.json.sig` next to it, lists every release (schema `incentru-integrations-index/1`):

```json
{
  "schema": "incentru-integrations-index/1",
  "serial": 12,
  "generated": "2026-01-02T03:04:05Z",
  "integrations": [
    {"key": "keycloak", "name": "Keycloak", "category": "identity", "description": "...", "publisher": "...",
     "logo": "<svg ...>...</svg>", "latest": "1.3.0",
     "releases": [
       {"version": "1.3.0", "url": "https://github.com/.../keycloak-1.3.0.tar.gz",
        "release": {"schema": "incentru-integration-release/1", "...": "..."},
        "signature": {"key_id": "...", "signature": "..."}}
     ]}
  ]
}
```

- Each release carries its own signed document, so a client checks the index and every release in
  it with the same key.
- `serial` grows by one with every index. A client that remembers the last serial it saw refuses an
  older index served again.
- A release that should no longer be installed is marked `"withdrawn": {"reason": "...", "date":
  "..."}`. It stays listed, and `latest` names the newest release that is not withdrawn.
- `logo` is the SVG logo of the newest release, read from its bundle when the index is written.
  The app shows it, as an image only, for integrations that are not installed yet. It passes
  the same logo checks as a module's own logo.
- `recognise` is how the newest release [recognises its system](connector-contract.md#recognising-a-system),
  with `words`, the translations of `is` and `with` by language. `sign_in` is the type of its sign-in
  button, `sign_in_note` the note by it, and `sign_in_notes` that note in other languages. Each is
  left out when the release has none. With them the app recognises a system whose
  integration is not installed yet.
- A release is never replaced: a fix is a new version.

## The marketplace site

The marketplace's web site, <https://marketplace.incentru.com>, is built from the signed index by `tools/integrations`:

```sh
go run ./tools/integrations site -out _site
```

It checks the index, every release in it and the bundle of the release each integration's page shows
against the keys this build trusts, and writes static pages: one per integration, a front page that groups them by what
someone looks after (a website, a shop, an office, a helpdesk), a page per category, a page on
how integrations are verified, `sitemap.xml` and `robots.txt`. Only verified releases appear. When
anything fails to verify, nothing is written and the site already in `-out` stays as it was. The
same index and public incentru give the same files. `-index`, `-keys` and `-base` set the index's address, the keys
file and the address the site is served at.

The site shows what people can install with the newest public incentru, which it reads from that
release's signed manifest. A page describes the newest release that incentru runs and says which
incentru it needs. When a newer release waits for the next incentru, the page says so and what it
brings. When no public incentru runs any release, the page says **Comes with the next version of
incentru** in place of the button and the command. `-public 0.3.0` builds the site for another
version, and `-table FILE` reads another table of releases.

### Which incentru runs what

`internal/releases/releases.json` has a row for each release of incentru, newest first. It lists
the versions of the connector contract, the declarative language and the WebAssembly host API
that release reads, its file limit (`max_files`, 200 when absent) and the connectors it bundles.
The site reads the table at the public release's tag. Tests check the table against the code.

- When a version or the file limit grows or a connector is bundled, change the row `next`, or add
  it on top. Never change the row of a published release.
- When a release is prepared, rename `next` to its version. Without a `next` row, add a row for the
  release, with no connectors when it bundles no new ones.

An integration's page starts with a button that opens the app on **Add** for it, and how it connects.
Then come the jobs it does without AI (its [tasks](connector-contract.md#tasks) with steps), what incentru can keep an eye
on (its [watches](connector-contract.md#watches)), what it adds to reports, and what to ask an AI tool. Every action is in a closed list
below, followed by what the AI sees of its fields by default, setup, the versions it was tested
against, every release with any withdrawal, and its changelog. All of it comes from the integration,
so a new one needs no text of its own, and a part with nothing in it is left out.

## Bundled copies

The integrations bundled with incentru are copies of signed releases. `internal/connector/integrations.lock.json`
pins each one to its release document and signature, and `tools/integrations vendor` writes both:

```sh
go run ./tools/integrations vendor -lock internal/connector/integrations.lock.json \
  -modules internal/connector/modules -set keycloak          # add or move one, to its newest release
go run ./tools/integrations vendor ... -set keycloak@1.0.1   # to one version
go run ./tools/integrations vendor ... -latest               # every locked integration to its newest
```

It checks the index, the release and the bundle against the keys this build trusts, refuses a
withdrawn release and one this build cannot run, and only then writes `connector.json`, the logos
and any `connector.wasm` of each module, and the lock. The README, changelog and tests stay in the
integrations repository. When anything fails, nothing is written. With no `-set` or `-latest`, it
writes the locked versions again.

A test in `internal/connector` checks the copies offline: every lock entry verifies with the trusted
keys, every bundled file has the size and SHA-256 its release lists, the module declares the
release's digest, and every bundled module that is not part of incentru itself is in the lock.

How incentru installs a release, and what it checks, is in [Integrations](integrations.md).
