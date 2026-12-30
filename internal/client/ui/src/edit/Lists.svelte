<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { atKey, lists, walk } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { listName, stepName } from "../lib/editwords";
  import { t } from "../lib/i18n";
  import type { OwnTaskListAt } from "../lib/types";

  /** A choice of the lists a step can work on: tables, and what earlier steps give. */
  let { e, step, at, label, part, inBlock = false, onpick }: {
    e: Editing;
    step: string;
    at: OwnTaskListAt | undefined;
    label: string;
    /** The part of the step it is, to go to from its sentence. */
    part: string;
    inBlock?: boolean;
    onpick: (at: OwnTaskListAt) => void;
  } = $props();

  const id = $props.id();
  const all = $derived(lists(e.task, e.draft, step).filter((l) => !inBlock || !l.at.table));
  const options = $derived.by(() => {
    const steps = new Map<string, number>();
    walk(e.task, (s) => steps.set(s.key, steps.size + 1));
    const named = all.map((l) => {
      const name = listName(e, l.at);
      const from = stepName(e, l.from);
      return { key: atKey(l.at), n: steps.get(l.from), name: l.at.table || e.stepOf(l.from)?.list || name === from ? name : `${name} · ${from}` };
    });
    // Two lists with the same name are told apart by the number of their step.
    return named.map((l) => ({ key: l.key, name: l.n && named.some((x) => x !== l && x.name === l.name) ? t("{list} · Step {n}", { list: l.name, n: l.n }) : l.name }));
  });
  const now = $derived(atKey(at));
</script>

<div class="field">
  <label for={id}>{label}</label>
  <select class="in" {id} data-focus={part} value={now} onchange={(ev) => { const l = all.find((x) => atKey(x.at) === ev.currentTarget.value); if (l) onpick(l.at); }}>
    {#if !all.some((l) => atKey(l.at) === now)}<option value={now}>{listName(e, at) || t("Choose…")}</option>{/if}
    {#each options as l (l.key)}<option value={l.key}>{l.name}</option>{/each}
  </select>
  {#if !all.length}<span class="quiet">{t("No list is read before this. Read one first, or let an earlier step find it.")}</span>{/if}
</div>

<style>
  .field{display:flex;flex-direction:column;gap:4px}
  label{font-weight:500}
</style>
