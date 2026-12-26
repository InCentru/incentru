// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What a system's page shows, worked out from the Client's answers.

import type { SystemCheck, TestResult } from "../lib/systemtypes";
import type { IndexSystem, TaskSummary } from "../lib/types";
import { nowFirst, partOf } from "./tasks";
import { t, tn } from "../lib/i18n";
import { when } from "../lib/when";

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

/** listed says when a system's lists were read: in one line when they were read together, and list
 * by list when one was read at another time or is read in its own time. */
export function listed(s: IndexSystem | undefined): string[] {
  const lists = s?.lists || [];
  if (!lists.some((l) => l.every_minutes || l.last !== lists[0].last)) {
    return s?.last ? [t("Listed {when}", { when: when(s.last) })] : [];
  }
  return lists.map((l) => {
    const vars = { label: l.label, when: when(l.last) };
    const every = l.every_minutes || 0;
    if (!l.last) return t("{label}: not listed yet", vars);
    if (!every) return t("{label}: listed {when}", vars);
    return every % 60
      ? tn(every, "{label}: listed {when}, at most every minute", "{label}: listed {when}, at most every {n} minutes", vars)
      : tn(every / 60, "{label}: listed {when}, at most every hour", "{label}: listed {when}, at most every {n} hours", vars);
  });
}
