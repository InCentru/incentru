// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The Client's answers, as internal/client and internal/health write them: only the fields the
// app reads.

export interface Me {
  scope: string;
  language: string;
}

export interface Overview {
  connections: number;
  masking_chosen: boolean;
  approve_changes: boolean;
  approvals_pending: number;
  ai_used: boolean;
  ai_tool?: string;
  first_run_closed: boolean;
  paused: boolean;
}

export interface Connection {
  name: string;
  connector: string;
  logo?: string;
}

/** Task is a request a connector offers to copy into an AI tool; {system} is the system's name. */
export interface Task {
  key: string;
  title: string;
  request: string;
  changes?: boolean;
}

export interface Connector {
  key: string;
  name: string;
  logo?: string;
  tasks?: Task[];
}

export interface Change {
  id: string;
  ai_tool: string;
  ai_tool_name?: string;
  connection?: string;
  state: string;
  summary?: string;
}

export interface Approvals {
  on: boolean;
  changes: Change[] | null;
}

export interface Fix {
  label: string;
  action?: string;
  link?: string;
}

export interface HealthItem {
  id: string;
  subject?: string;
  problem: boolean;
  text: string;
  fix?: Fix;
  more?: Fix;
}

export interface Health {
  message?: string;
  areas: { id: string; items: HealthItem[] | null }[] | null;
}

export interface IndexSystem {
  system: string;
  state: string;
  people: number;
  things: number;
  last?: string;
}

export interface IndexView {
  systems: IndexSystem[] | null;
}

export interface Activity {
  today: { tools: { tool: string; requests: number; changes: number }[] | null };
}

export interface FindItem {
  id: string;
  title: string;
  detail?: string;
  system?: string;
  systems?: string[];
}

export interface FindResult {
  groups: { kind: string; label: string; items: FindItem[]; more?: number }[] | null;
  filling: boolean;
}
