# incentru Rust crate

Write incentru connectors in Rust, compiled to WebAssembly (`wasm32-wasip1`) and run in incentru's
sandbox. The crate depends on `serde` and `serde_json` only.

```rust
use incentru::{connector, Call, Request, Result};
use serde_json::Value;

connector! {
    actions: { "get_ticket" => get_ticket },
    test: test,
}

fn get_ticket(c: &Call) -> Result<Value> {
    incentru::send(&Request::get(&format!("tickets/{}", c.string("id"))))?.json()
}

fn test(_: &Call) -> Result<Value> {
    Ok(serde_json::json!({ "ok": true }))
}
```

- `connector!` names the handlers and exports the module's entry points; after `actions`, `test`,
  `discover`, `classify`, `search` and `poll` are optional, in that order.
- `send` and `get` make HTTP requests to the connection's API through the host.
  `secret("api_key")` is a placeholder the host fills in, so the module never sees the key.
- `Error::new(code::NOT_FOUND, ...)` answers with an error code; `log` writes a short line to the
  local log.

Depend on it from Git, at an incentru release:

```toml
[dependencies]
incentru = { git = "https://github.com/InCentru/incentru", tag = "vX.Y.Z" }
serde_json = "1"
```

Build the connector crate as a `cdylib`:

```sh
rustup target add wasm32-wasip1
cargo build --release --target wasm32-wasip1
```

See [WebAssembly connectors](../../docs/wasm-connectors.md) and the sample in
[`examples/wasm/rust-helpdesk`](../../examples/wasm/rust-helpdesk). The
[connector template](https://github.com/InCentru/connector-template) is a repository to start a connector from.
