<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import type { TaskSystemView, UndoThings } from "../lib/types";
  import { local } from "../lib/when";
  import { A_FEW, byPerson, dot, failedFirst, lists, stateWords, systemState } from "../places/tasks";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import Shown from "./Shown.svelte";
  import Things from "./Things.svelte";

  /** What each step of a run did, system by system, with an undo for each step that allows it. */
  let { systems, onundo, onundothings, approval }: {
    systems: TaskSystemView[] | null;
    onundo?: (step: string) => void;
    /** Undoes a part of a list the run went through. */
    onundothings?: (what: UndoThings) => void;
    /** The change that waits, when the steps are read for its approval. */
    approval?: string;
  } = $props();

  // With many systems, each is one line that opens to what was done there.
  const folded = (list: TaskSystemView[]) => list.length > A_FEW && !list.some((s) => s.stage);
  /** before says a step read what a list later in the run is made from. */
  const before = (sys: TaskSystemView) => lists((systems || []).slice((systems || []).indexOf(sys) + 1)).length > 0;
  const shown = $derived((systems || []).filter((s) => !s.off && !s.left_out));
</script>

<div class="systems">
  {#each byPerson(shown) as who (who.n)}
  {#if who.name}<h2>{who.name}</h2>{/if}
  {#if folded(who.systems)}
    <div class="panel lines">
      {#each failedFirst(who.systems) as sys (sys.system)}
        {@const state = systemState(sys)}
        <details open={["failed", "stopped", "partly", "waiting"].includes(state)}>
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
        {#each (sys.steps || []).flatMap((s) => s.items || []).filter((i) => i.message) as i (i.id)}<p class="note">{i.message}</p>{/each}
        <Things sum={sys.things} label={sys.stage_title || ""} {approval} of={sys.stage} onundo={onundothings} />
      {:else}{@render steps(sys)}{/if}
    </section>
  {/each}
  {/if}
  {/each}
</div>

{#snippet steps(sys: TaskSystemView)}
      <ul>
        {#each (sys.steps || []).filter((s) => s.on && !s.skipped) as step (step.id)}
          {@const items = step.items?.length ? step.items : [{ id: step.id, state: step.state, can_undo: false }]}
          {#each items as item (item.id)}
            {@const state = item.state || step.state}
            <li>
              <div class="what">
                {#if item.preview || step.title !== sys.stage_title || !item.shown}<span>{item.preview?.does || item.preview?.summary || step.title}</span>{/if}
                {#if item.message}<span class="note">{item.message}</span>{/if}
                {#each item.problems || [] as p, i (i)}<span class="note">{p}</span>{/each}
                {#if state === "pending" || state === "waiting"}
                  {#if item.due}<span class="note">{t("Runs {when}", { when: local(item.due) })}</span>
                  {:else if step.wait_days}<span class="note">{tn(step.wait_days, "After {n} day", "After {n} days")}</span>{/if}
                {/if}
                {#if item.shown && before(sys)}
                  <!-- What a list was made from can be long: the list itself comes first. -->
                  <details><summary>{t("What it read")}</summary><Shown shown={item.shown} named={false} /></details>
                {:else if item.shown}<Shown shown={item.shown} named={item.shown.label !== sys.stage_title} />{/if}
              </div>
              {#if state && state !== "read"}<span class="state"><Dot state={dot(state)} />{stateWords(state)}</span>{/if}
            </li>
          {/each}
          {#if onundo && step.can_undo}
            <li class="undo"><Button kind="quiet" onclick={() => onundo(step.id)}>{t("Undo: {step}", { step: step.title })}</Button></li>
          {/if}
        {/each}
      </ul>
{/snippet}

<style>
  .systems{display:flex;flex-direction:column;gap:14px}
  h2{margin-top:8px;font-size:18px;font-weight:600}
  h3{font-size:17px;font-weight:600}
  ul{display:flex;flex-direction:column}
  li{display:flex;flex-wrap:wrap;align-items:flex-start;justify-content:space-between;gap:8px 20px;padding:12px 0;border-top:1px solid var(--border)}
  li.undo{justify-content:flex-start;border-top:0;padding-top:0}
  .what{flex:1 1 320px;min-width:0;display:flex;flex-direction:column;gap:4px;overflow-wrap:anywhere}
  .lines{padding-top:4px;padding-bottom:4px;gap:0}
  details + details{border-top:1px solid var(--border)}
  summary{display:flex;align-items:center;justify-content:space-between;gap:16px;min-height:52px;cursor:pointer}
  .sys{min-width:0;overflow-wrap:anywhere;font-weight:500}
  .note{color:var(--text-2);font-size:14px}
  .state{display:inline-flex;align-items:center;gap:8px;font-size:15px;white-space:nowrap}
</style>
