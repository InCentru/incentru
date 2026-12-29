// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The buttons under "Do something" on Home.

import type { Answers } from "../lib/cache";
import { t } from "../lib/i18n";
import { to } from "../lib/router";
import { keeps, manages } from "../lib/target.svelte";
import type { IconName } from "../parts/icons";
import { nowFirst, once, where } from "./tasks";

export interface Job {
  key: string;
  title: string;
  line: string;
  href: string;
  icon: IconName;
}

const TASKS = 3;

/** jobs are a few of the tasks the systems offer, then copying safely, adding and checking systems.
 * Finding has the search field above them, and what the rules keep from this person is left out. */
export function jobs(a: Answers): Job[] {
  const tasks = nowFirst(once(a.tasks || [])).slice(0, TASKS).map((k): Job => ({
    key: k.id, title: k.title, line: where(k.systems), href: to("task", k.id), icon: "task",
  }));
  const copy: Job[] = [
    { key: "copy", title: t("Copy safely"), line: t("Text for any AI chat, email or forum, without names"), href: "#copy", icon: "copy" },
  ];
  const systems: Job[] = [
    { key: "add", title: t("Add a system"), line: t("A website, a shop, a helpdesk and more"), href: "#connect", icon: "plug" },
    { key: "check", title: t("Check your systems"), line: t("See that each one still works"), href: "#systems", icon: "check" },
  ];
  return [...tasks, ...(keeps() ? copy : []), ...(manages() ? systems : [])];
}
