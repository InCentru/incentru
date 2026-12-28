<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { OwnTaskLook, OwnTaskLookStep, OwnTaskSample, OwnTaskSampleStep } from "../lib/types";
  import Dot from "./Dot.svelte";
  import Shown from "./Shown.svelte";

  /** All a task's file says: its steps by the titles their integrations give them, each value it holds, and what it asks for. */
  let { look, sample }: {
    look: OwnTaskLook;
    /** What its texts, formulas and lists come to now, when that was tried. */
    sample?: OwnTaskSample;
  } = $props();
</script>

<div class="look">
  <dl class="top">
    <div><dt>{t("Name")}</dt><dd>{look.task.name}</dd></div>
    {#if look.task.description}<div><dt>{t("Description")}</dt><dd>{look.task.description}</dd></div>{/if}
    <div><dt>{t("Asks for")}</dt><dd>
      {#if look.questions.length}
        <ul>{#each look.questions as q, i (i)}<li>{q.label}{#if !q.required}<span class="note"> · {t("optional")}</span>{/if}{#if q.preset}<span class="note"> · {t("filled in beforehand with “{value}”", { value: q.preset })}</span>{/if}</li>{/each}</ul>
      {:else}{t("Nothing")}{/if}
    </dd></div>
  </dl>
  {@render steps(look.steps, sample?.steps, "")}
</div>

{#snippet steps(list: OwnTaskLookStep[], came: OwnTaskSampleStep[] | undefined, before: string)}
  <ol>
    {#each list as s, n (n)}
      <li>
        <div class="head">
          <strong>{before}{n + 1}. {s.title}</strong>
          <span class="note">{#if s.systems.length}{s.systems.join(", ")} · {/if}<Dot state={s.changes ? "warn" : "ok"} />{s.changes ? t("Makes a change") : t("Only looks")}</span>
        </div>
        {#if !s.known}<p class="note">{t("Its integration is not here, so this is the name the file gives.")}</p>{/if}
        {#if s.optional}<p class="note">{s.off ? t("Left out, unless you turn it on") : t("Can be left out")}</p>{/if}
        {#if s.if?.length}<ul class="each">{#each s.if as c, i (i)}<li>{c}</li>{/each}</ul>{/if}
        {#if s.list?.length}<ul class="each">{#each s.list as l, i (i)}<li>{l}</li>{/each}</ul>{/if}
        {#if s.each?.length}<ul class="each">{#each s.each as e, i (i)}<li>{e}</li>{/each}</ul>{/if}
        {#if s.parts?.length}
          <ul class="parts">
            {#each s.parts as p, i (i)}{#each p.steps as st (st.id)}<li>{#if s.parts.length > 1}{p.system} · {/if}{st.title}{#if !st.on}<span class="note"> · {t("left out, unless you turn it on")}</span>{/if}</li>{/each}{/each}
          </ul>
        {/if}
        {#if s.details.length}
          <dl>
            {#each s.details as d, i (i)}
              <div><dt>{d.label}</dt><dd>
                {#if d.kind === "always"}<span class="value">{d.says}</span>
                {:else if d.kind === "ask"}{t("Your answer to “{question}”", { question: d.says })}
                {:else if d.kind === "text"}<span class="value">{d.says}</span>
                {:else if d.kind === "formula"}<code>{d.says}</code>
                {:else}{d.says}{/if}
              </dd></div>
            {/each}
          </dl>
        {/if}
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
      </li>
    {/each}
  </ol>
{/snippet}

<style>
  .look{display:flex;flex-direction:column;gap:16px}
  ol{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:14px}
  ol > li{display:flex;flex-direction:column;gap:8px;padding:16px 18px}
  ol > li + li{border-top:1px solid var(--border)}
  .head{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:4px 16px}
  .head strong{font-weight:600}
  .head .note{display:inline-flex;align-items:center;gap:8px}
  .note{color:var(--text-2);font-size:14px}
  dl{display:flex;flex-direction:column;gap:6px;margin:0}
  dl > div{display:grid;grid-template-columns:minmax(110px,200px) 1fr;gap:4px 16px}
  dt{color:var(--text-2);font-size:15px;overflow-wrap:anywhere}
  dd{margin:0;overflow-wrap:anywhere}
  .value{white-space:pre-wrap}
  .each{display:flex;flex-direction:column;gap:2px}
  code{font-size:14px;white-space:pre-wrap;overflow-wrap:anywhere}
  .came{display:flex;flex-direction:column;gap:6px;padding:12px 14px;border:1px solid var(--border);border-radius:10px;background:var(--surface-2)}
  .parts{padding-left:18px;list-style:disc}
  @media (max-width:640px){dl > div{grid-template-columns:1fr}}
</style>
