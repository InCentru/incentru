<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { locale, t, tn } from "../lib/i18n";
  import type { ListedRun } from "../lib/types";
  import { when } from "../lib/when";

  /** The last runs of a task as small bars, the newest on the right: how high says how much each changed. */
  let { runs, found = false }: { runs: ListedRun[]; /** They count what was found: nothing was changed. */ found?: boolean } = $props();

  const words = (r: ListedRun): string => {
    if (r.state === "stopped") return t("Stopped itself");
    if (r.state === "failed") return t("Did not work");
    const n = r.n.toLocaleString(locale());
    return found ? tn(r.n, "{n} found", "{n} found", { n }) : tn(r.n, "{n} changed", "{n} changed", { n });
  };
  const high = (r: ListedRun) => (r.state === "stopped" ? 20 : r.n ? 3 + Math.min(r.n, 12) * 1.15 : 2);
  const stopped = $derived(runs.filter((r) => r.state === "stopped").length);
  const label = $derived(
    [tn(runs.length, "The last run", "The last {n} runs"), stopped ? tn(stopped, "{n} stopped itself", "{n} stopped themselves") : "", t("the newest: {what}", { what: runs.length ? words(runs[runs.length - 1]) : "" })]
      .filter(Boolean).join(", "),
  );
</script>

{#if runs.length}
  <span class="bars" role="img" aria-label={label}>
    {#each runs as r, i (i)}<i class={[r.state === "stopped" && "stopped", !r.state && !r.n && "none", r.state === "failed" && "failed"]} style:height={high(r) + "px"} title={`${words(r)} · ${when(r.at)}`}></i>{/each}
  </span>
{:else}<span class="never">{t("Has not run yet")}</span>{/if}

<style>
  .bars{display:flex;align-items:flex-end;gap:2px;height:20px}
  i{flex:none;width:3px;border-radius:1px;background:var(--t3);opacity:.6;transition:opacity var(--fast)}
  :global(tr:hover) i,:global(tr.on) i{opacity:1}
  .stopped{background:var(--wa);opacity:1}
  .none{background:var(--ln2);opacity:1}
  .failed{height:20px;border:1px solid var(--wa);background:none;opacity:1}
  .never{color:var(--t3);font-size:var(--f-2)}
</style>
