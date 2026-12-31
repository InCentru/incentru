<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { addAsk, addRun, itemOf, keyOf, lists, MOST_DEEP, MOST_STEPS, MOST_TABLES, count, newList, put, spot, type Where } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { itemOfList, LIST_WORK } from "../lib/editwords";
  import { t } from "../lib/i18n";
  import { modelsOf } from "../lib/models";
  import { answers, ask } from "../lib/store.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PickStep from "../parts/PickStep.svelte";
  import { announce } from "./say.svelte";

  /** What can happen next: something a system does, or something with a list. */
  let { e, where }: { e: Editing; where: Where } = $props();

  const inBlock = $derived(!!where.block || !!where.outcome || (!!where.after && !!spot(e.task, where.after)?.over.length));
  const deep = $derived.by(() => {
    const at = where.block || where.outcome?.of || where.after;
    return at ? (spot(e.task, at)?.over.length || 0) + (where.after ? 0 : 1) : 0;
  });
  const full = $derived(count(e.task) >= MOST_STEPS);
  let error = $state("");

  function show(key: string, part: string) {
    announce(t("Added"));
    e.choose(key, part);
  }
  async function pick(id: string) {
    const form = await e.form(id);
    if (!form) {
      error = t("This cannot be read right now. Try again.");
      return;
    }
    // The thing each step of the block gets, which a new outcome of a comparison does not have yet.
    const item = where.outcome ? itemOfList(e, { step: where.outcome.of, list: where.outcome.list }) : where.block ? itemOf(e.task, e.draft, spot(e.task, where.block)?.step.each?.steps?.[0]?.key || where.block) || e.draft?.steps[where.block]?.item : where.after ? itemOf(e.task, e.draft, where.after) : undefined;
    let key = "";
    e.change((task) => {
      key = addRun(task, form, e.forms, where, item);
      e.suggest(task, form);
    });
    const first = form.inputs.find((i) => i.required && !e.stepOf(key)?.input?.[i.key]) || form.inputs.find((i) => i.required);
    show(key, first ? "input." + first.key : "run");
  }
  /** near puts the new step where it goes, and gives the lists it can use there, the nearest first. */
  function add(make: (all: ReturnType<typeof lists>) => Parameters<typeof put>[1], part: string) {
    let key = "";
    e.change((task) => {
      key = put(task, {}, where);
      const all = lists(task, e.draft, key).filter((l) => !inBlock || !l.at.table);
      Object.assign(spot(task, key)!.step, make(all));
    });
    show(key, part);
  }
  // Read again each time: a model may have been connected since.
  onMount(() => void ask("actions", "/api/actions").catch(() => {}));
  const model = $derived(modelsOf(answers().actions)[0]);
  function question() {
    let key = "";
    e.change((task) => (key = addAsk(task, model.system, model.connector, where)));
    show(key, "ask_model");
  }
  const each = () => add((all) => ({ each: { ...all.at(-1)?.at, steps: [] } }), "each");
  const work = (what: string) => add((all) => ({ list: newList(what, what === "compare" || what === "lookup" ? all : [...all].reverse()) }), what === "compare" ? "list.first" : "list.of");
  function table() {
    let key = "";
    e.change((task) => {
      const tables = (task.tables ??= []);
      const label = t("List {n}", { n: tables.length + 1 });
      const taken = tables.map((x) => x.key);
      const steps: string[] = [];
      for (let n = 1; n <= MOST_STEPS + 1; n++) if (spot(task, "s" + n)) steps.push("s" + n);
      key = keyOf(label, [...taken, ...steps]);
      tables.push({ key, label, columns: [] });
    });
    show(key, "label");
  }
</script>

{#if error}<ErrorBox text={error} />{/if}
{#if full}<p class="quiet">{t("A task has at most {n} steps.", { n: MOST_STEPS })}</p>{:else}
  <ul class="lines one">
    {#if !inBlock && (e.task.tables?.length || 0) < MOST_TABLES}<li><button type="button" class="whole" onclick={table}><span>{t("Read a list first")}</span><span class="line">{t("From a system, or you give its rows")}</span></button></li>{/if}
    {#if deep < MOST_DEEP}<li><button type="button" class="whole" onclick={each}><span>{t("Do something for each of a list")}</span><span class="line">{t("With steps of its own")}</span></button></li>{/if}
    {#if model}<li><button type="button" class="whole" onclick={question}><span>{t("Ask a model")}</span><span class="line">{t("To choose, to find details in a text, or to write a draft")}</span></button></li>{/if}
  </ul>
  <details class="fold">
    <summary>{t("Work on a list")}</summary>
    <ul class="lines one">
      {#each LIST_WORK as [what, title, line] (what)}<li><button type="button" class="whole" onclick={() => work(what)}><span>{t(title)}</span><span class="line">{t(line)}</span></button></li>{/each}
    </ul>
  </details>
  <PickStep onpick={pick} single={inBlock} />
{/if}

<style>
  .line{color:var(--t3);font-size:var(--f-2)}
</style>
