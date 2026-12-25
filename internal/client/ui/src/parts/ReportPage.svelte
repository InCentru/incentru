<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { figureLine } from "../lib/report";
  import { t, tn } from "../lib/i18n";
  import { answers } from "../lib/store.svelte";
  import type { ReportPage } from "../lib/types";
  import Mark from "./Mark.svelte";

  /** A report's page: one panel per system, with its figures compared with the period before
   * and its short lists. */
  let { page }: { page: ReportPage } = $props();

  const logoOf = (name: string) => answers().connections?.find((c) => c.name === name)?.logo;
</script>

<div class="report">
  <p class="period">
    {#if page.client}<strong>{page.client}</strong>{" · "}{/if}{page.before ? t("{period}, compared with {before}", { period: page.period, before: page.before }) : page.period}
  </p>
  {#if !page.sections.length}
    <p class="quiet">{t("None of your systems has anything for this report yet.")}</p>
  {/if}
  {#each page.sections as s, i (i)}
    <section class="system" aria-label={s.title}>
      <div class="head">
        <Mark url={s.connector ? logoOf(s.title) : undefined} label={s.title} />
        <h3>{s.title}</h3>
      </div>
      {#if s.problem}<p class="quiet">{s.problem}</p>{/if}
      {#if s.figures.length}
        <dl class="figures">
          {#each s.figures as f, j (j)}
            <div class="figure">
              <dt>{f.group ? `${f.group}: ${f.label}` : f.label}</dt>
              <dd class="value">{f.value || "–"}</dd>
              {#if f.was}<dd class="was">{figureLine(f, t)}</dd>{/if}
            </div>
          {/each}
        </dl>
      {/if}
      {#each s.lists as l, j (j)}
        <div class="list">
          <h4>{l.label}</h4>
          {#if l.rows.length}
            <div class="scroll">
              <table>
                {#if l.columns.length}<thead><tr>{#each l.columns as c, k (k)}<th scope="col">{c}</th>{/each}</tr></thead>{/if}
                <tbody>
                  {#each l.rows as row, r (r)}<tr>{#each row as cell, k (k)}<td>{cell}</td>{/each}</tr>{/each}
                </tbody>
              </table>
            </div>
            {#if l.cut}<p class="quiet">{tn(l.rows.length, "Showing the first {n}.", "Showing the first {n}.")}</p>
            {:else if l.more}<p class="quiet">{tn(l.more, "And {n} more.", "And {n} more.")}</p>{/if}
          {:else}
            <p class="quiet">{t("Nothing in this period")}</p>
          {/if}
        </div>
      {/each}
      {#if s.note}<p class="quiet">{s.note}</p>{/if}
    </section>
  {/each}
</div>

<style>
  .report{display:flex;flex-direction:column;gap:16px}
  .period{color:var(--text-2)}
  .system{display:flex;flex-direction:column;gap:14px;padding:18px;border:1px solid var(--border);border-radius:14px}
  .head{display:flex;align-items:center;gap:12px}
  h3{font-size:17px;font-weight:600}
  h4{font-size:15px;font-weight:600}
  .figures{display:grid;grid-template-columns:repeat(auto-fill,minmax(160px,1fr));gap:14px 20px}
  .figure{display:flex;flex-direction:column;gap:2px}
  dt{color:var(--text-2);font-size:14px}
  dd{margin:0}
  .value{font-size:28px;font-weight:600;font-variant-numeric:tabular-nums;overflow-wrap:anywhere}
  .was{color:var(--text-2);font-size:14px;font-variant-numeric:tabular-nums}
  .list{display:flex;flex-direction:column;gap:8px}
  .scroll{overflow-x:auto;border:1px solid var(--border);border-radius:12px}
  table{width:100%;border-collapse:collapse;font-size:15px}
  th,td{padding:8px 12px;text-align:left;vertical-align:top;border-top:1px solid var(--border);overflow-wrap:anywhere}
  th{border-top:0;color:var(--text-2);font-weight:500;background:var(--surface-2)}
  .quiet{color:var(--text-2)}
</style>
