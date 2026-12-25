// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import type { Answers } from "../src/lib/cache";

/** example is a computer with two systems, one of which wants a new sign-in, and one waiting change. */
export const example = (): Required<Answers> => ({
  overview: {
    connections: 2, masking_chosen: true, approve_changes: true, approvals_pending: 1, ai_used: true,
    ai_tool: "Example AI", first_run_closed: true, paused: false,
  },
  connections: [
    { name: "Staff", connector: "ldap", logo: "/api/connectors/ldap/logo.svg" },
    { name: "Helpdesk", connector: "desk" },
  ],
  health: {
    areas: [
      { id: "ai", items: [{ id: "ai-none", problem: true, text: "Your AI tool is not connected.", fix: { label: "Connect it", link: "#ai-tools" } }] },
      { id: "systems", items: [{ id: "system-signin", subject: "Helpdesk", problem: true, text: "Helpdesk no longer accepts the sign-in.", fix: { label: "Sign in again", link: "#connections/Helpdesk" } }] },
    ],
  },
  index: { systems: [{ system: "Staff", state: "idle", people: 214, things: 0 }, { system: "Helpdesk", state: "idle", people: 0, things: 9 }] },
  activity: { today: { tools: [{ tool: "Example AI", requests: 5, changes: 1 }, { tool: "incentru", requests: 3, changes: 0 }] } },
  connectors: [{ key: "ldap", name: "LDAP", tasks: [{ key: "unlock", title: "Unlock an account", request: "In {system}, unlock Jonas Berg." }] }],
  tasks: [
    { id: "recipe:someone_leaving", title: "Someone is leaving", family: "people", systems: ["Staff", "Helpdesk"], changes: true, report: false, steps: 3 },
  ],
  actions: [
    { id: "action:Staff:unlock", key: "unlock", title: "Unlock an account", system: "Staff", connector: "ldap", about: { key: "person", kind: "person", label: "People" }, changes: true, picks: [{ key: "who", kinds: ["person"] }] },
    { id: "action:Staff:search", key: "search", title: "Search entries", system: "Staff", connector: "ldap", about: { key: "person", kind: "person", label: "People" }, changes: false, expert: true },
    { id: "action:Helpdesk:ticket_list", key: "ticket_list", title: "List tickets", system: "Helpdesk", connector: "desk", about: { key: "ticket", kind: "ticket", label: "Tickets" }, changes: false },
  ],
  approvals: { on: true, changes: [{ id: "abcd2345", ai_tool: "example", ai_tool_name: "Example AI", state: "pending", connection: "Staff", summary: "Turn off Priya Nair in Staff" }] },
  findings: [],
  offer: null,
  clients: [],
});
