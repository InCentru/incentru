// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//! Write incentru connectors in Rust, compiled to WebAssembly.
//!
//! A connector is a `cdylib` crate that names its handlers with [`connector!`]:
//!
//! ```ignore
//! incentru::connector! {
//!     actions: {
//!         "search_articles" => search_articles,
//!     },
//!     test: test,
//! }
//! ```
//!
//! Build it for `wasm32-wasip1`. incentru runs the module in a sandbox. Its only way out is the
//! host: [`send`] makes an HTTP request to the connection's API, which the host checks, signs
//! and sends, and [`secret`] names a secret the host fills in, so the module never sees one.

use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use std::collections::BTreeMap;
use std::sync::Mutex;

/// The host API version this crate is built for. Name it in connector.json as `"host"`.
pub const HOST_VERSION: u32 = 1;

/// Error codes a handler may answer with. incentru maps them to its own error codes.
pub mod code {
    pub const INVALID_INPUT: &str = "invalid_input";
    pub const NOT_FOUND: &str = "not_found";
    pub const PERMISSION_DENIED: &str = "permission_denied";
    pub const CONFLICT: &str = "conflict";
    pub const RATE_LIMITED: &str = "rate_limited";
    pub const UNREACHABLE: &str = "unreachable";
    pub const TIMEOUT: &str = "timeout";
    pub const TRANSIENT: &str = "transient";
    pub const PERMANENT: &str = "permanent";
}

/// A failure a handler answers with.
#[derive(Debug, Clone, Serialize)]
pub struct Error {
    pub code: String,
    pub message: String,
    /// How many seconds to wait before trying again, for `rate_limited`.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub retry_after_s: Option<f64>,
}

impl Error {
    /// An error with `code` (see [`code`]) and a message.
    pub fn new(code: &str, message: impl Into<String>) -> Self {
        Error { code: code.to_string(), message: message.into(), retry_after_s: None }
    }
}

impl std::fmt::Display for Error {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}: {}", self.code, self.message)
    }
}

impl std::error::Error for Error {}

/// A handler's result.
pub type Result<T> = std::result::Result<T, Error>;

/// One call of a handler.
#[derive(Debug, Clone, Default)]
pub struct Call {
    /// The action's key, for an action.
    pub action: String,
    /// The action's input.
    pub input: Map<String, Value>,
    /// The connection's fields that are not secret.
    pub connection: Map<String, Value>,
    /// The same for every try of the same action.
    pub idempotency_key: String,
    /// When incentru made the call, RFC 3339.
    pub now: String,
}

impl Call {
    /// The input value `key` as a string, trimmed, or "" when it is not a string.
    pub fn string(&self, key: &str) -> String {
        self.input.get(key).and_then(Value::as_str).unwrap_or("").trim().to_string()
    }

    /// The connection field `key` as a string, or "" when it is not a string.
    pub fn config(&self, key: &str) -> String {
        self.connection.get(key).and_then(Value::as_str).unwrap_or("").to_string()
    }

    /// The input decoded into `T`.
    pub fn decode<T: DeserializeOwned>(&self) -> Result<T> {
        serde_json::from_value(Value::Object(self.input.clone()))
            .map_err(|e| Error::new(code::INVALID_INPUT, format!("the input does not fit: {e}")))
    }
}

/// A search.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Query {
    pub entity: String,
    pub text: String,
    pub limit: i64,
}

/// A request for the events after `cursor`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct PollQuery {
    pub trigger: String,
    pub config: Map<String, Value>,
    pub cursor: String,
    pub max_events: i64,
}

/// A handler of an action or an operation; its output must be a JSON object.
pub type Handler = fn(&Call) -> Result<Value>;
pub type SearchHandler = fn(&Call, &Query) -> Result<Value>;
pub type PollHandler = fn(&Call, &PollQuery) -> Result<Value>;

/// The handlers a connector has. [`connector!`] builds it.
pub struct Handlers {
    pub actions: &'static [(&'static str, Handler)],
    pub test: Option<Handler>,
    pub discover: Option<Handler>,
    pub classify: Option<Handler>,
    pub search: Option<SearchHandler>,
    pub poll: Option<PollHandler>,
}

/// The current call's `secret_tag`. A placeholder must carry it to be filled in, so placeholder
/// text in the input or in a response is never taken for one.
static SECRET_TAG: Mutex<String> = Mutex::new(String::new());

/// A placeholder the host replaces with the connection's secret `field` when it sends a request.
/// Use it in a header value, a query value or the body; the module never sees the value. Call it
/// while handling a call: a placeholder holds that call's tag and works only in it.
pub fn secret(field: &str) -> String {
    let tag = SECRET_TAG.lock().map(|t| t.clone()).unwrap_or_default();
    format!("{{{{secret.{field}@{tag}}}}}")
}

/// Marks a placeholder from [`secret`] to be filled in base64-encoded.
pub fn base64(placeholder: &str) -> String {
    match placeholder.rfind('@') {
        Some(i) => format!("{}|base64{}", &placeholder[..i], &placeholder[i..]),
        None => format!("{}|base64}}}}", placeholder.trim_end_matches("}}")),
    }
}

/// Records a short line in the local log: at most 200 printable bytes, with no values in it.
pub fn log(msg: &str, count: i64) {
    abi::log(1, msg, count);
}

/// A request body.
#[derive(Debug, Clone)]
pub enum Body {
    Text(String),
    Bytes(Vec<u8>),
    Json(Value),
    Form(Vec<(String, String)>),
}

/// An HTTP request to the connection's API.
#[derive(Debug, Clone, Default)]
pub struct Request {
    pub method: String,
    /// Relative to the connection's base URL; it may carry a query.
    pub path: String,
    pub query: Vec<(String, String)>,
    pub headers: Vec<(String, String)>,
    pub body: Option<Body>,
    pub content_type: Option<String>,
    /// Send the request without the connection's sign-in.
    pub no_auth: bool,
}

impl Request {
    pub fn new(method: &str, path: &str) -> Self {
        Request { method: method.to_string(), path: path.to_string(), ..Default::default() }
    }
    pub fn get(path: &str) -> Self {
        Request::new("GET", path)
    }
    pub fn query(mut self, key: &str, value: impl Into<String>) -> Self {
        self.query.push((key.to_string(), value.into()));
        self
    }
    pub fn header(mut self, name: &str, value: impl Into<String>) -> Self {
        self.headers.push((name.to_string(), value.into()));
        self
    }
    pub fn json(mut self, value: Value) -> Self {
        self.body = Some(Body::Json(value));
        self
    }
    pub fn text(mut self, body: impl Into<String>) -> Self {
        self.body = Some(Body::Text(body.into()));
        self
    }
    pub fn form(mut self, fields: Vec<(String, String)>) -> Self {
        self.body = Some(Body::Form(fields));
        self
    }
    pub fn no_auth(mut self) -> Self {
        self.no_auth = true;
        self
    }
}

/// The API's answer. A status that is not 2xx is an answer too, not an error.
#[derive(Debug, Clone, Default)]
pub struct Response {
    pub status: u16,
    /// Lower-case names, repeated values joined by ", ".
    pub headers: BTreeMap<String, String>,
    pub body: Vec<u8>,
}

impl Response {
    /// Whether the status is 2xx.
    pub fn ok(&self) -> bool {
        (200..300).contains(&self.status)
    }
    /// The body decoded from JSON.
    pub fn json<T: DeserializeOwned>(&self) -> Result<T> {
        serde_json::from_slice(&self.body)
            .map_err(|e| Error::new(code::PERMANENT, format!("the answer is not the JSON expected: {e}")))
    }
    /// The body as text.
    pub fn text(&self) -> String {
        String::from_utf8_lossy(&self.body).into_owned()
    }
}

/// Sends a GET request.
pub fn get(path: &str) -> Result<Response> {
    send(&Request::get(path))
}

#[derive(Deserialize)]
struct WireError {
    code: String,
    message: String,
}

#[derive(Deserialize)]
struct WireResponse {
    #[serde(default)]
    status: u16,
    #[serde(default)]
    headers: BTreeMap<String, String>,
    body: Option<String>,
    body_base64: Option<String>,
    error: Option<WireError>,
}

/// Sends a request through the host and waits for the answer.
pub fn send(req: &Request) -> Result<Response> {
    let mut w = Map::new();
    let method = if req.method.is_empty() { "GET" } else { &req.method };
    w.insert("method".into(), Value::from(method));
    w.insert("path".into(), Value::from(req.path.clone()));
    if !req.query.is_empty() {
        let mut q: Map<String, Value> = Map::new();
        for (k, v) in &req.query {
            let entry = q.entry(k.clone()).or_insert_with(|| Value::Array(vec![]));
            if let Value::Array(list) = entry {
                list.push(Value::from(v.clone()));
            }
        }
        w.insert("query".into(), Value::Object(q));
    }
    if !req.headers.is_empty() {
        let h: Map<String, Value> = req.headers.iter().map(|(k, v)| (k.clone(), Value::from(v.clone()))).collect();
        w.insert("headers".into(), Value::Object(h));
    }
    match &req.body {
        Some(Body::Text(s)) => {
            w.insert("body".into(), Value::from(s.clone()));
        }
        Some(Body::Bytes(b)) => {
            w.insert("body_base64".into(), Value::from(b64::encode(b)));
        }
        Some(Body::Json(v)) => {
            w.insert("json".into(), v.clone());
        }
        Some(Body::Form(f)) => {
            let m: Map<String, Value> = f.iter().map(|(k, v)| (k.clone(), Value::from(v.clone()))).collect();
            w.insert("form".into(), Value::Object(m));
        }
        None => {}
    }
    if let Some(ct) = &req.content_type {
        w.insert("content_type".into(), Value::from(ct.clone()));
    }
    if req.no_auth {
        w.insert("auth".into(), Value::Bool(false));
    }
    let raw = serde_json::to_vec(&Value::Object(w))
        .map_err(|e| Error::new(code::PERMANENT, format!("the request does not encode: {e}")))?;
    let answer = abi::round_trip(&raw);
    let resp: WireResponse = serde_json::from_slice(&answer)
        .map_err(|e| Error::new(code::PERMANENT, format!("the host's answer does not decode: {e}")))?;
    if let Some(e) = resp.error {
        let c = match e.code.as_str() {
            "unreachable" => code::UNREACHABLE,
            "timeout" => code::TIMEOUT,
            _ => code::PERMANENT,
        };
        return Err(Error::new(c, e.message));
    }
    let body = match (resp.body, resp.body_base64) {
        (Some(s), _) => s.into_bytes(),
        (None, Some(b)) => b64::decode(&b).ok_or_else(|| Error::new(code::PERMANENT, "the host's answer does not decode"))?,
        _ => Vec::new(),
    };
    Ok(Response { status: resp.status, headers: resp.headers, body })
}

// --- the call -----------------------------------------------------------------------------------

#[derive(Deserialize, Default)]
#[serde(default)]
struct Envelope {
    host: u32,
    op: String,
    action: String,
    input: Option<Map<String, Value>>,
    connection: Option<Map<String, Value>>,
    query: Query,
    poll: PollQuery,
    idempotency_key: String,
    now: String,
    secret_tag: String,
}

fn failed(e: Error) -> Vec<u8> {
    serde_json::to_vec(&serde_json::json!({ "error": e })).unwrap_or_default()
}

/// Answers one envelope. [`connector!`] calls it.
pub fn handle(raw: &[u8], h: &Handlers) -> Vec<u8> {
    let env: Envelope = match serde_json::from_slice(raw) {
        Ok(e) => e,
        Err(e) => return failed(Error::new(code::PERMANENT, format!("the call does not decode: {e}"))),
    };
    if env.host != 0 && env.host != HOST_VERSION {
        return failed(Error::new(
            code::PERMANENT,
            format!("the call is for host API {}, and the module is built for {HOST_VERSION}", env.host),
        ));
    }
    if let Ok(mut tag) = SECRET_TAG.lock() {
        *tag = env.secret_tag.clone();
    }
    let call = Call {
        action: env.action.clone(),
        input: env.input.unwrap_or_default(),
        connection: env.connection.unwrap_or_default(),
        idempotency_key: env.idempotency_key,
        now: env.now,
    };
    let missing = || Error::new(code::PERMANENT, format!("the connector does not support {}", env.op));
    let out = match env.op.as_str() {
        "describe" => {
            let mut keys: Vec<&str> = h.actions.iter().map(|(k, _)| *k).collect();
            keys.sort();
            let mut caps = vec![];
            for (name, has) in [
                ("test", h.test.is_some()),
                ("discover", h.discover.is_some()),
                ("classify", h.classify.is_some()),
                ("search", h.search.is_some()),
                ("poll", h.poll.is_some()),
            ] {
                if has {
                    caps.push(name);
                }
            }
            Ok(serde_json::json!({ "actions": keys, "capabilities": caps }))
        }
        "invoke" => match h.actions.iter().find(|(k, _)| *k == env.action) {
            Some((_, f)) => f(&call),
            None => Err(Error::new(code::INVALID_INPUT, format!("unknown action {:?}", env.action))),
        },
        "test" => h.test.ok_or_else(missing).and_then(|f| f(&call)),
        "discover" => h.discover.ok_or_else(missing).and_then(|f| f(&call)),
        "classify" => h.classify.ok_or_else(missing).and_then(|f| f(&call)),
        "search" => h.search.ok_or_else(missing).and_then(|f| f(&call, &env.query)),
        "poll" => h.poll.ok_or_else(missing).and_then(|f| f(&call, &env.poll)),
        other => Err(Error::new(code::PERMANENT, format!("unknown operation {other:?}"))),
    };
    match out {
        Ok(v @ Value::Object(_)) => serde_json::to_vec(&serde_json::json!({ "output": v })).unwrap_or_default(),
        Ok(_) => failed(Error::new(code::PERMANENT, "the output is not a JSON object")),
        Err(e) => failed(e),
    }
}

/// The last answer, kept until the host has read it.
static LAST: Mutex<Vec<u8>> = Mutex::new(Vec::new());

/// Allocates the buffer the host writes a call into. [`connector!`] exports it.
#[doc(hidden)]
pub fn __alloc(size: u32) -> u32 {
    if size == 0 {
        return 0;
    }
    let buf = vec![0u8; size as usize].into_boxed_slice();
    Box::into_raw(buf) as *mut u8 as usize as u32
}

/// Handles the call the host wrote at ptr and returns where the answer is. [`connector!`]
/// exports it.
#[doc(hidden)]
pub fn __call(ptr: u32, len: u32, h: &Handlers) -> u64 {
    let input = if ptr == 0 || len == 0 {
        Vec::new()
    } else {
        // The buffer __alloc made for this call, of exactly len bytes.
        unsafe { Box::from_raw(std::ptr::slice_from_raw_parts_mut(ptr as usize as *mut u8, len as usize)) }.into_vec()
    };
    let out = handle(&input, h);
    let mut last = LAST.lock().unwrap_or_else(|e| e.into_inner());
    *last = out;
    ((last.as_ptr() as usize as u64) << 32) | last.len() as u64
}

/// Names a connector's handlers and exports the module's entry points.
///
/// ```ignore
/// incentru::connector! {
///     actions: { "get_article" => get_article, "close_ticket" => close_ticket },
///     test: test,
///     search: search,
/// }
/// ```
///
/// After `actions`, each of `test`, `discover`, `classify`, `search` and `poll` is optional, in
/// that order.
#[macro_export]
macro_rules! connector {
    (
        actions: { $($key:literal => $f:path),* $(,)? }
        $(, test: $test:path)?
        $(, discover: $discover:path)?
        $(, classify: $classify:path)?
        $(, search: $search:path)?
        $(, poll: $poll:path)?
        $(,)?
    ) => {
        static __INCENTRU_HANDLERS: $crate::Handlers = $crate::Handlers {
            actions: &[$(($key, $f as $crate::Handler)),*],
            test: $crate::__opt!($crate::Handler; $($test)?),
            discover: $crate::__opt!($crate::Handler; $($discover)?),
            classify: $crate::__opt!($crate::Handler; $($classify)?),
            search: $crate::__opt!($crate::SearchHandler; $($search)?),
            poll: $crate::__opt!($crate::PollHandler; $($poll)?),
        };

        #[no_mangle]
        pub extern "C" fn incentru_alloc(size: u32) -> u32 {
            $crate::__alloc(size)
        }

        #[no_mangle]
        pub extern "C" fn incentru_call(ptr: u32, len: u32) -> u64 {
            $crate::__call(ptr, len, &__INCENTRU_HANDLERS)
        }
    };
}

#[doc(hidden)]
#[macro_export]
macro_rules! __opt {
    ($t:ty;) => {
        None
    };
    ($t:ty; $f:path) => {
        Some($f as $t)
    };
}

#[cfg(target_arch = "wasm32")]
mod abi {
    #[link(wasm_import_module = "incentru_host_1")]
    extern "C" {
        fn request(ptr: *const u8, len: u32) -> u32;
        fn result(ptr: *mut u8, len: u32) -> u32;
        #[link_name = "log"]
        fn host_log(level: u32, ptr: *const u8, len: u32, count: i64);
    }

    pub fn round_trip(req: &[u8]) -> Vec<u8> {
        let n = unsafe { request(req.as_ptr(), req.len() as u32) };
        let mut out = vec![0u8; n as usize];
        if n > 0 {
            let got = unsafe { result(out.as_mut_ptr(), n) };
            out.truncate(got as usize);
        }
        out
    }

    pub fn log(level: u32, msg: &str, count: i64) {
        if !msg.is_empty() {
            unsafe { host_log(level, msg.as_ptr(), msg.len() as u32, count) }
        }
    }
}

#[cfg(not(target_arch = "wasm32"))]
mod abi {
    // Outside WebAssembly there is no host: requests fail, and log lines are dropped.
    pub fn round_trip(_: &[u8]) -> Vec<u8> {
        br#"{"error":{"code":"unreachable","message":"there is no incentru host outside WebAssembly"}}"#.to_vec()
    }

    pub fn log(_: u32, _: &str, _: i64) {}
}

/// Standard base64, for binary bodies.
mod b64 {
    const ALPHABET: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

    pub fn encode(data: &[u8]) -> String {
        let mut out = String::with_capacity(data.len().div_ceil(3) * 4);
        for chunk in data.chunks(3) {
            let b = [chunk[0], *chunk.get(1).unwrap_or(&0), *chunk.get(2).unwrap_or(&0)];
            let n = (b[0] as u32) << 16 | (b[1] as u32) << 8 | b[2] as u32;
            for i in 0..4 {
                if i <= chunk.len() {
                    out.push(ALPHABET[(n >> (18 - 6 * i) & 63) as usize] as char);
                } else {
                    out.push('=');
                }
            }
        }
        out
    }

    pub fn decode(text: &str) -> Option<Vec<u8>> {
        let mut out = Vec::with_capacity(text.len() / 4 * 3);
        let mut acc = 0u32;
        let mut bits = 0;
        for c in text.bytes().filter(|c| *c != b'=') {
            let v = ALPHABET.iter().position(|a| *a == c)? as u32;
            acc = acc << 6 | v;
            bits += 6;
            if bits >= 8 {
                bits -= 8;
                out.push((acc >> bits) as u8);
                acc &= (1 << bits) - 1;
            }
        }
        Some(out)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn echo(c: &Call) -> Result<Value> {
        Ok(json!({ "text": c.string("text"), "region": c.config("region") }))
    }
    fn fail(_: &Call) -> Result<Value> {
        Err(Error::new(code::NOT_FOUND, "no such ticket"))
    }
    fn list(_: &Call) -> Result<Value> {
        Ok(json!([1]))
    }
    fn test_op(_: &Call) -> Result<Value> {
        Ok(json!({ "ok": true }))
    }

    static H: Handlers = Handlers {
        actions: &[("echo", echo as Handler), ("fail", fail as Handler), ("list", list as Handler)],
        test: Some(test_op as Handler),
        discover: None,
        classify: None,
        search: None,
        poll: None,
    };

    fn answer(env: &str) -> Value {
        serde_json::from_slice(&handle(env.as_bytes(), &H)).unwrap()
    }

    #[test]
    fn handles_calls() {
        assert_eq!(
            answer(r#"{"host":1,"op":"describe"}"#)["output"],
            json!({"actions": ["echo", "fail", "list"], "capabilities": ["test"]})
        );
        let out = answer(r#"{"op":"invoke","action":"echo","input":{"text":" hi "},"connection":{"region":"eu"}}"#);
        assert_eq!(out["output"], json!({"text": "hi", "region": "eu"}));
        for (env, want) in [
            (r#"{"op":"invoke","action":"fail"}"#, code::NOT_FOUND),
            (r#"{"op":"invoke","action":"list"}"#, code::PERMANENT),
            (r#"{"op":"invoke","action":"nope"}"#, code::INVALID_INPUT),
            (r#"{"op":"search"}"#, code::PERMANENT),
            (r#"{"host":2,"op":"test"}"#, code::PERMANENT),
        ] {
            assert_eq!(answer(env)["error"]["code"], want, "{env}");
        }
    }

    #[test]
    fn placeholders_and_base64() {
        assert_eq!(secret("api_key"), "{{secret.api_key@}}");
        assert_eq!(base64(&secret("k")), "{{secret.k|base64@}}");
        assert_eq!(base64("{{secret.k@0a}}"), "{{secret.k|base64@0a}}");
        for s in ["", "f", "fo", "foo", "foob", "fooba", "foobar"] {
            assert_eq!(b64::decode(&b64::encode(s.as_bytes())).unwrap(), s.as_bytes());
        }
        assert_eq!(b64::encode(b"foobar"), "Zm9vYmFy");
        assert_eq!(b64::encode(b"fo"), "Zm8=");
    }
}
