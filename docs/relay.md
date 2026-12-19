# Run your own relay

A relay lets apps reach an incentru server from other networks. The app and the server both connect out to the relay, and the relay joins the two connections. It passes on encrypted traffic it can't read. To use a relay from a server, see [Reach a server from anywhere](servers.md#reach-a-server-from-anywhere).

InCentru Cloud runs a relay. You can run your own instead, with the same `incentru` program.

```sh
incentru relay --listen :8090 --public-url https://relay.example.org
```

Options:

- `--listen ADDRESS`: the address and port to listen on. The default is `:8090`.
- `--public-url URL`: the https address servers and apps use to reach the relay. It is needed on first start, and for `relay key`.
- `--state-dir DIR`: where the relay keeps its key. The default is a `relay` folder in incentru's state folder.
- `--authority URL` and `--authority-secret-file FILE`: ask your own service which servers may use the relay. See [below](#let-a-service-decide-which-servers-may-use-the-relay).

The relay serves plain HTTP. Put a proxy that serves HTTPS in front of it. With Caddy, WebSockets pass through with no extra settings:

```
relay.example.org {
  reverse_proxy /relay/v1/* 127.0.0.1:8090
}
```

`GET /relay/v1/health` answers 200, for health checks.

The relay keeps in memory who is connected, so run one instance.

## Relay keys

Without `--authority`, the relay has one relay key. It is made on first start, which needs `--public-url`, and kept in `keys.json` in the state folder. Print it with:

```sh
incentru relay key --public-url https://relay.example.org
```

It prints the key and the command to run on each server. `incentru relay key --new` replaces the key. Servers that hold the old key are dropped within ten minutes.

A relay key starts with `inr_`. After that comes the unpadded base64url of this JSON, followed by the first 4 bytes of the JSON's SHA-256:

```json
{"url":"https://relay.example.org","token":"<secret>"}
```

The 4 bytes are a checksum, so a key that was cut short or mistyped is told apart from one the relay refused. The URL must be https. A loopback address may use http, for testing. The key is a secret: whoever has it can connect a server to the relay.

## Let a service decide which servers may use the relay

With `--authority URL --authority-secret-file FILE`, the relay asks your service before it lets a server in. InCentru Cloud answers this way. The relay sends a POST to the URL with the header `Authorization: Bearer <contents of FILE, trimmed>` and this body:

```json
{"token":"<token from the relay key>","server":"<server key fingerprint, 52 base32 characters>","name":"<server name>"}
```

Answer in one of these ways:

- `200 {"allowed":true,"recheck":600}` lets the server in. `recheck` is in seconds, kept between 60 and 3600. The relay asks again after that long, and disconnects the server if the answer is then no.
- `200 {"allowed":false,"message":"<words for whoever looks after the server>"}` refuses. The server shows the message and tries again after ten minutes.
- Any other answer, a different status or a network error, counts as "can't decide". The server is told "The relay can't check keys right now" and keeps trying with growing pauses. A server that is already connected stays connected.

## The protocol

Everything runs over WebSocket, under `/relay/v1/`. Handshakes are JSON messages, and joined streams are binary messages. Byte fields in JSON are standard base64.

1. `serve`: the server's control connection. The relay sends `{"v":1,"challenge":...}`, 32 random bytes. The server answers with its pairing certificate (`cert`, DER), a `sig`, the `token`, its `name` and `apps`, the key fingerprints of its paired apps. The signature is ECDSA P-256 over the SHA-256 of `"incentru relay v1 serve\0"`, the challenge, the relay's host in lower case and `"\0"`. The relay checks the signature, asks the authority if there is one, and answers `{"ok":true}` or `{"error":"...","refused":true}`. After that, the relay sends `{"open":"<id>"}` when an app wants in, and the server sends `{"apps":[...]}` when its paired apps change. Both sides ping every 30 seconds.
2. `connect`: an app. The relay sends a challenge. The app answers with `server` (the server's fingerprint), its certificate `cert` and a `sig` over the SHA-256 of `"incentru relay v1 connect\0"`, the challenge, the relay's host, `"\0"` and the server's fingerprint. The relay checks the signature, that the server is connected and that the app is in the server's list. Then it sends `{"open":id}` to the server. Errors are `{"error":"offline"}`, `{"error":"refused"}` and `{"error":"busy"}`.
3. `accept`: for each `open`, the server opens one and sends `{"id":"..."}`. The relay answers `{"ok":true}` to both sides and from then on copies binary messages both ways. If the server doesn't accept within 15 seconds, the app gets `offline`. A joined connection with no traffic for 10 minutes is closed.

A server can have 64 joined connections at a time, and an app 16.

The TLS 1.3 session between the app and the server runs inside the joined stream. The relay never has either key.

## What the relay sees

The relay sees the server's key fingerprint and name, the key fingerprints of the apps paired with it, IP addresses, when connections happen and how much traffic passes. It can't see requests, answers, values from systems or credentials. A relay that misbehaves can at worst refuse or drop connections. See [A relay](security-model.md#a-relay) in the security model.
