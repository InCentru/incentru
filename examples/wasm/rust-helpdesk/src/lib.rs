// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//! An incentru connector for Example Org's helpdesk API, written in Rust and run as WebAssembly.
//! It puts the connection's API key in each request itself, as a placeholder the host fills in,
//! so its code never holds the key.

use incentru::{code, connector, secret, Call, Error, Request, Result};
use serde_json::{json, Value};

connector! {
    actions: {
        "search_articles" => search_articles,
        "get_article" => get_article,
        "close_ticket" => close_ticket,
    },
    test: test,
}

/// Sends req with the API key and decodes the answer.
fn api(req: Request) -> Result<Value> {
    let resp = incentru::send(&req.header("X-API-Key", secret("api_key")))?;
    if resp.ok() {
        return resp.json();
    }
    let message = resp.json::<Value>().ok().and_then(|v| v["error"].as_str().map(String::from)).unwrap_or_default();
    let c = match resp.status {
        400 => code::INVALID_INPUT,
        401 | 403 => code::PERMISSION_DENIED,
        404 => code::NOT_FOUND,
        500.. => code::TRANSIENT,
        _ => code::PERMANENT,
    };
    Err(Error::new(c, format!("HTTP {}: {}", resp.status, message)))
}

/// The input's number `key`, given as a number or a string of digits.
fn number(c: &Call, key: &str) -> Result<u64> {
    match &c.input.get(key) {
        Some(Value::Number(n)) => n.as_u64(),
        Some(Value::String(s)) => s.parse().ok(),
        _ => None,
    }
    .ok_or_else(|| Error::new(code::INVALID_INPUT, format!("{key} is a number")))
}

fn search_articles(c: &Call) -> Result<Value> {
    let words = c.string("search");
    if words.is_empty() {
        return Err(Error::new(code::INVALID_INPUT, "give the words to search for"));
    }
    let found = api(Request::get("articles").query("search", words))?;
    let articles = found["articles"].as_array().cloned().unwrap_or_default();
    incentru::log("found articles", articles.len() as i64);
    Ok(json!({ "count": articles.len(), "articles": articles }))
}

fn get_article(c: &Call) -> Result<Value> {
    api(Request::get(&format!("articles/{}", number(c, "article_id")?)))
}

fn close_ticket(c: &Call) -> Result<Value> {
    let id = number(c, "id")?;
    let mut change = json!({ "status": "closed" });
    let note = c.string("note");
    if !note.is_empty() {
        change["note"] = Value::from(note);
    }
    api(Request::new("PATCH", &format!("tickets/{id}")).json(change))
}

fn test(_: &Call) -> Result<Value> {
    let index = api(Request::get(""))?;
    Ok(json!({ "ok": true, "name": index["name"] }))
}
