<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { locale, t, tn } from "../lib/i18n";
  import type { TaskItemView, TaskStepView, TaskSystemView, UndoThings } from "../lib/types";
  import { local } from "../lib/when";
  import { A_FEW, byPerson, dot, failedFirst, lists, stateWords, systemState } from "../places/tasks";
  import { itemsOf } from "../places/follow.svelte";
  import Button from "./Button.svelte";
  import ChangeFields from "./ChangeFields.svelte";
  import Dot from "./Dot.svelte";
  import Shown from "./Shown.svelte";
  import Slab from "./Slab.svelte";
  import Things from "./Things.svelte";
  import Why from "./Why.svelte";

  /** What each step of a run did, system by system, with an undo for each step that allows it. */
  let { live, systems, onundo, onundothings, approval }: {
    systems: TaskSystemView[] | null;
    live?: TaskSystemView[];
    onundo?: (step: string) => void;
    /** Undoes a part of a list the run went through. */
    onundothings?: (what: UndoThings) => void;
    /** The change that waits, when the steps are read for its approval. */
    approval?: string;
  } = $props();

  /** slab is the look of a step in this state. One that only read has no word for it, and is done. */
  function slab(state?: string) {
    if (state === "running" || state === "undoing") return "run";
    if (!state || state === "read" || (live && state === "undone")) return "done";
    if (state === "pending" || state === "scheduled") return "dim";
    return ({ ok: "done", warn: "wait", bad: "wait", none: "dim" } as const)[dot(state)];
  }

  /** ahead are the items a live run has not come to yet. Some were looked up before it began: they are done, but the thread waits. */
  const ahead = $derived.by(() => {
    const items = itemsOf(live || []);
    const next = items.findIndex((i) => ["pending", "waiting", "running", "undoing"].includes(i.state || ""));
    return new Set(next < 0 ? [] : items.slice(next).map((i) => i.id));
  });

  // With many systems, each is one line that opens to what was done there.
  const folded = (list: TaskSystemView[]) => list.length > A_FEW && !list.some((s) => s.stage);
  /** before says a step read what a list later in the run is made from. */
  const before = (sys: TaskSystemView) => lists((systems || []).slice((systems || []).indexOf(sys) + 1)).length > 0;
  const shown = $derived((systems || []).filter((s) => !s.off && !s.left_out));
  const failed = (item: TaskItemView, step: TaskStepView) => (item.state || step.state) === "failed";
  /** counted says how many items are in each state: "11 done, 1 failed". */
  const counted = (states: (string | undefined)[]) =>
    [...new Set(states)].map((x) => `${states.filter((y) => y === x).length.toLocaleString(locale())} ${stateWords(x).toLocaleLowerCase(locale())}`.trim()).join(", ");
  const label = (sys: TaskSystemView) => [sys.for?.name, sys.stage_title, sys.system].filter(Boolean).join(" · ");
</script>

<div class="systems" class:live>
  {#if live}
    {#if itemsOf(live).length <= 12}
      <ul class="steplist">
        {#each live as sys (sys.steps![0].id)}{@render rows(sys)}{/each}
      </ul>
    {:else}
      <div class="folds">
        {#each live as sys (sys.steps![0].id)}
          {@const active = itemsOf([sys]).find(i => i.state === "running" || i.state === "undoing")}
          {@const state = active?.state || systemState(sys)}
          <details class="fold" open={!!active || ["failed", "stopped", "waiting"].includes(state)}>
            <summary><span class="sys">{label(sys)}</span><span class="state"><Dot state={dot(state)} />{stateWords(state)}</span></summary>
            {@render steps(sys)}
          </details>
        {/each}
      </div>
    {/if}
  {:else}
  {#each byPerson(shown) as who (who.n)}
  {#if who.name}<h2>{who.name}</h2>{/if}
  {#if folded(who.systems)}
    <div class="folds">
      {#each failedFirst(who.systems) as sys (sys.system)}
        {@const state = systemState(sys)}
        <details class="fold" open={["failed", "stopped", "partly", "waiting"].includes(state)}>
          <summary><span class="sys">{sys.system}</span><span class="state"><Dot state={dot(state)} />{stateWords(state)}</span></summary>
          {@render steps(sys)}
        </details>
      {/each}
    </div>
  {:else}
  {#each who.systems as sys, n (n)}
    <section class="panel" aria-label={[who.name, sys.stage_title, sys.system].filter(Boolean).join(" · ")}>
      <h3>{[sys.stage_title, sys.system].filter(Boolean).join(" · ")}</h3>
      {#if (sys.steps || []).some((s) => s.later)}{#each sys.details || [] as d, i (i)}<p class="note">{d}</p>{/each}{/if}
      {#if sys.things}
        {#each (sys.steps || []).flatMap((s) => s.items || []).filter((i) => i.message) as i (i.id)}<p class="note">{i.message}</p><Why detail={i.detail} />{/each}
        <Things sum={sys.things} label={sys.stage_title || ""} {approval} of={sys.stage} onundo={onundothings} />
      {:else}{@render steps(sys)}{/if}
    </section>
  {/each}
  {/if}
  {/each}
  {/if}
</div>

{#snippet steps(sys: TaskSystemView)}
  <ul class="steplist">{@render rows(sys)}</ul>
{/snippet}

{#snippet rows(sys: TaskSystemView)}
  {#each (sys.steps || []).filter((s) => s.on && !s.skipped) as step (step.id)}
    {@const items = step.items?.length ? step.items : [{ id: step.id, state: step.state, can_undo: false }]}
    {#if !live && step.changes && items.length > A_FEW}
      <!-- One kind of change, many times: its number first, and what did not work on top. -->
      {@const states = items.map((i) => i.state || step.state)}
      {@const worst = states.includes("failed") ? "failed" : states.find((x) => x !== "done") || "done"}
      <li class:go={worst === "done"}>
        <Slab state={slab(worst)} />
        <details class="fold what" open={worst === "failed"}>
          <summary><span class="kind">{step.title}</span><span class="note">{counted(states)}</span></summary>
          <ul class="steplist">{#each [...items].sort((x, y) => Number(failed(y, step)) - Number(failed(x, step))) as item (item.id)}{@render one(sys, step, item)}{/each}</ul>
        </details>
      </li>
    {:else}
      {#each items as item (item.id)}{@render one(sys, step, item)}{/each}
    {/if}
    {#if onundo && step.can_undo}
      <li class="undo"><Button kind="quiet" onclick={() => onundo(step.id)}>{t("Undo: {step}", { step: step.title })}</Button></li>
    {/if}
  {/each}
{/snippet}

{#snippet one(sys: TaskSystemView, step: TaskStepView, item: TaskItemView)}
  {@const state = item.state || step.state}
  <li class:go={state === "done" || (!!live && !ahead.has(item.id) && (state === "undone" || state === "read"))}>
    <Slab state={slab(state)} />
    <div class="what">
      {#if live}
        <span class="note">{label(sys)}</span>
        {#if step.later}{#each sys.details || [] as detail, i (i)}<span class="note">{detail}</span>{/each}{/if}
      {/if}
      {#if item.preview || step.title !== sys.stage_title || !item.shown}<span>{item.preview?.does || item.preview?.summary || step.title}</span>{/if}
      {#if item.message}<span class="note">{item.message}</span>{/if}
      {#each item.problems || [] as p, i (i)}<span class="note">{p}</span>{/each}
      <Why detail={item.detail} />
      {#if !live && item.preview?.rows?.length && ["done", "undone", "failed"].includes(state || "")}
        <details class="fold"><summary>{t("Before and after")}</summary><ChangeFields rows={item.preview.rows} /></details>
      {/if}
      {#if state === "pending" || state === "waiting"}
        {#if item.due}<span class="note">{t("Runs {when}", { when: local(item.due) })}</span>
        {:else if step.wait_days}<span class="note">{tn(step.wait_days, "After {n} day", "After {n} days")}</span>{/if}
      {/if}
      {#if item.shown && before(sys)}
        <!-- What a list was made from can be long: the list itself comes first. -->
        <details class="fold"><summary>{t("What it read")}</summary><Shown shown={item.shown} named={false} /></details>
      {:else if item.shown}<Shown shown={item.shown} named={item.shown.label !== sys.stage_title} />{/if}
    </div>
    {#if state && state !== "read"}<span class="state">{stateWords(state)}</span>{/if}
  </li>
{/snippet}

<style>
  .live :global(.slab.done.settle){animation-duration:90ms}
  .live :global(.slab.wait){animation:none}
  .folds > details{border-bottom:1px solid var(--ln)}
  .folds .state{margin-left:auto}
  .what > span:first-child{font-weight:500}
  .kind{font-weight:500}
  .steplist{padding-top:2px}
  .systems{display:flex;flex-direction:column;gap:16px}
  h2{margin-top:6px;font-weight:600}
  li.undo{padding-left:26px}
  .what{min-width:0;display:flex;flex-direction:column;gap:2px;overflow-wrap:anywhere}
  .sys{min-width:0;overflow-wrap:anywhere}
  .note{color:var(--t3);font-size:var(--f-2)}
  .state{color:var(--t2);white-space:nowrap}
</style>
