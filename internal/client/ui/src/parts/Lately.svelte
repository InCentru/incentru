<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import type { Noticed, TaskRun } from "../lib/types";
  import { names, when } from "../lib/when";
  import { runState, stateWords } from "../places/tasks";
  import Section from "./Section.svelte";
  /** The changes noticed in the systems, and the tasks run from the app, newest first. */
  let { noticed, runs = [] }: { noticed: Noticed[]; runs?: TaskRun[] } = $props();

  interface Row {
    key: string;
    time: string;
    words: string;
    href?: string;
    notes: string[];
  }
  const ranAt = (r: TaskRun) => r.finished || r.started || r.at || "";
  const rows = $derived.by(() => {
    const out: Row[] = noticed.map((c) => ({
      key: "n" + c.id,
      time: c.time,
      words: c.words,
      notes: [
        c.added?.length ? t("Added: {names}", { names: names(c.added) }) : "",
        c.removed?.length ? t("Removed: {names}", { names: names(c.removed) }) : "",
      ].filter(Boolean),
    }));
    for (const r of runs) {
      const where = names((r.systems || []).filter((s) => !s.off && !s.left_out).map((s) => s.system));
      out.push({
        key: "r" + r.id,
        time: ranAt(r),
        words: r.title,
        href: to("run", r.id),
        notes: [[stateWords(runState(r)), where, `${t("Started by")}: ${r.by}`].filter(Boolean).join(" · ")],
      });
    }
    return out.sort((a, b) => (b.time > a.time ? 1 : b.time < a.time ? -1 : 0));
  });
</script>

<Section id="lately" title={t("What happened lately")}>
  {#if rows.length}
    <ul>
      {#each rows as row (row.key)}
        <li>
          <span class="what">
            {#if row.href}<a href={row.href}>{row.words}</a>{:else}{row.words}{/if}
            {#each row.notes as note, i (i)}<span>{note}</span>{/each}
          </span>
          <span class="when">{when(row.time)}</span>
        </li>
      {/each}
    </ul>
  {:else}
    <p>{t("No changes noticed here.")}</p>
  {/if}
</Section>

<style>
  ul{border:1px solid var(--border);border-radius:16px;overflow:hidden}
  li{display:flex;flex-wrap:wrap;justify-content:space-between;gap:6px 16px;padding:14px 20px;background:var(--surface);font-size:15px}
  li + li{border-top:1px solid var(--border)}
  .what{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:2px;overflow-wrap:anywhere}
  .what span,.when,p{color:var(--text-2)}
  .what span,.when{font-size:14px}
  a{color:inherit;text-underline-offset:3px}
  p{font-size:15px}
</style>
