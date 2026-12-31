<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { get } from "../lib/api";
  import { literal, readList, readMap, unquote } from "../lib/cel";
  import { t } from "../lib/i18n";
  import { filled, itemsOf, sent } from "../lib/picked";
  import { answers } from "../lib/store.svelte";
  import { needed, once, ownId, stages, stepSystems, systemOn, where } from "../places/tasks";
  import type { Do, FindItem, TaskForm, TaskFormSystem, TaskInput, TaskSummary } from "../lib/types";
  import { placed } from "../lib/within";
  import Button from "./Button.svelte";
  import Input from "./Input.svelte";

  /**
   * A routine's "Run a task": which task, and what goes in each of its inputs. An input is a fixed
   * value, the thing that changed (for a routine that starts on a change), or an expression
   * written by hand, which is kept as it is.
   */
  let { task = $bindable(), tasks, hasItem, n }: { task: NonNullable<Do["task"]>; tasks: TaskSummary[]; hasItem: boolean; n: number } = $props();

  type Slot = { mode: "value" | "item" | "raw"; value: unknown; raw: string };
  let form = $state.raw<TaskForm>();
  let slots = $state<Record<string, Slot>>({});
  let error = $state("");
  const fixed = (key = "") => (slots[key]?.mode === "value" ? slots[key].value : undefined);
  const places = placed(() => task.id, () => form?.inputs || [], {
    get: fixed,
    set: (key, v) => {
      if (slots[key]?.mode === "value") slots[key].value = v;
    },
  });

  function read(cel: string | undefined, i: TaskInput): Slot {
    if (cel === undefined || cel === "") return { mode: "value", value: undefined, raw: "" };
    if (cel.trim() === "item") return { mode: "item", value: undefined, raw: "" };
    // A picked person or thing, as this editor writes it.
    const m = i.pick ? readMap(cel) : undefined;
    if (m && (m.person || m.id)) {
      const item: FindItem = { kind: m.person ? "person" : m.kind || i.pick!, id: m.person || m.id, title: m.title || m.person || m.id, system: m.system || undefined };
      return { mode: "value", value: item, raw: "" };
    }
    const several = i.type === "list" ? readList(cel) : undefined;
    if (several) return { mode: "value", value: several, raw: "" };
    const s = unquote(cel);
    if (s !== undefined) return { mode: "value", value: s, raw: "" };
    if (/^-?\d+(\.\d+)?$/.test(cel.trim()) && !i.pick) return { mode: "value", value: cel.trim(), raw: "" };
    if ((cel === "true" || cel === "false") && i.type === "yes_no") return { mode: "value", value: cel === "true", raw: "" };
    return { mode: "raw", value: undefined, raw: cel };
  }

  let loaded = "";
  $effect(() => {
    const id = task.id;
    if (!id || id === loaded) return;
    loaded = id;
    form = undefined;
    get<TaskForm>(`/api/tasks/${encodeURIComponent(id)}`).then(
      (f) => {
        form = f;
        slots = Object.fromEntries(f.inputs.map((i) => [i.key, read(task.input?.[i.key], i)]));
        error = "";
      },
      (e) => (error = (e as Error).message),
    );
  });

  function cel(i: TaskInput, s: Slot): string | undefined {
    if (s.mode === "item") return "item";
    if (s.mode === "raw") return s.raw || undefined;
    const v = s.value;
    if (!filled(v)) return undefined;
    if (i.pick && typeof v === "object") return literal(sent(i, v));
    if (i.type === "number") return literal(Number(v));
    if (i.type === "list") return literal(itemsOf(v));
    return literal(v);
  }

  // The steps of a person's own task that can be left out.
  const optional = $derived(form ? stages(form).filter((g) => g.optional) : []);
  const usual = (key: string) => !!form?.steps_by_system.find((s) => s.stage === key)?.stage_on;
  const on = $derived(Object.fromEntries(optional.map((g) => ["@" + g.key, task.steps?.["@" + g.key] ?? usual(g.key)])));
  function turn(key: string, v: boolean) {
    const { ["@" + key]: _, ...rest } = task.steps || {};
    const steps = v === usual(key) ? rest : { ...rest, ["@" + key]: v };
    task.steps = Object.keys(steps).length ? steps : undefined;
  }

  // A task runs on all its systems, on those of one client as they are at the time, or on the ones
  // it was made with.
  const listed = $derived([...once(tasks), ...tasks.filter((k) => k.id === task.id && !once(tasks).includes(k))]);
  const clients = $derived(answers().clients || []);
  const CLIENT = "client:";
  const choice = $derived(!task.systems?.length ? "" : task.systems.length === 1 && task.systems[0].startsWith(CLIENT) ? task.systems[0] : "kept");
  const kept = $derived(choice === "kept" && !form?.choose ? task.systems : undefined);
  const severalSystems = $derived(!!form && !ownId(task.id) && (form.choose || task.systems?.length || (clients.length > 0 && form.steps_by_system.length > 1)));

  function tick(system: string, on: boolean) {
    const systems = [...(task.systems || []).filter((s) => s !== system), ...(on ? [system] : [])];
    task.systems = systems.length ? systems : undefined;
  }

  // The steps of a person's own task that run on several systems, each with the ones it runs on.
  const several = $derived(form && ownId(task.id) ? stages(form).filter((g) => g.systems.length > 1 && (!g.optional || on["@" + g.key])) : []);
  function tickIn(sys: TaskFormSystem, v: boolean) {
    const systems = stepSystems(form!, (s) => (s.stage === sys.stage && s.system === sys.system ? v : systemOn(task.systems, form!, s)));
    task.systems = systems.length ? systems : undefined;
  }

  // The inputs are written back whenever a value changes.
  $effect(() => {
    if (!form) return;
    const input: Record<string, string> = {};
    for (const i of form.inputs) {
      const c = slots[i.key] && needed(i, on) && cel(i, slots[i.key]);
      if (c) input[i.key] = c;
    }
    if (JSON.stringify(input) !== JSON.stringify(task.input || {})) task.input = input;
  });
</script>

<div class="task">
  <div class="field">
    <label for={"task-" + n}>{t("Task")}</label>
    <select class="in" id={"task-" + n} value={task.id} onchange={(e) => { task.id = e.currentTarget.value; task.input = {}; task.steps = undefined; task.systems = undefined; task.stop_if = undefined; task.trust_answers = undefined; }}>
      {#if !task.id}<option value="">{t("Choose a task…")}</option>{/if}
      {#if task.id && !tasks.some((k) => k.id === task.id)}<option value={task.id}>{task.id}</option>{/if}
      {#each listed as k (k.id)}<option value={k.id}>{k.same && !k.several ? `${k.title} · ${where(k.systems)}` : k.title}</option>{/each}
    </select>
  </div>
  {#if error}<p class="bad">{error}</p>{/if}
  {#if form}
    {#if severalSystems}
      <div class="field">
        <label for={"on-" + n}>{t("Systems")}</label>
        <select class="in" id={"on-" + n} value={form.choose && choice === "kept" ? "" : choice} onchange={(e) => (task.systems = e.currentTarget.value ? [e.currentTarget.value] : undefined)}>
          <option value="">{form.choose ? t("The ones you tick") : t("All its systems")}</option>
          {#if kept}<option value="kept" disabled>{where(kept)}</option>{/if}
          {#if choice.startsWith(CLIENT) && !clients.some((c) => CLIENT + c.id === choice)}<option value={choice}>{t("A client that is gone")}</option>{/if}
          {#each clients as c (c.id)}<option value={CLIENT + c.id}>{c.name}</option>{/each}
        </select>
      </div>
      {#if form.choose && !choice.startsWith(CLIENT)}
        <fieldset class="mode">
          <legend>{t("On which systems?")}</legend>
          {#each form.steps_by_system as s (s.system)}<label><input type="checkbox" checked={!!task.systems?.includes(s.system)} onchange={(e) => tick(s.system, e.currentTarget.checked)} />{s.system}</label>{/each}
        </fieldset>
      {/if}
    {/if}
    {#if optional.length}
      <fieldset class="mode">
        <legend>{t("What should happen?")}</legend>
        {#each optional as g (g.key)}<label><input type="checkbox" checked={on["@" + g.key]} onchange={(e) => turn(g.key, e.currentTarget.checked)} />{g.title}</label>{/each}
      </fieldset>
    {/if}
    {#each several as g (g.key)}
      <fieldset class="mode">
        <legend>{g.title}</legend>
        {#each g.systems as s (s.system)}<label><input type="checkbox" checked={systemOn(task.systems, form, s)} onchange={(e) => tickIn(s, e.currentTarget.checked)} />{s.system}</label>{/each}
      </fieldset>
    {/each}
    {#each form.inputs.filter((i) => i.type !== "password" && needed(i, on)) as i (i.key)}
      {#if slots[i.key]}
        {#if slots[i.key].mode === "raw"}
          <div class="field">
            <span class="label">{i.label}</span>
            <code>{slots[i.key].raw}</code>
            <span class="quiet">{t("Written by hand. It is kept as it is.")}</span>
            <Button kind="quiet" onclick={() => (slots[i.key] = { mode: "value", value: undefined, raw: "" })}>{t("Use a fixed value instead")}</Button>
          </div>
        {:else}
          {#if i.pick && hasItem}
            <fieldset class="mode">
              <legend>{i.label}</legend>
              <label><input type="radio" name={`mode-${n}-${i.key}`} checked={slots[i.key].mode === "item"} onchange={() => (slots[i.key].mode = "item")} />{t("The thing that changed")}</label>
              <label><input type="radio" name={`mode-${n}-${i.key}`} checked={slots[i.key].mode === "value"} onchange={() => (slots[i.key].mode = "value")} />{t("Always the same one")}</label>
            </fieldset>
          {/if}
          {#if slots[i.key].mode === "value"}
            <Input input={i} system={task.id.startsWith("action:") ? form?.steps_by_system[0]?.system : undefined} id={`do-${n}-${i.key}`} task={task.id} place={fixed(i.within)} onchange={() => places.changed(i.key)} bind:value={slots[i.key].value} />
          {/if}
        {/if}
      {/if}
    {/each}
  {/if}
</div>

<style>
  .task{display:flex;flex-direction:column;gap:12px}
  .field{display:flex;flex-direction:column;gap:4px;align-items:flex-start;max-width:460px}
  label,.label,legend{font-weight:500}
  .mode{display:flex;flex-wrap:wrap;gap:8px 16px;margin:0;padding:0;border:0}
  .mode legend{margin-bottom:6px}
  .mode label{display:flex;align-items:center;gap:8px;font-weight:400}
  code{overflow-wrap:anywhere}
  .bad{color:var(--ba)}
</style>
