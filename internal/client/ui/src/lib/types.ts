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
  description?: string;
  category?: string;
  /** The words on the sign-in button, when the system signs in through its own page. */
  sign_in?: string;
  sign_in_fields?: string[];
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

/** KindCount is how many things of one kind a system's list holds. */
export interface KindCount {
  kind: string;
  label: string;
  count: number;
}

export interface IndexSystem {
  system: string;
  connector?: string;
  state: string;
  words?: string;
  people: number;
  groups?: number;
  things: number;
  limit?: number;
  last?: string;
  error?: string;
  kinds?: KindCount[];
}

export interface IndexView {
  systems: IndexSystem[] | null;
}

export interface Activity {
  today: { tools: { tool: string; requests: number; changes: number }[] | null };
}

/** FindItem is a person, whose page opens by id, or a group or thing, whose page opens by ref. */
export interface FindItem {
  kind: string;
  id: string;
  ref?: string;
  title: string;
  detail?: string;
  state?: string;
  open?: boolean;
  system?: string;
  systems?: string[];
  updated?: string;
}

export interface FindGroup {
  key: string;
  kind: string;
  label: string;
  items: FindItem[];
  more?: number;
  systems?: string[];
}

export interface FindResult {
  groups: FindGroup[] | null;
  filling: boolean;
}

export interface Fact {
  label: string;
  value: string;
}

export interface Account {
  system: string;
  connector: string;
  id: string;
  name?: string;
  email?: string;
  login?: string;
  on: boolean;
  admin: boolean;
  groups: string[];
  roles: string[];
  two_step?: boolean;
  last_sign_in?: string;
  url?: string;
  facts: Fact[];
}

/** Pointing is the things of one kind in one system that point at the person or thing shown. */
export interface Pointing {
  system: string;
  kind: string;
  label: string;
  link: string;
  count: number;
  open: number;
  items: FindItem[];
}

export interface Noticed {
  id: string;
  time: string;
  words: string;
  added?: string[];
  removed?: string[];
}

export interface PersonView {
  id: string;
  name: string;
  email?: string;
  accounts: Account[];
  joined?: boolean;
  things: Pointing[];
  maybe: FindItem[];
  noticed: Noticed[];
}

export interface ThingView {
  ref: string;
  id: string;
  kind: string;
  label: string;
  system: string;
  title: string;
  detail?: string;
  state?: string;
  open?: boolean;
  created?: string;
  updated?: string;
  url?: string;
  facts: Fact[];
  links: { label: string; items: FindItem[]; more?: number; values: string[] }[];
  things: Pointing[];
  noticed: Noticed[];
}
