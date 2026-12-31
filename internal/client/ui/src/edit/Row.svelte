<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { canMove, move, remove, spot } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import type { Word } from "../lib/editwords";
  import { t } from "../lib/i18n";
  import { announce } from "./say.svelte";
  import Slab from "../parts/Slab.svelte";
  import Sentence from "./Sentence.svelte";

  /** One line of the task: its slab, what it does, and how much there is. */
  let { e, step, text, parts, before, count = "", unread = "", first, title }: {
    e: Editing;
    /** The key of the step or table; "" for a line about the task itself. */
    step: string;
    text: string;
    parts: Record<string, Word>;
    /** The conditions of the step. */
    before?: Word[];
    count?: string;
    /** Why there is no number, when the list could not be read. */
    unread?: string;
    /** The part that opens when the line is chosen. */
    first: string;
    /** What the line is, for who does not see it. */
    title: string;
  } = $props();

  const on = $derived(e.chosen?.step === step && (step !== "" || e.chosen.part === first));
  const wrong = $derived(e.problemsOf(step, step ? undefined : first));
  const warning = $derived(wrong[0] || (step ? e.warningsOf(step)[0] : undefined));
  let row = $state<HTMLElement>();

  function keys(ev: KeyboardEvent) {
    if (!step || e.readOnly || !spot(e.task, step)) return;
    const by = ev.key === "ArrowUp" ? -1 : ev.key === "ArrowDown" ? 1 : 0;
    if (ev.altKey && by) {
      ev.preventDefault();
      if (!canMove(e.task, step, by)) return;
      const part = (ev.target as HTMLElement).dataset.part;
      e.change((task) => move(task, step, by));
      announce(by < 0 ? t("Moved up") : t("Moved down"));
      setTimeout(() => document.querySelector<HTMLElement>(`[data-step="${step}"] [data-part="${part}"]`)?.focus());
    } else if (ev.key === "Delete") {
      ev.preventDefault();
      const all = [...document.querySelectorAll<HTMLElement>("[data-step]")];
      const next = all[all.indexOf(row!) - 1]?.dataset.step ?? "";
      e.close();
      e.change((task) => remove(task, step));
      announce(t("Taken out. Undo brings it back."));
      setTimeout(() => document.querySelector<HTMLElement>(next ? `[data-step="${next}"] button` : "[data-add]")?.focus());
    }
  }
</script>

<!-- The holes in the sentence are the buttons; a press anywhere else on the line opens its first part. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<div class={["es", on && "on", e.marked.includes(step) && step && "marked"]} role="group" aria-label={title} data-step={step} bind:this={row} onkeydown={keys} onclick={() => e.choose(step, first)}>
  <Slab state={on ? "run" : wrong.length ? "wait" : "done"} />
  <span class="says">{#if before?.length}<span class="quiet">{t("Only if")}{" "}</span>{#each before as w, i (i)}{#if i}{t(" and ")}{/if}<Sentence {e} {step} text={"{w}"} parts={{ w }} />{/each}<span class="quiet">{": "}</span>{/if}<Sentence {e} {step} {text} {parts} /></span>
  <span class="count">{count}</span>
  {#if warning}<span class="wrong">{warning.says}</span>{:else if unread}<span class="unread">{unread}</span>{/if}
</div>

<style>
  .es{display:grid;grid-template-columns:24px minmax(0,1fr) auto;gap:0 12px;align-items:center;min-height:42px;padding:5px 10px 5px 8px;border-radius:7px;cursor:pointer;transition:background .12s}
  .es:hover{background:var(--hov)}
  .es.on{background:var(--sel)}
  .marked{box-shadow:inset 2px 0 var(--ac)}
  .says{line-height:1.6;min-width:0;overflow-wrap:anywhere}
  .count{color:var(--t3);font-size:var(--f-2);font-variant-numeric:tabular-nums;text-align:right}
  @media (pointer:coarse){.says{line-height:2.2}}
  @media (max-width:560px){.count{grid-column:2;text-align:left}}
  .wrong,.unread{grid-column:2 / -1;padding-bottom:3px;font-size:var(--f-2)}
  .wrong{color:var(--wa)}
  .unread{color:var(--t3);overflow-wrap:anywhere}
</style>
