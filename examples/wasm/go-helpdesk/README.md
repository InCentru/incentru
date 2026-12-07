# Example Helpdesk connector in Go

An incentru connector for the sample helpdesk API that `incentru demo` starts, written in Go with
the [Go SDK](../../../sdk/go) and run as WebAssembly in incentru's sandbox.

- `list_tickets`, `get_ticket` (read) and `create_ticket` (a change, so it waits for approval when
  approvals are on) and a connection test.
- `connector.json` signs every request in with the connection's API key (`auth`), so the module's
  code never holds the key.

Build it with Go 1.24 or later:

```sh
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -trimpath -ldflags=-s -o connector.wasm .
```

or with TinyGo 0.45 or later, for a smaller module:

```sh
tinygo build -target=wasip1 -buildmode=c-shared -no-debug -o connector.wasm .
```

Check it, with the fixtures in `tests/`, and install it:

```sh
incentru connector check .
incentru integrations install --dev .
incentru demo
```

`incentru demo` then adds the connection `demo-helpdesk-go`. See
[WebAssembly connectors](../../../docs/wasm-connectors.md).
