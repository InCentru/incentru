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

const SHOWN = 6;

/** ready are the requests the connected systems offer to copy into an AI tool, one system after the other. */
function ready(a: Answers): Job[] {
  if (!a.overview?.ai_used) return [];
  const byKey = new Map((a.connectors || []).map((c) => [c.key, c]));
  const lists = (a.connections || []).map((c) =>
    (byKey.get(c.connector)?.tasks || []).map((k): Job => ({
      key: `${c.name}/${k.key}`, title: k.title, line: c.name, href: to("tasks", c.name), icon: "task",
    })));
  const out: Job[] = [];
  for (let i = 0; lists.some((l) => i < l.length); i++) out.push(...lists.flatMap((l) => l[i] || []));
  return out;
}

export function jobs(a: Answers): Job[] {
  return [
    ...ready(a).slice(0, SHOWN - 3),
    { key: "find", title: t("Find a person or thing"), line: t("In all your systems at once"), href: "#find", icon: "find" },
    { key: "add", title: t("Add a system"), line: t("A website, a shop, a helpdesk and more"), href: "#connect", icon: "plug" },
    { key: "check", title: t("Check your systems"), line: t("See that each one still works"), href: "#systems", icon: "check" },
  ];
}
