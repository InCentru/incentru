#!/bin/sh
# Apache-2.0
# Plays the part of an AI tool: asks the local incentru MCP server who in Example Org has no manager,
# and prints the answer exactly as the model receives it (masked), one person per line.
# Needs a running `incentru demo` and jq.
{
  printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"example-client","version":"1"}}}'
  printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}'
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_demo-directory__search","arguments":{"input":{"filter":"(&(objectClass=inetOrgPerson)(!(manager=*)))"}}}}'
} | incentru mcp | jq -c 'select(.id==2) | .result.content[0].text | fromjson | .entries[] | {dn, name: .attributes.cn, mail: .attributes.mail}'
