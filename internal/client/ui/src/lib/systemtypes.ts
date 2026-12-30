// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The Client's answers about systems and their settings, as internal/client writes them: the
// fields the app reads.

/** FieldOption is one choice of a select field. */
export interface FieldOption {
  value: string;
  label?: string;
}

/** FieldLink points at the system's own page for a value; its address may hold {field} holes. */
export interface FieldLink {
  label: string;
  url: string;
}

/** Field is one setting a system reads, as its integration describes it for the form. */
export interface Field {
  name: string;
  label?: string;
  type: string;
  required: boolean;
  group: string;
  help?: string;
  placeholder?: string;
  where?: string;
  link?: FieldLink;
  secret: boolean;
  default?: unknown;
  options?: FieldOption[];
  pattern?: string;
  min?: number;
  max?: number;
}

/** ConnectorAction is one thing an integration can do in a system. */
export interface ConnectorAction {
  key: string;
  title?: string;
  read_only: boolean;
  always_approve?: boolean;
  /** The user added it. */
  own?: boolean;
}

/** SystemTask is a ready request an integration offers to paste into an AI tool. */
export interface SystemTask {
  key: string;
  title: string;
  request: string;
  changes?: boolean;
}

/** ConnectorInfo is an integration this computer may use, one entry of GET /api/connectors. */
export interface ConnectorInfo {
  key: string;
  version: string;
  name?: string;
  description?: string;
  category?: string;
  publisher?: string;
  kind?: string;
  verified: boolean;
  source?: string;
  system?: string;
  tested?: string[];
  docs?: string;
  logo?: string;
  capabilities: string[];
  setup?: string[];
  sign_in?: string;
  sign_in_fields?: string[];
  sign_in_type?: string;
  sign_in_note?: string;
  sign_in_anywhere?: boolean;
  fields: Field[];
  actions: ConnectorAction[];
  tasks?: SystemTask[];
}

/** FieldState says whether a setting of a system holds a value; a secret's value is never sent. */
export interface FieldState {
  name: string;
  secret: boolean;
  set: boolean;
}

/** Count is a number of things a test found, such as "entities 3". */
export interface Count {
  label: string;
  n: number;
  /** The count stopped early: there are more than n. */
  more?: boolean;
}

/** Entity is a kind of record the system describes, with the names of its fields. */
export interface Entity {
  name: string;
  fields: string[];
}

/** Compatibility compares the system's version with the versions the integration was tested on. */
export interface Compatibility {
  system: string;
  version: string;
  tested?: string;
  result?: string;
  how: string;
  all?: string[];
  release: string;
}

/** One thing a test checked, and what to do about it when it failed. */
export interface SystemCheck {
  title: string;
  detail?: string;
  ok: boolean | null;
  fix?: string;
}

/** TestResult is the outcome of testing a system's settings. */
export interface TestResult {
  works: boolean;
  title?: string;
  message?: string;
  problem?: string;
  hint?: string;
  counts: Count[] | null;
  found?: Entity[];
  /** What the test checked, in plain words; ok is null when it could not be told. */
  checks?: SystemCheck[];
  tested: string;
  system_version?: string;
  compatibility?: Compatibility;
}

/** ActionView is something a system offers: a read, or a change that asks first. */
export interface ActionView {
  key: string;
  kind: string;
  locked?: boolean;
  always_approve?: boolean;
  /** The user added it. */
  own?: boolean;
}

/** ConnectionDetail is one system in full, GET /api/connections/{name}. */
export interface ConnectionDetail {
  name: string;
  connector: string;
  id: string;
  config: Record<string, unknown>;
  created: string;
  updated: string;
  import?: string;
  imported_as?: string;
  import_problem?: string;
  personal?: boolean;
  logo?: string;
  /** The id of the client it is under. */
  client?: string;
  fields: FieldState[];
  actions: ActionView[];
  last_test?: TestResult;
  description: string;
  privacy: string;
  outside_content: boolean;
  outside_content_default: boolean;
}

/** IntegrationRelease is one release of an integration. */
export interface IntegrationRelease {
  version: string;
  released?: string;
  withdrawn?: string;
}

/** IntegrationEntry is one integration of the marketplace or installed here. */
export interface IntegrationEntry {
  key: string;
  name: string;
  category?: string;
  description?: string;
  publisher?: string;
  logo?: string;
  page?: string;
  latest?: string;
  latest_note?: string;
  needs_newer?: boolean;
  installed?: string;
  source?: string;
  problem?: string;
  bundled?: string;
  /** The version used now, and in a sentence why it is that one when there was a choice. */
  current?: string;
  why?: string;
  /** Its version was asked for by its number. */
  chosen?: boolean;
  update?: string;
  withdrawn?: string;
  releases?: IntegrationRelease[];
  system?: string;
  tested?: string[];
}

/** Integrations is the marketplace as this computer sees it, GET /api/integrations. */
export interface Integrations {
  serial?: number;
  generated?: string;
  cached?: boolean;
  problem?: string;
  entries: IntegrationEntry[];
}
