<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /**
   * The steps of a task that waits for an answer, a line for each: what it does, its system, what
   * changes, and whether it can be taken back. How to take it back opens under the line.
   */
  import type { Snippet } from "svelte";
  import type { Part } from "../lib/approvals";
  import { t } from "../lib/i18n";
  import { yours } from "../lib/own";
  import { besidesWho, isStep, type AskStep, type Cell } from "../places/askSteps";
  import Parts from "./Parts.svelte";
  import Slab from "./Slab.svelte";

  let { steps, ai = false, plain = false, look, both, tick }: {
    steps: AskStep[];
    ai?: boolean;
    /** No values are kept, so there is nothing to swap. */
    plain?: boolean;
    look: "ask" | "done" | "dim";
    both: Snippet<[Cell, number, boolean]>;
    tick: Snippet<[number]>;
  } = $props();
  const uid = $props.id();
  let open = $state<Record<number, boolean>>({});
  const words = (parts: Part[]): Part[] => (plain ? parts.map(({ text }) => ({ text })) : parts);
  const back = (undo?: string) => (undo === "yes" ? t("can be taken back") : undo === "no" ? t("cannot be taken back") : t("may not be possible to take back"));
</script>

<ol>
  {#each steps as s, i (i)}
    {#if isStep(s)}
      {@const rows = besidesWho(s)}
      <li class="step">
        <Slab state={look} />
        <p class="does"><Parts parts={words(s.does)} {ai} at={i} />{@render tick(i)}</p>
        {#if s.p.undo_how}
          <button type="button" class="back" class:bad={s.p.undo === "no"} aria-expanded={!!open[i]} aria-controls={`${uid}-${i}`} onclick={() => (open[i] = !open[i])}>{back(s.p.undo)}</button>
        {:else}<span class="back" class:bad={s.p.undo === "no"}>{back(s.p.undo)}</span>{/if}
        {#if s.p.own}<p class="more">{yours()}</p>{/if}
        {#if s.p.system || rows.length}
          <p class="what">
            {#if s.p.system}<span>{s.p.system}</span>{/if}
            {#each rows as r, k (k)}<span>{r.field}: {@render both(r.cell, i, true)}</span>{/each}
          </p>
        {/if}
        {#each s.p.warnings || [] as w (w.value)}<p class="more">{w.value}</p>{/each}
        {#if s.p.read_failed}<p class="more">{t("incentru couldn’t read the current values, so only the new ones are shown.")}</p>{/if}
        {#if s.p.undo_how}<p class="more" id={`${uid}-${i}`} hidden={!open[i]}>{s.p.undo_how}</p>{/if}
      </li>
    {:else}<li class="note"><Parts parts={words(s.does)} {ai} at={i} /></li>{/if}
  {/each}
</ol>

<style>
  ol{border-top:1px solid var(--ln)}
  li{border-bottom:1px solid var(--ln)}
  .step{display:grid;grid-template-columns:24px minmax(0,1fr) auto;gap:0 10px;align-content:center;min-height:var(--row);padding:4px 0}
  .step > :global(.slab){margin-top:3px}
  .does{display:block;font-weight:500;overflow-wrap:anywhere}
  .does > :global(.tick){margin-left:7px;vertical-align:-3px}
  .what,.more{grid-column:2/-1;color:var(--t2);font-size:var(--f-2);overflow-wrap:anywhere}
  .what{display:flex;flex-wrap:wrap;gap:0 16px}
  .back{grid-column:3;grid-row:1;color:var(--t2);font-size:var(--f-2);line-height:19px}
  button.back{position:relative;display:flex;align-items:center;gap:7px;padding:0;border:0;background:none;cursor:pointer;transition:color var(--fast)}
  /* The line is lower than a finger, so the button reaches past its words. */
  button.back::before{content:"";position:absolute;inset:-6px -4px}
  button.back::after{content:"";flex:none;width:5px;height:5px;margin:-3px 2px 0 0;border:solid currentColor;border-width:0 1.35px 1.35px 0;transform:rotate(45deg);transition:transform var(--fast)}
  button.back[aria-expanded="true"]::after{margin-top:3px;transform:rotate(225deg)}
  button.back:not(.bad):hover{color:var(--t1)}
  .bad{color:var(--ba)}
  .note{padding:8px 0;color:var(--t2)}
  @media (max-width:640px){
    .step{padding:8px 0}
    .back{grid-column:2;grid-row:auto;order:1;justify-self:start}
    .more{order:2}
    button.back{min-height:var(--ctl);margin:-8px 0}
    button.back::before{inset:0 -8px}
  }
</style>
