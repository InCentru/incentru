<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { formOf, pathOf, question, suiting, valueAt, type Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { usual } from "../lib/editwords";
  import { takesAll, takesDate, toField, toValue } from "../lib/fields";
  import { t } from "../lib/i18n";
  import { sent } from "../lib/picked";
  import type { OwnTaskValue, TaskInput } from "../lib/types";
  import Input from "../parts/Input.svelte";
  import Formula from "./Formula.svelte";
  import Sources from "./Sources.svelte";

  /**
   * One value of the task and where it comes from each time: always the same, an answer, from the
   * list or an earlier step, a date counted from the day it runs, or put together from pieces.
   */
  let { e, step = "", input, value, all, hidden = false, place, onplace, set }: {
    e: Editing;
    /** The step it is a detail of; "" for a value of the result. */
    step?: string;
    input: TaskInput;
    value: OwnTaskValue | undefined;
    all: Source[];
    hidden?: boolean;
    /** What the detail that holds this one's thing is set to. */
    place?: unknown;
    /** Called once a value that is always the same is another. */
    onplace?: () => void;
    set: (v: OwnTaskValue | undefined, what?: string) => void;
  } = $props();

  const id = $props.id();
  // What a kind of value was before another was looked at, so going back brings it again.
  let chosen = $state("");
  const kind = $derived(chosen || (!value ? "" : value.always !== undefined ? "always" : value.ask ? "ask" : value.item || value.from ? "value" : value.days_ago !== undefined ? "date" : "made"));
  const here = $derived(step ? e.stepOf(step) : undefined);
  const asked = $derived(step ? suiting(e.task, e.forms, step, input, e.draft) : e.task.inputs || []);
  const q = $derived(e.task.inputs?.find((x) => x.key === value?.ask));
  const values = $derived(all.filter((s) => s.from !== "?"));
  const source = $derived(values.find((s) => s.path === pathOf(value)));
  const system = $derived(input.pick !== "person" && here?.system ? e.task.systems?.[here.system]?.name : undefined);

  // What the person picked, with its name and picture, while it is what the task has.
  let picked = $state.raw<unknown>();
  const field = $derived(picked !== undefined && JSON.stringify(sent(input, picked)) === JSON.stringify(value?.always) ? picked : toField(input, value?.always));

  function choose(to: string) {
    chosen = "";
    if (to === "") set(undefined);
    else if (to === "date") set({ days_ago: 0 });
    else if (to === "made") set({ formula: "" });
    else if (to === "ask") asks(asked[0]?.key || "");
    else {
      chosen = to;
      if (value) set(undefined);
    }
  }
  /** asks takes the answer to the question with the key, or to a new one. */
  function asks(key: string) {
    if (key) set({ ask: key });
    else {
      let made = "";
      e.change((task) => (made = question(task, input.label, input.type, input.required)), "new question");
      set({ ask: made }, "new question");
    }
  }
  function keep(v: unknown) {
    if (input.pick) picked = v;
    const to = toValue(input, v);
    chosen = "always";
    set(to === undefined ? undefined : { always: to }, "always");
    onplace?.();
  }
  function take(path: string) {
    chosen = "";
    const s = values.find((x) => x.path === path);
    const v = valueAt(path) as OwnTaskValue;
    if (v.from) v.from.take = s?.many && takesAll(input) ? "all" : "first";
    set(v);
  }
  const relabel = (label: string) => e.change((task) => { const x = task.inputs?.find((i) => i.key === q?.key); if (x) x.label = label; }, "ask " + q?.key);
  const preset = (v: unknown) => e.change((task) => {
    const x = task.inputs?.find((i) => i.key === q?.key);
    const to = toValue(input, v);
    if (x) if (to === undefined) delete x.default; else x.default = to;
  }, "preset " + q?.key);
</script>

<div class="value">
  <select class="in kind" aria-label={t("Where {detail} comes from", { detail: input.label })} value={kind} onchange={(ev) => choose(ev.currentTarget.value)}>
    {#if !input.required || !kind || usual(input)}<option value="">{usual(input) ? t("The usual: {value}", { value: usual(input) }) : input.required ? t("Choose…") : t("Leave it empty")}</option>{/if}
    {#if input.type !== "password"}<option value="always">{t("Always this")}</option>{/if}
    <option value="ask">{t("Ask me")}</option>
    {#if input.type !== "password"}
      {#if values.length || kind === "value"}<option value="value">{t("From the list or an earlier step")}</option>{/if}
      <option value="made">{t("Put together from pieces")}</option>
      {#if takesDate(input) || kind === "date"}<option value="date">{t("A date, counted from the day it runs")}</option>{/if}
    {/if}
  </select>
  {#if kind === "always"}
    <div class="plain"><Input {input} {system} {id} task={here ? formOf(e.task, here, e.draft) : undefined} {place} bind:value={() => field, keep} /></div>
  {:else if kind === "ask"}
    {#if asked.length}
      <select class="in" aria-label={t("Which question")} value={value?.ask} onchange={(ev) => asks(ev.currentTarget.value)}>
        {#each asked as x (x.key)}<option value={x.key}>{t("The same answer as “{question}”", { question: x.label })}</option>{/each}
        {#if q && !asked.includes(q)}<option value={q.key}>{t("A question of its own")}</option>{:else}<option value="">{t("A question of its own")}</option>{/if}
      </select>
    {/if}
    {#if q}
      <label class="quiet" for={id}>{t("The question")}</label>
      <input class="in" {id} maxlength="80" autocomplete="off" value={q.label} oninput={(ev) => relabel(ev.currentTarget.value)} />
      {#if input.type === "password"}<span class="quiet">{t("Passwords are never kept: the task asks each time.")}</span>
      {:else if step && !input.pick}<Input input={{ ...input, key: q.key, label: t("Filled in beforehand"), required: false, help: "", default: undefined }} id={id + "-preset"} bind:value={() => toField(input, q.default), preset} />{/if}
    {/if}
  {:else if kind === "value"}
    <Sources {e} all={values} label={t("Which value")} value={pathOf(value)} onpick={take} />
    {#if source?.many && value?.from}
      {#if takesAll(input)}
        <select class="in" aria-label={t("How many")} value={value.from.take || "first"} onchange={(ev) => { const take = ev.currentTarget.value; set({ from: { ...value!.from!, take } }); }}>
          <option value="all">{t("All of them")}</option>
          <option value="first">{t("Only the first one")}</option>
        </select>
      {:else}<span class="quiet">{t("There can be several: the first one is used.")}</span>{/if}
    {/if}
  {:else if kind === "date"}
    <label class="days"><input class="in" {id} type="number" min="0" max="3660" value={value?.days_ago ?? 0} oninput={(ev) => set({ days_ago: Math.max(0, Math.floor(Number(ev.currentTarget.value))) }, "days")} />{t("days before the day it runs")}</label>
  {:else if kind === "made" && value}
    <Formula {e} step={step || undefined} {value} {all} label={input.label} {hidden} several={input.type === "list" || input.type === "long_text"} {set} />
  {/if}
  {#if hidden && kind !== "made"}<span class="quiet">{t("AI tools do not see this value.")}</span>{/if}
</div>

<style>
  .value{display:flex;flex-direction:column;gap:10px;min-width:0}
  .kind{max-width:300px}
  .days{display:flex;align-items:center;gap:8px}
  .days .in{width:80px}
  /* The detail's name stands above already. */
  .plain :global(.field > label){position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
</style>
