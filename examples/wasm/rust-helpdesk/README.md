# Example Helpdesk connector in Rust

An incentru connector for the sample helpdesk API that `incentru demo` starts, written in Rust with
the [Rust crate](../../../sdk/rust) and run as WebAssembly in incentru's sandbox.

- `search_articles` and `get_article` (read), `close_ticket` (a change, so it waits for approval
  when approvals are on) and a connection test.
- The code puts the API key in each request itself, as the placeholder `secret("api_key")`. The
  host fills it in as the request leaves, and scrubs it from the answer, so the code never holds
  the key.

Build it with Rust 1.78 or later:

```sh
rustup target add wasm32-wasip1
cargo build --release --target wasm32-wasip1
cp target/wasm32-wasip1/release/example_helpdesk_rust.wasm connector.wasm
```

Check it, with the fixtures in `tests/`, and install it:

```sh
incentru connector check .
incentru integrations install --dev .
incentru demo
```

`incentru demo` then adds the connection `demo-helpdesk-rust`. See
[WebAssembly connectors](../../../docs/wasm-connectors.md).
