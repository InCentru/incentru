// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the app says about AI usage: the jobs done without AI, and how much of what a session read
// reached the AI tool. docs/ai-usage.md explains the figures.

import { locale, t, tn } from "../lib/i18n";
import type { SessionText } from "../lib/sessions";
import type { AIUsage } from "../lib/types";

/** Words are one line, and the sentences behind it. */
export interface Words {
  line: string;
  more: string[];
}

const number = (n: number) => n.toLocaleString(locale());

/** usageWords says how many jobs were done without AI, and about what they would have taken. */
export function usageWords(u: AIUsage): Words {
  const jobs = [
    u.tasks && tn(u.tasks, "{n} task you ran.", "{n} tasks you ran."),
    u.routines && tn(u.routines, "{n} job by routines, each routine counted once a day at most.", "{n} jobs by routines, each routine counted once a day at most."),
  ].filter(Boolean);
  return {
    line: [
      tn(u.tasks + u.routines, "In the last {days} days, incentru did {n} job without AI.", "In the last {days} days, incentru did {n} jobs without AI.", { days: u.days }),
      t("Asking an AI tool each time would have used about {tokens} tokens.", { tokens: number(u.tokens) }),
    ].join(" "),
    more: [
      jobs.join(" "),
      t("This is an estimate: {n} tokens for each job, what the smallest job in incentru's benchmark took an AI tool that called the systems itself.", { n: number(u.per_job) }),
      t("An AI tool that works through incentru reads more than one that calls the systems itself. That is not taken off here."),
    ],
  };
}

/** usageText is usageWords to paste elsewhere: counts only, with no name in it. */
export function usageText(u: AIUsage): string {
  const w = usageWords(u);
  return [w.line, ...w.more].join("\n");
}

/** sessionWords says how much text a session read, and how much of it reached the AI tool. */
export function sessionWords(s: SessionText): Words {
  return {
    line: t("incentru read about {read} characters from your systems. About {sent} reached your AI.", { read: number(s.read), sent: number(s.sent) }),
    more: [
      t("Each text is counted once. What reached your AI includes incentru's instructions and tool list, about {start} characters.", { start: number(s.start) }),
      t("This is not a saving by itself: an AI tool that calls the systems itself can also ask for less."),
    ],
  };
}
