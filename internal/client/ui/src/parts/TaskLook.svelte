<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { at } from "../lib/script";
  import type { OwnTaskLook, OwnTaskLookStep, OwnTaskSample, OwnTaskSampleStep } from "../lib/types";
  import Dot from "./Dot.svelte";
  import Slab from "./Slab.svelte";
  import Shown from "./Shown.svelte";

  /** All a task's file says: its steps by the titles their integrations give them, each value it holds, and what it asks for. */
  let { look, sample, named = true }: {
    named?: boolean;
    look: OwnTaskLook;
    /** What its texts, formulas and lists come to now, when that was tried. */
    sample?: OwnTaskSample;
  } = $props();
</script>

<div class="look">
  <dl class="top">
    {#if look.task.script}<div><dt>{t("Replaces")}</dt><dd>{look.task.script.name}</dd></div>{/if}
    {#if named}
      <div><dt>{t("Name")}</dt><dd>{look.task.name}</dd></div>
      {#if look.task.description}<div><dt>{t("Description")}</dt><dd>{look.task.description}</dd></div>{/if}
    {/if}
    <div><dt>{t("Asks for")}</dt><dd>
      {#if look.questions.length}
        <ul>{#each look.questions as q, i (i)}<li>{q.label}{#if q.help}<span class="note">{" · "}{q.help}</span>{/if}<span class="note">{#if q.lines}{" · "}{at(q.lines)}{/if}</span>{#if !q.required}<span class="note">{" · "}{t("optional")}</span>{/if}{#if q.preset}<span class="note">{" · "}{t("filled in beforehand with “{value}”", { value: q.preset })}</span>{/if}</li>{/each}</ul>
      {:else}{t("Nothing")}{/if}
    </dd></div>
    {#if look.task.left_out?.length}
      <div><dt>{t("Left out")}</dt><dd><ul>
        {#each look.task.left_out as x, i (i)}
          <li>{x.what}{#if x.why}{" · "}{x.why}{/if}{#if x.lines}<span class="note">{" "}{at(x.lines)}</span>{/if}</li>
        {/each}
      </ul></dd></div>
    {/if}
  </dl>
  {#each look.warnings || [] as warning, i (i)}<p class="problem"><Dot state="warn" />{warning}</p>{/each}
  {#if look.tables?.length}
    <section class="part">
      <h3>{t("Reads")}</h3>
      {#each look.tables as x, i (i)}
        <div class="table">
          <div class="head"><strong>{x.label}</strong><span class="note">{x.from || t("You give its rows")}</span></div>
          {#if x.details?.length}{@render details(x.details)}{/if}
          {#if x.columns.length}<p class="note">{t("Columns: {columns}", { columns: x.columns.join(", ") })}</p>{/if}
        </div>
      {/each}
    </section>
  {/if}
  {@render steps(look.steps, sample?.steps, "")}
  {#if look.stops?.length || look.result?.length}
    <dl class="top">
      {#if look.stops?.length}<div><dt>{t("Stops when")}</dt><dd><ul>{#each look.stops as x, i (i)}<li>{x}</li>{/each}</ul></dd></div>{/if}
      {#if look.result?.length}<div><dt>{t("Its table")}</dt><dd>{look.result.join(", ")}</dd></div>{/if}
    </dl>
  {/if}
  {#if look.whens?.length}
    <section class="part">
      <h3>{t("Routines it suggests")}</h3>
      <p class="note">{t("Opening or saving this task doesn’t turn on any routines.")}</p>
      {#each look.whens as w, i (i)}
        <div class="table">
          <div class="head"><strong>{w.name}</strong><span class="note">{w.when}</span></div>
          {#if w.description}<p>{w.description}</p>{/if}
          {#if w.if}<p>{t("Only if")}{" "}<code>{w.if}</code></p>{/if}
          {#if w.systems?.length}<p>{t("Only on")}{" "}<code>{w.systems.join(", ")}</code></p>{/if}
          {#if w.details.length}{@render details(w.details)}{/if}
          {#if w.asks?.length}<p class="note">{t("Asks for: {things}", { things: w.asks.join(", ") })}</p>{/if}
        </div>
      {/each}
    </section>
  {/if}
</div>

{#snippet details(list: OwnTaskLookStep["details"])}
  <dl>
    {#each list as d, i (i)}
      <div><dt>{d.label}</dt><dd>
        {#if d.kind === "always"}<span class="value">{d.says}</span>
        {:else if d.kind === "ask"}{t("Your answer to “{question}”", { question: d.says })}
        {:else if d.kind === "text"}<span class="value">{d.says}</span>
        {:else if d.kind === "formula"}<code>{d.says}</code>
        {:else}{d.says}{/if}
      </dd></div>
    {/each}
  </dl>
{/snippet}

{#snippet steps(list: OwnTaskLookStep[], came: OwnTaskSampleStep[] | undefined, before: string)}
  <ol class="steplist">
    {#each list as s, n (n)}
      <li>
        <Slab state={s.off ? "dim" : s.known ? "done" : "wait"} />
        <div class="step">
        <div class="head">
          <strong>{before}{n + 1}. {s.title}</strong>
          {#if s.lines}<span class="note">{at(s.lines)}</span>{/if}
          <span class="note">{#if s.every}{s.every}{" · "}{:else if s.systems.length}{s.systems.join(", ")}{" · "}{/if}{s.changes ? t("Makes a change") : t("Only looks")}</span>
        </div>
        {#if !s.known}<p class="note">{t("Its integration is not here, so this is the name the file gives.")}</p>{/if}
        {#if s.optional}<p class="note">{s.off ? t("Left out, unless you turn it on") : t("Can be left out")}</p>{/if}
        {#if s.if?.length}<ul class="each">{#each s.if as c, i (i)}<li>{c}</li>{/each}</ul>{/if}
        {#if s.list?.length}<ul class="each">{#each s.list as l, i (i)}<li>{l}</li>{/each}</ul>{/if}
        {#if s.watch?.length}<ul class="each">{#each s.watch as w, i (i)}<li>{w}</li>{/each}</ul>{/if}
        {#if s.asks?.length}<ul class="each">{#each s.asks as a, i (i)}<li>{a}</li>{/each}</ul>{/if}
        {#if s.each?.length}<ul class="each">{#each s.each as e, i (i)}<li>{e}</li>{/each}</ul>{/if}
        {#if s.parts?.length}
          <ul class="parts">
            {#each s.parts as p, i (i)}{#each p.steps as st (st.id)}<li>{#if s.every || s.parts.length > 1}{p.system}{" · "}{/if}{st.title}{#if !st.on}<span class="note">{" · "}{t("left out, unless you turn it on")}</span>{/if}</li>{/each}{/each}
          </ul>
        {/if}
        {#if s.details.length}{@render details(s.details)}{/if}
        {#if came?.[n]}
          {@const c = came[n]}
          {#if c.note || c.values.length || c.shown}
            <div class="came">
              <p class="note">{before ? t("What it comes to now, for the first one") : t("What it comes to now")}</p>
              {#if c.note}<p>{c.note}</p>{/if}
              {#if c.values.length}<dl>{#each c.values as v, i (i)}<div><dt>{v.label}</dt><dd class="value">{v.value}</dd></div>{/each}</dl>{/if}
              {#if c.shown}<Shown shown={c.shown} named={false} />{/if}
            </div>
          {/if}
        {/if}
        {#if s.steps?.length}{@render steps(s.steps, came?.[n]?.steps, `${before}${n + 1}.`)}{/if}
        </div>
      </li>
    {/each}
  </ol>
{/snippet}

<style>
  .step{grid-column:2/-1;min-width:0;display:flex;flex-direction:column;gap:5px}
  .step > .steplist{margin-top:8px}
  .look{display:flex;flex-direction:column;gap:16px}
  .part,.table{display:flex;flex-direction:column;gap:5px}
  .part{gap:12px}
  .part h3{margin:0}
  .head{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:4px 12px}
  .head strong{font-weight:500}
  .note{color:var(--t2);font-size:var(--f-2)}
  dl{display:flex;flex-direction:column;gap:4px;margin:0}
  dl > div{display:grid;grid-template-columns:minmax(110px,200px) 1fr;gap:4px 12px}
  dt{color:var(--t3);overflow-wrap:anywhere}
  dd{margin:0;overflow-wrap:anywhere}
  .value{white-space:pre-wrap}
  .each{display:flex;flex-direction:column;gap:2px}
  code{white-space:pre-wrap;overflow-wrap:anywhere}
  .came{display:flex;flex-direction:column;gap:4px;padding:8px 10px;border-radius:var(--r);background:var(--btn)}
  .parts{padding-left:12px;list-style:disc}
  @media (max-width:640px){dl > div{grid-template-columns:1fr}}
</style>
