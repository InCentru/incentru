<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script module lang="ts">
  export interface TrialCall { time: string; tool: string; connection: string; action?: string; lock: string; why: string }
  export interface TrialResult {
    calls: number;
    oldest?: string;
    refused?: TrialCall[];
    refused_n: number;
    let_through?: TrialCall[];
    let_through_n?: number;
    by_lock?: Record<string, number>;
    not_judged?: { lock: string; reason: string; n: number }[];
    titles?: Record<string, string>;
  }
</script>

<script lang="ts">
  import { t, tn, locale } from "../lib/i18n";
  import { when } from "../lib/when";

  /** What a set of safety rules would have done to the requests AI tools made before. */
  let { result }: { result: TrialResult } = $props();
  const title = (lock: string) => result.titles?.[lock] || lock;
  const byLock = $derived(Object.entries(result.by_lock || {}));
  const at = (iso: string) => new Date(iso).toLocaleString(locale());
</script>

<div class="result">
  {#if !result.calls}
    <p>{t("Your AI tool made no requests in this time, so there is nothing to try this on.")}</p>
  {:else}
    <p>
      {tn(result.calls, "Checked {n} request since {date}.", "Checked {n} requests since {date}.", { date: when(result.oldest) })}
      {result.refused_n === 0 ? t("None would have been stopped.") : tn(result.refused_n, "{n} would have been stopped:", "{n} would have been stopped:")}
    </p>
  {/if}
  {#if byLock.length > 1}
    <p class="tags">{#each byLock as [lock, n] (lock)}<span class="tag">{title(lock)}: {n}</span>{/each}</p>
  {/if}
  {#each result.refused || [] as c, i (i)}
    {@render call(c)}
  {/each}
  {#if result.refused_n > (result.refused || []).length}
    <p class="quiet">{tn(result.refused_n - (result.refused || []).length, "and {n} more", "and {n} more")}</p>
  {/if}
  {#if result.let_through_n}
    <p>{tn(result.let_through_n, "{n} request that was stopped would have run:", "{n} requests that were stopped would have run:")}</p>
    {#each result.let_through || [] as c, i (i)}
      {@render call(c)}
    {/each}
  {/if}
  {#each result.not_judged || [] as g, i (i)}
    <p class="quiet">{tn(g.n, "{rule} could not be checked on {n} request: {reason}.", "{rule} could not be checked on {n} requests: {reason}.", { rule: title(g.lock), reason: g.reason })}</p>
  {/each}
</div>

{#snippet call(c: TrialCall)}
  <div class="call">
    <span class="quiet">{at(c.time)}</span>
    <span class="what"><strong>{c.tool}</strong> {c.connection}{c.action ? " " + c.action : ""}</span>
    <span class="tag">{title(c.lock)}</span>
    <span class="quiet">{c.why}</span>
  </div>
{/snippet}

<style>
  .result{display:flex;flex-direction:column;gap:10px}
  p{margin:0}
  .quiet{color:var(--text-2);font-size:15px}
  .tags{display:flex;flex-wrap:wrap;gap:8px}
  .tag{padding:2px 10px;border:1px solid var(--border-strong);border-radius:12px;font-size:14px}
  .call{display:flex;flex-wrap:wrap;align-items:baseline;gap:6px 14px;padding:10px 14px;border:1px solid var(--border);border-radius:12px;background:var(--surface-2)}
  .what{flex:1 1 200px;overflow-wrap:anywhere}
</style>
