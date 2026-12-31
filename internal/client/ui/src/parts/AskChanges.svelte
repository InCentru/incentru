<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /**
   * What a change does: a row for each thing it touches, or, for one thing, a row for each field,
   * each value now and after. The steps of a task that differ from each other are a list. With ai the values are what the AI tool sees of them.
   */
  import type { ApprovalDetail } from "../lib/approvals";
  import { t } from "../lib/i18n";
  import { yours } from "../lib/own";
  import { changesOf, otherwise, type Cell } from "../places/askSteps";
  import AskSteps from "./AskSteps.svelte";
  import Value from "./Value.svelte";

  let { of, ai = false, ticks = false }: { of: ApprovalDetail; ai?: boolean; ticks?: boolean } = $props();

  const MOST_COLUMNS = 3;

  const steps = $derived(changesOf(of));
  // Things that change in the same few fields read best under each other.
  const columns = $derived.by(() => {
    const fields = steps[0]?.rows.map((r) => r.field) || [];
    const same = steps.length > 1 && fields.length > 0 && fields.length <= MOST_COLUMNS && new Set(fields).size === fields.length
      && steps.every((s) => s.p.target && s.rows.length === fields.length && s.rows.every((r, i) => r.field === fields[i]));
    return same ? fields : null;
  });
  const listed = $derived(!columns && (!!of.steps?.length || !!of.task));
  const failed = $derived(steps.some((s) => s.p.read_failed));
  const undo = $derived([...new Map(steps.map((s) => [`${s.p.undo}/${s.p.undo_how}`, s.p])).values()]);
</script>

{#snippet value(real: string, standin: string | undefined, hidden: boolean | undefined, at: number, tight = false)}
  {#if !of.values_kept || !otherwise(real, standin, hidden)}{real}
  {:else}<Value {real} standin={hidden ? t("hidden") : standin || t("nothing")} {ai} {at} {tight} />{/if}
{/snippet}
{#snippet both(c: Cell, at: number, tight = false)}
  <span>{#if c.before !== undefined}<span class="was">{@render value(c.before, c.seen ? c.seen.before || "" : undefined, c.seen?.before_hidden, at, tight)}</span> <span class="to" aria-hidden="true">→</span><span class="sr">{t("After")}</span>{" "}{/if}{@render value(c.after, c.seen ? c.seen.after || "" : undefined, c.seen?.after_hidden, at, tight)}</span>
{/snippet}
{#snippet tick(at: number)}
  {#if ticks}<svg class="tick" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" style:--d={`${Math.min(at * 60, 600)}ms`}><path d="M3 8.5 6.5 12 13 4.5" /></svg>{/if}
{/snippet}

{#if columns}
  <div class="scroll">
    <table class="t stack">
      <thead><tr><th>{t("Who or what")}</th>{#each columns as f (f)}<th>{f}</th>{/each}</tr></thead>
      <tbody>
        {#each steps as s, i (i)}
          <tr>
            <td data-label={t("Who or what")}><span class="target">{@render value(s.p.target || "", s.seen?.target ?? (s.seen ? "" : undefined), s.seen?.target_hidden, i)}{@render tick(i)}</span>{#if s.p.own}<span class="quiet">{yours()}</span>{/if}</td>
            {#each s.rows as r, k (k)}<td data-label={r.field}>{@render both(r.cell, i)}</td>{/each}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{:else if listed}
  <AskSteps {steps} {ai} plain={!of.values_kept} look={ticks ? "done" : of.state === "pending" ? "ask" : "dim"} {both} {tick} />
{:else}
  {#each steps as s, i (i)}
    {#if s.rows.length}
      {@const reads = s.rows.some((r) => r.cell.before !== undefined)}
      <div class="scroll">
        <table class="t stack">
          <thead><tr><th>{t("Field")}</th>{#if reads}<th>{t("Now")}</th>{/if}<th>{t("After")}</th></tr></thead>
          <tbody>
            {#each s.rows as r, k (k)}
              <tr>
                <td data-label={t("Field")}><span class="target">{r.field}{@render tick(k)}</span></td>
                {#if reads}<td data-label={t("Now")}><span class="was">{#if r.cell.before !== undefined}{@render value(r.cell.before, r.cell.seen ? r.cell.seen.before || "" : undefined, r.cell.seen?.before_hidden, k)}{/if}</span></td>{/if}
                <td data-label={t("After")}><span>{@render value(r.cell.after, r.cell.seen ? r.cell.seen.after || "" : undefined, r.cell.seen?.after_hidden, k)}</span></td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}<p class="quiet">{t("This change sets nothing that can be listed.")}</p>{/if}
  {/each}
{/if}

{#if steps.length && !listed}
  <div class="notes">
    {#if failed}<p class="quiet">{t("incentru couldn’t read the current values, so only the new ones are shown.")}</p>{/if}
    {#each new Set(steps.flatMap((s) => (s.p.warnings || []).map((w) => w.value))) as w (w)}<p>{w}</p>{/each}
    {#each undo as p, i (i)}
      {#if p.undo === "yes"}<p><strong>{t("Can be undone.")}</strong> {p.undo_how || ""}</p>
      {:else if p.undo === "no"}<p class="bad"><strong>{t("Can’t be undone.")}</strong> {p.undo_how || ""}</p>
      {:else}<p class="quiet">{p.undo_how || t("incentru can’t tell whether this can be undone.")}</p>{/if}
    {/each}
  </div>
{/if}

<style>
  .t{width:100%;border-collapse:collapse;border-top:1px solid var(--ln)}
  @media (min-width:641px){.t{table-layout:fixed}}
  .target{display:inline-flex;align-items:center;gap:7px;font-weight:500}
  .was,.to{color:var(--t2)}
  .notes{display:flex;flex-direction:column;gap:3px}
  .bad{color:var(--ba)}
  .tick{flex:none}
  .tick path{fill:none;stroke:var(--ok);stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round;stroke-dasharray:24;animation:ic-draw .3s ease-out var(--d,0ms) both}
</style>
