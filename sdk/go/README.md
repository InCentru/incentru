# incentru Go SDK

Write incentru connectors in Go (or TinyGo), compiled to WebAssembly and run in incentru's
sandbox. The package is `github.com/InCentru/incentru/sdk/go`, standard library only.

```go
package main

import incentru "github.com/InCentru/incentru/sdk/go"

func init() {
	incentru.Action("get_ticket", func(c *incentru.Call) (any, error) {
		resp, err := incentru.Get("tickets/"+c.String("id"), nil)
		if err != nil {
			return nil, err
		}
		var t map[string]any
		if err := resp.JSON(&t); err != nil {
			return nil, err
		}
		return t, nil
	})
	incentru.Test(func(*incentru.Call) (any, error) { return map[string]any{"ok": true}, nil })
}

func main() {}
```

- `Action`, `Test`, `Discover`, `Classify`, `Search` and `Poll` register handlers; the SDK answers
  incentru's `describe` from them.
- `Send` and `Get` make HTTP requests to the connection's API through the host. `Secret("api_key")`
  is a placeholder the host fills in, so the module never sees the key.
- `Errorf(incentru.CodeNotFound, ...)` answers with an error code; `Log` writes a short line to the
  local log.

Depend on it from your module's directory. A release vX.Y.Z of incentru tags the SDK as
`sdk/go/vX.Y.Z`:

```sh
go get github.com/InCentru/incentru/sdk/go@vX.Y.Z
```

Build:

```sh
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -trimpath -ldflags=-s -o connector.wasm .
tinygo build -target=wasip1 -buildmode=c-shared -no-debug -o connector.wasm .
```

See [WebAssembly connectors](../../docs/wasm-connectors.md) and the sample in
[`examples/wasm/go-helpdesk`](../../examples/wasm/go-helpdesk). The
[connector template](https://github.com/InCentru/connector-template) is a repository to start a connector from.
