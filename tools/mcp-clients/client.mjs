// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { Client, StreamableHTTPClientTransport, UnauthorizedError } from "@modelcontextprotocol/client";
import assert from "node:assert/strict";

const endpoint = new URL(process.env.MCP_URL);
const redirectUrl = "http://127.0.0.1:8089/callback";
let redirect, information, tokens, verifier, discovery;
const authProvider = {
  redirectUrl,
  clientMetadata: {
    client_name: "Example Desktop",
    redirect_uris: [redirectUrl],
    grant_types: ["authorization_code", "refresh_token"],
    response_types: ["code"],
    token_endpoint_auth_method: "none",
    scope: "incentru",
  },
  state: () => "example-state",
  clientInformation: () => information,
  saveClientInformation: value => { information = value; },
  tokens: () => tokens,
  saveTokens: value => { tokens = value; },
  redirectToAuthorization: value => { redirect = value; },
  saveCodeVerifier: value => { verifier = value; },
  codeVerifier: () => verifier,
  saveDiscoveryState: value => { discovery = value; },
  discoveryState: () => discovery,
};
const client = new Client({ name: "example-desktop", version: "1.0" }, { versionNegotiation: { mode: { pin: "2026-07-28" } } });
const transport = new StreamableHTTPClientTransport(endpoint, { authProvider });
try {
  await client.connect(transport);
  assert.fail("expected sign-in");
} catch (e) {
  if (!(e instanceof UnauthorizedError)) throw e;
}
const page = await fetch(redirect);
assert.equal(page.status, 200);
const request = (await page.text()).match(/name="request" value="([^"]+)"/)[1];
const res = await fetch(endpoint.origin + "/authorize", {
  method: "POST",
  headers: { Origin: endpoint.origin, Cookie: page.headers.get("set-cookie").split(";")[0] },
  body: new URLSearchParams({ request, code: process.env.APP_CODE }),
  redirect: "manual",
});
assert.equal(res.status, 303);
const callback = new URL(res.headers.get("location"));
assert.equal(callback.searchParams.get("state"), "example-state");
await transport.finishAuth(callback.searchParams);
await client.connect(new StreamableHTTPClientTransport(endpoint, { authProvider }));
try {
  const { tools } = await client.listTools();
  assert(tools.some(t => t.name === "connections"));
  const result = await client.callTool({ name: "connections", arguments: {} });
  assert(!result.isError && result.content.length);
} finally {
  await client.close();
}
