<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script module lang="ts">
  // The tasks that were given the suggested rules once: a person who takes them out does not get them again.
  const filled = new WeakMap<object, string>();
</script>

<script lang="ts">
  import { amount, isShare, MOST, OF, rule, uncovered, type Kind } from "../lib/brake";
  import { t } from "../lib/i18n";
  import type { Do, StopRule, TaskBrake } from "../lib/types";
  import Button from "./Button.svelte";
  import LastRuns from "./LastRuns.svelte";

  /** When a routine's task stops because it would change too much, next to what its last runs did. */
  let { task = $bindable(), brake, through, scheduled, fresh, n }: {
    task: NonNullable<Do["task"]>;
    brake: TaskBrake;
    /** The task goes through a list, so a rule can be about a part of it. */
    through: boolean;
    /** The routine runs on a schedule, when nobody looks first. */
    scheduled: boolean;
    /** The task was not in the routine before, so the suggested rules can be filled in. */
    fresh: boolean;
    n: number;
  } = $props();

  const rules = $derived(task.stop_if || []);
  const open = $derived(scheduled ? uncovered(brake.takes_away, task.stop_if, brake.rules, through) : []);
  const isSuggested = $derived(rules.length > 0 && JSON.stringify(rules) === JSON.stringify(brake.suggested));
  const shown = $derived(rules.length > 0 || brake.rules.length > 0 || (scheduled && brake.takes_away.length > 0));

  const copy = (list: StopRule[]): StopRule[] => list.map((r) => rule(amount(r), isShare(r), r.of));
  $effect(() => {
    if (!fresh || !open.length || rules.length || !brake.suggested.length || filled.get(task) === task.id) return;
    filled.set(task, task.id);
    task.stop_if = copy(brake.suggested);
  });

  const set = (i: number, r: StopRule) => (task.stop_if = rules.map((x, k) => (k === i ? r : x)));
  function remove(i: number) {
    const left = rules.filter((_, k) => k !== i);
    task.stop_if = left.length ? left : undefined;
  }
  const add = () => (task.stop_if = [...rules, rule(undefined, false, open[0])]);
  const number = (v: string) => (v.trim() === "" ? undefined : Number(v));
</script>

{#if shown}
  <div class="brake" role="group" aria-labelledby={"brake-" + n}>
    <strong id={"brake-" + n}>{t("When it is too much")}</strong>
    <p class="quiet">{t("Over a number here the task changes nothing and asks you.")}</p>
    {#if rules.length}
      <ul>
        {#each rules as r, i (i)}
          <li>
            <span>{t("Stop when more than")}</span>
            <input class="in number" type="number" inputmode="numeric" min={isShare(r) ? 1 : 0} max={isShare(r) ? 100 : undefined} step="1" aria-label={t("How many")}
              value={amount(r) ?? ""} oninput={(e) => set(i, rule(number(e.currentTarget.value), isShare(r), r.of))} />
            {#if through || isShare(r)}
              <select class="in" aria-label={t("A number or a part of the list")} value={isShare(r) ? "share" : "number"} onchange={(e) => set(i, rule(amount(r), e.currentTarget.value === "share", r.of))}>
                <option value="number">{t("in all")}</option>
                <option value="share">{t("percent of the list")}</option>
              </select>
            {/if}
            <select class="in of" aria-label={t("Which changes count")} value={r.of || ""} onchange={(e) => set(i, rule(amount(r), isShare(r), e.currentTarget.value as Kind | ""))}>
              {#each OF as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}
            </select>
            <Button kind="quiet" label={t("Remove this rule")} onclick={() => remove(i)}>{t("Remove")}</Button>
          </li>
        {/each}
      </ul>
      {#if isSuggested}<p class="quiet">{brake.runs.length ? t("Suggested from what the last runs were to change. Change them if you know better.") : t("Suggested, because the task has not run yet. Change them if you know better.")}</p>{/if}
      {#if brake.rules.length}<p class="quiet">{t("These are used here instead of the task's own.")}</p>{/if}
    {:else if brake.rules.length}
      <ul>{#each brake.rules as r, i (i)}<li>{r.words}</li>{/each}</ul>
    {/if}
    <div class="buttons">
      {#if rules.length}
        {#if rules.length < MOST}<Button onclick={add}>{t("Add a rule")}</Button>{/if}
      {:else if brake.rules.length}
        <Button onclick={() => (task.stop_if = copy(brake.rules))}>{t("Use other numbers here")}</Button>
      {/if}
      {#if !rules.length && open.length && brake.suggested.length}
        <Button onclick={() => (task.stop_if = copy(brake.suggested))}>{t("Use the suggested numbers")}</Button>
      {/if}
      {#if !rules.length && !brake.rules.length}<Button onclick={add}>{t("Add a rule")}</Button>{/if}
    </div>
    {#if brake.runs.length}
      <details class="fold">
        <summary>{t("What its last runs were to change")}</summary>
        <LastRuns runs={brake.runs} />
      </details>
    {/if}
  </div>
{/if}

<style>
  .brake{display:flex;flex-direction:column;gap:8px}
  strong{font-weight:500}
  ul{display:flex;flex-direction:column;gap:6px}
  li{display:flex;flex-wrap:wrap;align-items:center;gap:6px 8px}
  .in{width:auto;min-width:0}
  .number{max-width:90px}
</style>
