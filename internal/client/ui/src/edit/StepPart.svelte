<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { run, runs, slotFor, sources, spot, valueAt, pathOf, type Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { t } from "../lib/i18n";
  import { answers, ask } from "../lib/store.svelte";
  import type { OwnTaskFileStep, OwnTaskIf, OwnTaskValue, TaskInput } from "../lib/types";
  import { placed } from "../lib/within";
  import { toField, toValue } from "../lib/fields";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PickStep from "../parts/PickStep.svelte";
  import Conditions from "./Conditions.svelte";
  import Lists from "./Lists.svelte";
  import ListWork from "./ListWork.svelte";
  import ModelPart from "./ModelPart.svelte";
  import Value from "./Value.svelte";

  /** One part of a step, to choose it anew. */
  let { e, step, part }: { e: Editing; step: OwnTaskFileStep; part: string } = $props();

  const edit = (f: (s: OwnTaskFileStep) => void, what?: string) => e.change((task) => {
    const s = e.stepOf(step.key, task);
    if (s) f(s);
  }, what);
  const all = $derived(sources(e.task, e.draft, step.key));
  const form = $derived(e.forms[e.formOf(step)]);
  const inBlock = $derived(!!spot(e.task, step.key)?.over.length);

  // What it runs, and where.
  let picking = $state(false);
  let error = $state("");
  const slot = $derived(e.task.systems?.[step.system || ""]);
  const others = $derived((answers().actions || []).filter((a) => !a.blocked && a.key === step.action && (a.system === slot?.name || a.connector === connector)));
  const connector = $derived(slot?.integration || (answers().actions || []).find((a) => a.system === slot?.name)?.connector);
  $effect(() => {
    if (step.action && !answers().actions) ask("actions", "/api/actions").catch(() => {});
  });
  async function pick(id: string) {
    const next = await e.form(id);
    if (!next) {
      error = t("This cannot be read right now. Try again.");
      return;
    }
    error = "";
    picking = false;
    e.change((task) => {
      run(task, e.stepOf(step.key, task)!, next);
      e.suggest(task, next);
    });
  }

  // A task that runs on several systems can leave some of them, and some of what it does, out.
  const names = $derived((step.recipe || step.every) && form ? [...new Set(form.steps_by_system.map((s) => s.system))] : []);
  const nameOf = (key: string) => e.task.systems?.[key]?.name || "";
  const on = (name: string) => !step.systems?.length || step.systems.some((k) => nameOf(k) === name);
  function where(name: string, want: boolean) {
    const now = names.filter((n) => (n === name ? want : on(n)));
    if (!now.length) return;
    e.change((task) => {
      const s = e.stepOf(step.key, task)!;
      if (now.length === names.length && !s.choices) delete s.systems;
      else s.systems = now.map((n) => slotFor(task, n));
    });
  }
  const parts = $derived((form?.steps_by_system || []).map((s) => ({ ...s, steps: s.steps.filter((st) => st.optional && !st.admin) })).filter((s) => s.steps.length && on(s.system)));
  const last = (id: string) => id.slice(id.lastIndexOf("/"));
  const choice = (system: string, id: string, usual: boolean) => Object.entries(step.choices || {}).find(([k]) => nameOf(k.slice(0, k.lastIndexOf("/"))) === system && last(k) === last(id))?.[1] ?? usual;
  function include(system: string, id: string, usual: boolean, want: boolean) {
    e.change((task) => {
      const s = e.stepOf(step.key, task)!;
      const key = slotFor(task, system) + last(id);
      const choices = { ...s.choices };
      if (want === usual) delete choices[key];
      else choices[key] = want;
      if (Object.keys(choices).length) {
        s.choices = choices;
        if ((s.recipe || s.every) && !s.systems) s.systems = names.filter(on).map((n) => slotFor(task, n));
      } else delete s.choices;
    });
  }

  // A detail, and the one that holds its thing.
  const input = $derived<TaskInput | undefined>(part.startsWith("input.") ? form?.inputs.find((i) => i.key === part.slice(6)) : undefined);
  const set = (key: string, v: OwnTaskValue | undefined, what?: string) => edit((s) => {
    const all = (s.input ??= {});
    if (v) all[key] = v;
    else delete all[key];
  }, what && `${what} ${step.key} ${key}`);
  const always = (key: string) => {
    const i = form?.inputs.find((x) => x.key === key);
    const v = step.input?.[key]?.always;
    return i && v !== undefined ? toField(i, v) : undefined;
  };
  const places = placed(() => form?.id || "", () => form?.inputs || [], {
    get: always,
    set: (key, v) => {
      const i = form?.inputs.find((x) => x.key === key);
      const now = step.input?.[key];
      if (!i || (now && now.always === undefined)) return;
      const to = v === undefined ? undefined : toValue(i, v);
      if (to !== undefined || now) set(key, to === undefined ? undefined : { always: to });
    },
  });

  const table = $derived(e.task.tables?.find((x) => x.key === step.each?.table));
  const things = $derived<Source[]>(all.filter((s) => s.from === "").map((s) => ({ ...s, path: s.path.slice(5) })));
  const conditions = $derived((step.if || []).map((c) => ({ path: pathOf(c), is: c.is, value: c.value })));
  const setIf = (list: { path: string; is: string; value?: unknown }[], what?: string) => edit((s) => {
    s.if = list.map(({ path, is, value }) => {
      const at = path ? valueAt(path) : {};
      if (at.from) at.from.take = "first";
      return { ...at, is, ...(value !== undefined ? { value } : {}) } as OwnTaskIf;
    });
    if (!s.if.length) delete s.if;
  }, what && what + " if " + step.key);
</script>

{#if error}<ErrorBox text={error} />{/if}
{#if part.startsWith("input.") && !input}
  <p class="problem"><Dot state="bad" />{t("This step cannot run here: its system is gone, or no longer offers it.")}</p>
{:else if input}
  {#if input.help}<p class="quiet">{input.help}</p>{/if}
  {#key step.key + input.key}
    <Value {e} step={step.key} {input} value={step.input?.[input.key]} {all} hidden={e.hidden(step.key, part)} place={input.within ? always(input.within) : undefined} onplace={() => void places.changed(input.key)} set={(v, what) => set(input.key, v, what)} />
  {/key}
{:else if part.startsWith("list")}
  <ListWork {e} {step} />
{:else if part !== "if" && step.ask_model}
  <ModelPart {e} {step} ask={step.ask_model} {all} />
{:else if part.startsWith("each")}
  <Lists {e} step={step.key} at={step.each} label={t("For each of")} part="each" {inBlock} onpick={(at) => edit((s) => {
    const { steps } = s.each || {};
    s.each = { ...at, ...(steps ? { steps } : {}) };
  })} />
  {#if step.each}
    {#if table?.id}<label class="check"><input type="checkbox" checked={step.each.only === "changed"} onchange={(ev) => { const only = ev.currentTarget.checked; edit((s) => { if (only) s.each!.only = "changed"; else delete s.each!.only; }); }} />{t("Only those that are new or changed since the last time")}</label>{/if}
    <div class="field" data-focus-in="each.where"><span>{t("Only some of them")}</span>
      <Conditions {e} all={things} list={(step.each.where || []).map((w) => ({ path: w.field, is: w.is, value: w.value }))} problems={(n) => e.problemsOf(step.key, "each.where." + n)}
        set={(list, what) => edit((s) => { s.each!.where = list.map(({ path, is, value }) => ({ field: path, is, ...(value !== undefined ? { value } : {}) })); if (!list.length) delete s.each!.where; }, what && what + " where " + step.key)} />
    </div>
    {#if runs(step)}<div><Button size="small" kind="quiet" onclick={() => edit((s) => delete s.each)}>{t("Do it once instead")}</Button></div>{/if}
  {/if}
{:else if part === "if"}
  <p class="quiet">{t("The step is left out when a condition is not met.")}</p>
  <div class="field" data-focus-in="if"><Conditions {e} {all} list={conditions} problems={(n) => e.problemsOf(step.key, "if." + n)} set={setIf} /></div>
{:else if picking}
  <PickStep onpick={pick} onclose={() => (picking = false)} single={inBlock || !!step.each?.steps} />
{:else}
  {#if step.system && others.length > 1}
    <label class="field"><span>{t("System")}</span>
      <select class="in" data-focus="system" value={slot?.name} onchange={(ev) => { const a = others.find((x) => x.system === ev.currentTarget.value); if (a) void pick(a.id); }}>
        {#each others as a (a.id)}<option value={a.system}>{a.system}</option>{/each}
      </select>
    </label>
  {:else if step.system}<p class="quiet">{t("No other system here can do this.")}</p>{/if}
  {#if names.length > 1}
    <fieldset class="checks"><legend>{t("Where it runs")}</legend>
      {#each names as name (name)}<label><input type="checkbox" checked={on(name)} disabled={on(name) && names.filter(on).length === 1} onchange={(ev) => where(name, ev.currentTarget.checked)} />{name}</label>{/each}
    </fieldset>
  {/if}
  {#if parts.length}
    <fieldset class="checks"><legend>{t("What it includes")}</legend>
      {#each parts as p (p.system)}{#each p.steps as st (st.id)}<label><input type="checkbox" checked={choice(p.system, st.id, st.on)} onchange={(ev) => include(p.system, st.id, st.on, ev.currentTarget.checked)} />{parts.length > 1 ? p.system + " · " : ""}{st.title}</label>{/each}{/each}
    </fieldset>
  {/if}
  <div><Button onclick={() => (picking = true)}>{t("Do something else here")}</Button></div>
  {#if !inBlock && !step.each?.steps}
    <div class="checks">
      <label><input type="checkbox" checked={!!step.optional || !!step.off} onchange={(ev) => { const yes = ev.currentTarget.checked; edit((s) => { delete s.off; if (yes) s.optional = true; else delete s.optional; }); }} />{t("Can be left out when you run it")}</label>
      {#if step.optional || step.off}<label><input type="checkbox" checked={!!step.off} onchange={(ev) => { const off = ev.currentTarget.checked; edit((s) => { if (off) s.off = true; else delete s.off; s.optional = true; }); }} />{t("Leave it out unless I turn it on")}</label>{/if}
    </div>
  {/if}
{/if}

<style>
  .field,.checks{display:flex;flex-direction:column;gap:7px;margin:0;padding:0;border:0;min-width:0}
  .field > span,legend{font-weight:500}
  legend{margin-bottom:6px}
  .checks label,.check{display:flex;align-items:center;gap:8px;cursor:pointer}
</style>
