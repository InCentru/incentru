// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What a system's page shows, worked out from the Client's answers.

import type { SystemCheck, TestResult } from "../lib/systemtypes";
import type { TaskSummary } from "../lib/types";
import { nowFirst, partOf } from "./tasks";
import { t } from "../lib/i18n";

/** Something incentru can watch for on the system. */
export interface SystemWatch {
  key: string;
  title: string;
  on: boolean;
  /** When it last looked; none before the first time. */
  last?: string;
  /** The routine that looks. */
  routine?: string;
}

/** Advice about the system. */
export interface Advice {
  id: string;
  subject?: string;
  message: string;
  action: string;
  link: string;
  dismissed?: boolean;
}

const RECIPE = "recipe:";

/** todo are the system's tasks: its own first, then the ready-made ones, then the reports. */
export function todo(tasks: TaskSummary[]): TaskSummary[] {
  const ready = (k: TaskSummary) => k.id.startsWith(RECIPE);
  return nowFirst([...tasks.filter((k) => !ready(k)), ...tasks.filter(ready)]);
}

/** todoLine is what stands under a task: what it is part of, and that it asks first. */
export const todoLine = (task: TaskSummary, tasks: TaskSummary[]): string =>
  [partOf(task, tasks), task.changes ? t("Waits for your OK") : ""].filter(Boolean).join(" · ");

/** passed are the checks to show under how the system is doing; failed those to fix. */
export const passed = (test?: TestResult): SystemCheck[] => (test?.works ? (test.checks || []).filter((c) => c.ok !== false) : []);
export const failed = (test?: TestResult): SystemCheck[] => (test?.works ? (test.checks || []).filter((c) => c.ok === false) : []);
