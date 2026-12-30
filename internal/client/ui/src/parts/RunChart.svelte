<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { BrakeOver, BrakeRun } from "../lib/approvals";
  import { amount, COMPARED, counted, isShare, stoppedWords } from "../lib/brake";
  import { locale, t } from "../lib/i18n";
  import { when } from "../lib/when";

  /** How much a run that is over its brake would change, beside the runs before it. */
  let { over, earlier }: { over: BrakeOver; /** The newest first. */ earlier: BrakeRun[] } = $props();

  const HIGH = 176;
  /** The room over the highest bar, for its number. */
  const ROOM = 24;
  const before = $derived(earlier.slice(0, COMPARED - 1).reverse());
  const limit = $derived(amount(over) ?? 0);
  const line = $derived(!isShare(over));
  const scale = $derived((HIGH - ROOM) / Math.max(1, over.n, line ? limit : 0, ...before.map((r) => counted(r, over.of))));
  const high = (n: number) => (n ? Math.max(2, n * scale) : 1) + "px";
  const num = (n: number) => n.toLocaleString(locale());
  const brake = $derived(line ? t("Your brake: {n}", { n: num(limit) }) : t("Your brake: {n} of the list", { n: num(limit) + "%" }));
  const each = $derived.by(() => {
    switch (over.of) {
      case "made": return t("Made in each run");
      case "changed": return t("Changed in each run");
      case "turned_off": return t("Turned off in each run");
      case "removed": return t("Removed in each run");
    }
    return t("Changes in each run");
  });
  const day = (iso: string) => new Date(iso).toLocaleDateString(locale(), { day: "numeric", month: "long" });
  const label = $derived(`${each}. ${stoppedWords(over, earlier)} ${brake}.`);
</script>

{#if before.length}
  <figure style:max-width={Math.min(716, Math.max(320, (before.length + 1) * 29)) + "px"}>
    {#if !line}<span class="words">{brake}</span>{/if}
    <div class="bars" role="img" aria-label={label}>
      {#each before as r, i (i)}<span class="slot" title={`${num(counted(r, over.of))} · ${when(r.at)}`}><i class:over={r.stopped} style:height={high(counted(r, over.of))}></i></span>{/each}
      <span class="slot" title={num(over.n)}><b>{num(over.n)}</b><i class="now" style:height={high(over.n)}></i></span>
      {#if line}<span class="brake" style:bottom={limit * scale + "px"}><span>{brake}</span></span>{/if}
    </div>
    <figcaption aria-hidden="true"><span>{day(before[0].at)}</span><span>{each}</span><span>{t("This time")}</span></figcaption>
  </figure>
{/if}

<style>
  figure{display:flex;flex-direction:column;gap:6px;margin:0;color:var(--t3);font-size:var(--f-2)}
  .bars{position:relative;display:flex;align-items:flex-end;justify-content:space-between;gap:5px;height:176px;border-bottom:1px solid var(--ln2)}
  .slot{position:relative;flex:0 1 24px;min-width:0;height:100%;display:flex;flex-direction:column;justify-content:flex-end}
  i{flex:none;background:var(--t3);opacity:.75;border-radius:1.5px 1.5px 0 0;transition:height var(--sweep) var(--ease)}
  .slot:hover i{opacity:1}
  .over{background:var(--wa);opacity:.5}
  .now{background:var(--wa);opacity:1}
  b{align-self:flex-end;padding-bottom:3px;color:var(--t1);font-size:var(--f-t);font-weight:600;font-variant-numeric:tabular-nums;white-space:nowrap}
  .brake{position:absolute;left:0;right:0;border-top:1px dashed var(--t3);pointer-events:none}
  .brake span{position:absolute;left:0;bottom:3px;padding-right:6px;background:var(--bg);white-space:nowrap}
  figcaption{display:flex;justify-content:space-between;gap:12px}
</style>
