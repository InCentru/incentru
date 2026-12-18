// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The buttons under "Do something" on Home.

import type { Answers } from "../lib/cache";
import { t } from "../lib/i18n";
import { to } from "../lib/router";
import type { IconName } from "../parts/icons";

export interface Job {
  key: string;
  title: string;
  line: string;
  href: string;
  icon: IconName;
}

const TASKS = 3;

/** jobs are a few of the tasks the systems offer, then finding, adding and checking systems. */
export function jobs(a: Answers): Job[] {
  const tasks = (a.tasks || []).slice(0, TASKS).map((k): Job => ({
    key: k.id, title: k.title, line: (k.systems || []).join(", "), href: to("task", k.id), icon: "task",
  }));
  return [
    ...tasks,
    { key: "find", title: t("Find a person or thing"), line: t("In all your systems at once"), href: "#find", icon: "find" },
    { key: "copy", title: t("Copy safely"), line: t("Text for any AI chat, email or forum, without names"), href: "#copy", icon: "copy" },
    { key: "add", title: t("Add a system"), line: t("A website, a shop, a helpdesk and more"), href: "#connect", icon: "plug" },
    { key: "check", title: t("Check your systems"), line: t("See that each one still works"), href: "#systems", icon: "check" },
  ];
}
