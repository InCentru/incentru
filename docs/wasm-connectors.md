# WebAssembly connectors

A connector can be code: a WebAssembly module that incentru runs in a sandbox. Write one when the
[declarative language](connector-language.md) cannot say what an API needs, such as logic between
requests, a request format of its own or a calculation on what comes back. Otherwise prefer a
declarative module: it has no code to build or review.

The module is written in any language that compiles to WebAssembly with WASI preview 1
(`wasm32-wasip1`). incentru ships a [Go SDK](../sdk/go) (Go or TinyGo) and a [Rust crate](../sdk/rust).
Two samples for the helpdesk of `incentru demo` are in [`examples/wasm`](../examples/wasm).

To start a connector of your own, use the
[connector template](https://github.com/InCentru/connector-template): a repository with a starter
connector in Go (or TinyGo) and in Rust, fixtures, a reproducible build and a CI workflow that
builds, checks and tests it.

## The module's directory

| File | What it is |
|---|---|
| `connector.json` | the module's description, as for any connector ([the connector contract](connector-contract.md)), with `"kind": "wasm"` and `"host": 1` |
| `connector.wasm` | the code, at most 32 MiB |
| the logo | an SVG file, named by `logo` |
| `tests/*.json` | optional fixtures, which `incentru connector check` runs |

`connector.json` declares the form, the privacy classes, the capabilities and every action with
its schemas, as any module does; the code must have exactly those actions and capabilities.

It may also carry the declarative language's connection-level request keys: `base_url`,
`timeout_s`, `verify_tls`, `ca_cert`, `client_cert`, `client_key`, `retry`, `auth`, `headers` and
`error_message` ([The declarative language](connector-language.md)). The host uses them for every
request the module makes: where requests go, TLS, timeouts, retries and signing in. With `auth`,
the host signs each request in and the module never sees a token. A module without `base_url` sends
no requests. An optional `language` gives the version of these keys; an auth type of language 2
needs `"language": 2`. Checks, operations (`test`, `discover`, `classify`, `search`) and an action's
declarative keys are not allowed: the code does that.

## Host API 1

The host API is how the module and incentru talk. It has a version, `host`: incentru keeps every
host API version it has shipped, and a module names the one it is built for.

### What the module exports

| Export | What it does |
|---|---|
| `memory` | the module's memory |
| `incentru_alloc(size i32) -> i32` | returns a buffer of `size` bytes, which the host writes the call into |
| `incentru_call(ptr i32, len i32) -> i64` | handles the call at `ptr` and returns `out_ptr << 32 \| out_len`, where its JSON answer is |
| `_initialize` | optional: runs once before the call, as a library built for WASI exports it |

A module that exports `_start` is a program, not a library, and is refused: build it as a library
(Go's `-buildmode=c-shared`, Rust's `cdylib`).

### What the module may import

Functions from `wasi_snapshot_preview1`, and these from `incentru_host_1`. Anything else is refused
when the module loads, and the error names it.

| Import | What it does |
|---|---|
| `request(ptr i32, len i32) -> i32` | sends the JSON request at `ptr` and returns the length of its JSON result |
| `result(ptr i32, len i32) -> i32` | copies that result to `ptr`, returns the bytes copied, and forgets it |
| `log(level i32, ptr i32, len i32, count i64)` | writes a line to the local log: level 0 (debug) to 3 (error), the message, and a number |

The host never calls back into the module while it runs one of these, so a result comes in two
steps. A log line is at most 200 printable bytes (a longer or unprintable one is dropped), at most
100 per call, and goes to incentru's own log with the connector's key, never to the model or
InCentru Cloud. Log names and counts, not values.

WASI gives no files, no environment, no arguments and no sockets. Standard output is discarded and
standard error is kept only for `incentru connector check`. The clocks are the host's, to the
millisecond; sleeping is real, up to the call's deadline; random numbers come from the operating
system.

### The call

The host writes one JSON object, the envelope:

```json
{"host": 1, "op": "invoke", "action": "list_tickets", "input": {"status": "open"},
 "connection": {"base_url": "https://helpdesk.example.org"},
 "query": {"entity": "", "text": "", "limit": 0},
 "poll": {"trigger": "", "config": {}, "cursor": "", "max_events": 0},
 "idempotency_key": "4f1c…", "now": "2026-11-24T09:00:00Z",
 "secret_tag": "9b2e…"}
```

- `op` is `describe`, `invoke`, `test`, `discover`, `classify`, `search` or `poll`. `action` and
  `input` are an invocation's, `query` a search's and `poll` a poll's.
- `connection` holds the connection's declared fields, but not those marked `secret` or classed
  `credential`.
- `idempotency_key` is the same for every try of an action.
- `secret_tag` is the tag secret placeholders carry in this call (see [Secrets](#secrets)).

The module answers `{"output": {...}}`, an object, or
`{"error": {"code": "...", "message": "...", "retry_after_s": 30}}`. The codes are `invalid_input`,
`not_found`, `permission_denied`, `conflict`, `rate_limited`, `unreachable`, `timeout`, `transient`
and `permanent`. The message goes to the model as the error's detail, scrubbed; incentru writes
the error's first line itself ("Example Helpdesk list_tickets failed").

`describe` answers `{"output": {"actions": [...], "capabilities": [...]}}`. The SDKs answer it from
the handlers registered; `incentru connector check` compares it with `connector.json`.

The output of `discover`, `classify`, `search` and `poll` has the same shape as a declarative
module's: `{"entities": [...]}`, `{"fields": [{"name", "class", "kind", "why", ...}]}`,
`{"items": [...], "has_more": false}` and `{"events": [...], "cursor": "..."}`.

### A request

```json
{"method": "POST", "path": "tickets", "query": {"status": ["open"]},
 "headers": {"X-Request-Id": "…"}, "json": {"subject": "…"}, "auth": true}
```

- `path` is relative to the connection's base URL and may carry a query. A path that would leave
  it is refused: an absolute URL, `//host`, `..` or `.`, even percent-encoded.
- The body is one of `body` (text), `body_base64`, `json` (a value, sent as JSON) and `form`
  (fields, sent URL-encoded), with an optional `content_type`.
- `auth: false` sends the request without the connection's sign-in.
- The host sets `Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `Upgrade`, `TE`,
  `Trailer` and `Proxy-*`; a request that sets one is refused. `Accept` and `User-Agent` may be set.

The result is `{"status": 200, "headers": {"content-type": "..."}, "body": "..."}`, with header
names in lower case and repeated values joined by `, `, and `body_base64` instead of `body` for a
body that is not UTF-8. A status that is not 2xx is a result, not an error. Redirects are not
followed. When the host cannot send a request, the result is
`{"error": {"code": "...", "message": "..."}}`, with the code `refused`, `invalid`,
`unreachable`, `timeout` or `limit`, and nothing is sent.

The host sends requests as it sends a declarative module's: through incentru's guarded dialer, the
owner's egress allowlist and the public-only lock, with the module's retry rule, and signing in
again once after a 401.

### Secrets

The module never receives a secret. It names one as a placeholder, which the host fills in as the
request leaves. Each placeholder ends in `@<tag>`, where `<tag>` is the envelope's `secret_tag`, new
for every call (the SDKs' `Secret` and `secret` add it):

- `{{secret.<field>@<tag>}}` is the connection's secret field `<field>`.
- `{{secret.input.<name>@<tag>}}` is an opened secret in the action's input. Before the call, the
  host replaces each opened value in `input` with this placeholder, where `<name>` is its place in
  the input with dots between the parts (`{{secret.input.credentials.password@<tag>}}`).
- `|base64` before the `@` fills the value in base64-encoded: `{{secret.api_key|base64@<tag>}}`.

The tag is what makes a placeholder one: text without it, or with another call's, is sent as it is.
So a placeholder a model writes into an action's input, or one an API returns, never makes the host
fill in a secret, even when the module passes that text on.

Placeholders are filled in header values, query values, `body`, and the strings inside `json` and
`form` (before `json` is encoded, so the escaping is right). They are not allowed in the path or the
method. A placeholder with the call's tag that names no secret of the call makes the request fail,
and nothing is sent.

Every secret of the call, 4 bytes or longer, is scrubbed: raw, base64- (standard and URL),
URL- and JSON-encoded, it is replaced by its placeholder (without the tag) in every response the
module reads, and in its output, its error messages and its log lines. What the host's own sign-in
adds to a request, such as a token or a session cookie, is scrubbed the same way and shows as
`[sign-in]`.

### Reads only read

In an action declared `read_only`, and in `test`, `discover`, `classify`, `search` and `poll`, the
host sends only GET and HEAD requests. So an action cannot claim to read and change data: a read
done with POST, as GraphQL and some search APIs do, belongs in an action declared a change. Every
change is the host's call to the connector, so `approve_changes`, dry runs, the `read_only` lock
and the activity log apply to it as to any connector.

### Limits

| Limit | Value |
|---|---|
| Memory | 64 MiB |
| Time | the call's deadline, at most 300 seconds |
| Requests per call | 5000, retries included |
| Request body | 16 MiB |
| Response | the same limit as any connector's |
| Envelope and answer | 16 MiB each |
| Calls at once, per process | 4 |

Every call runs in a fresh instance, so nothing carries over from one call or connection to the
next. A module that runs past its deadline or its memory fails the call with a `timeout` or
`permanent` error.

## Write one

### Go

```go
package main

import incentru "github.com/InCentru/incentru/sdk/go"

func init() {
	incentru.Action("list_tickets", func(c *incentru.Call) (any, error) {
		resp, err := incentru.Get("tickets", nil)
		if err != nil {
			return nil, err
		}
		var body struct{ Tickets []map[string]any }
		if err := resp.JSON(&body); err != nil {
			return nil, err
		}
		return map[string]any{"tickets": body.Tickets}, nil
	})
}

func main() {}
```

Build it with Go 1.24 or later, or TinyGo 0.45 or later:

```sh
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -trimpath -ldflags=-s -o connector.wasm .
tinygo build -target=wasip1 -buildmode=c-shared -no-debug -o connector.wasm .
```

### Rust

```rust
use incentru::{connector, Call, Request, Result};
use serde_json::Value;

connector! {
    actions: { "list_tickets" => list_tickets },
}

fn list_tickets(_: &Call) -> Result<Value> {
    incentru::send(&Request::get("tickets"))?.json()
}
```

The crate is a `cdylib`. Build it with Rust 1.78 or later:

```sh
rustup target add wasm32-wasip1
cargo build --release --target wasm32-wasip1
cp target/wasm32-wasip1/release/<crate>.wasm connector.wasm
```

### Other languages

Any language that builds a WASI preview 1 library with the exports and imports above works. The
Go and Rust SDKs are small; read them for the details of the JSON.

## Check and fixtures

`incentru connector check <dir>` checks `connector.json` as for any module, then loads
`connector.wasm`, checks its imports and exports, runs `describe` (within 5 seconds) and compares
it with `connector.json` both ways, and runs each fixture in `tests/`:

```json
{
  "action": "get_ticket",
  "input": {"id": 99},
  "connection": {"base_url": "{{target}}"},
  "secrets": {"api_key": "fixture-key"},
  "responses": [
    {"method": "GET", "path": "/tickets/99", "status": 404, "body": {"error": "no such ticket"}}
  ],
  "expect": {"error_code": "not_found"}
}
```

- `op` is `invoke` (the default), `test`, `discover`, `classify`, `search` (with `query`, the
  words) or `poll`.
- A local server answers the module's requests with `responses`, matched by method and path; a
  `body` that is not a string is sent as JSON. A request no response matches fails the fixture.
- `{{target}}` in a connection value is that server's address. `secrets` are the connection's
  secret fields.
- `expect` holds `output`, whose keys must equal the output's (a key starting with `/` is a JSON
  pointer), or `error_code`.

Fixtures and live scenarios work the same for every kind of module: see
[Test it](write-a-connector.md#8-test-it).

## Install it while you write it

```sh
incentru integrations install --dev ./my-connector
incentru integrations list
incentru integrations remove my_connector
```

`install --dev` runs the full check and installs nothing when it fails. It refuses a module with
the key of a connector that ships with incentru. It copies `connector.json`, the logo,
`connector.wasm` and `tests/` into the state directory, under `integrations/<key>`. An installed
integration is shown as not verified in `incentru connector list` and in the Client's gallery, and
the `connectors` lock applies to it as to any connector. A running node picks up a change when it
restarts. `remove` refuses while a connection uses the integration. Integrations from the
marketplace are signed and verified: see [Integrations](integrations.md).

## The samples

[`examples/wasm/go-helpdesk`](../examples/wasm/go-helpdesk) and
[`examples/wasm/rust-helpdesk`](../examples/wasm/rust-helpdesk) are connectors for the helpdesk API
that `incentru demo` starts. The Go one signs in through `connector.json`'s `auth`; the Rust one
puts the API key in each request itself, with a placeholder. Build and install them, then run
`incentru demo`: it adds the connections `demo-helpdesk-go` and `demo-helpdesk-rust`.
