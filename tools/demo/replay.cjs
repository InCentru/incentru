// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Turns the tool calls in session.json into the JSON-RPC lines an MCP client sends to
// `incentru mcp` on standard input: initialize, then one tools/call per recorded call, with ids
// 2, 3, … in order.
const fs = require("fs");

const session = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const out = [
  { jsonrpc: "2.0", id: 1, method: "initialize",
    params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "your AI tool", version: "1" } } },
  { jsonrpc: "2.0", method: "notifications/initialized" },
];
let id = 2;
for (const step of session.steps) {
  if (step.call) out.push({ jsonrpc: "2.0", id: id++, method: "tools/call", params: step.call });
}
process.stdout.write(out.map((m) => JSON.stringify(m)).join("\n") + "\n");
