<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick } from "svelte";
  import { api, get, post } from "../lib/api";
  import { saveText } from "../lib/copies";
  import { takeMade, takeSteps } from "../lib/draft";
  import { t } from "../lib/i18n";
  import { addStep, askFacts, blank, missing, MOST_STEPS, move, remove, toModel, toTask, type Lost, type Model } from "../lib/owntask";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import { readFrom, type Place } from "../lib/source";
  import type { OwnTask, OwnTaskFile, OwnTaskLook, OwnTaskShared, TaskForm } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Slab from "../parts/Slab.svelte";
  import PickStep from "../parts/PickStep.svelte";
  import SourcePick from "../parts/SourcePick.svelte";
  import StepDetail from "../parts/StepDetail.svelte";
  import StepEach from "../parts/StepEach.svelte";
  import TaskLook from "../parts/TaskLook.svelte";

  const arg = app.route.arg || "";
  /** The task an AI tool wrote that this one is made of, or "". */
  const written = arg.startsWith("written:") ? arg.slice(8) : "";
  const id = arg === "new" || written ? "" : arg;
  const path = `/api/own-tasks/${encodeURIComponent(id)}`;
  let own = $state.raw<OwnTask>();
  let model = $state<Model>();
  /** A task of version 2: it is shown in words and kept as it is, with the name and description a person gives it. */
  let whole = $state.raw<OwnTask>();
  /** The same task and its words, once a table of it is read from somewhere else. */
  let moved = $state.raw<{ task: OwnTaskFile; look: OwnTaskLook }>();
  /** The task of the person that a written one is a newer version of. */
  let over = $state.raw<OwnTask["over"]>();
  let name = $state("");
  let description = $state("");
  let error = $state("");
  let busy = $state(false);
  let picking = $state(false);
  let lost = $state.raw<Lost[]>([]);
  let deleting = $state(false);
  let shared = $state.raw<OwnTaskShared>();
  let saved = $state("");
  let shareBox = $state<HTMLElement>();
  $effect(() => {
    if (model) askFacts(model);
  });

  onMount(async () => {
    try {
      if (id) own = await get<OwnTask>(path);
      const start = own || (written ? await get<OwnTask>(`/api/written-tasks/${encodeURIComponent(written)}`) : takeMade());
      if (!start) {
        const made = blank();
        for (const f of takeSteps()) addStep(made, await get<TaskForm>(`/api/tasks/${encodeURIComponent(f)}`));
        model = made;
        picking = !made.steps.length;
        return;
      }
      over = start.over;
      if (start.look) {
        name = start.task.name;
        description = start.task.description || "";
        whole = start;
        return;
      }
      const forms: Record<string, TaskForm | undefined> = {};
      await Promise.all([...new Set(start.forms)].map(async (f) => {
        forms[f] = await get<TaskForm>(`/api/tasks/${encodeURIComponent(f)}`).catch(() => undefined);
      }));
      const m = toModel(start, forms);
      model = m;
      saved = id ? JSON.stringify(toTask(m)) : "";
    } catch (e) {
      error = (e as Error).message;
    }
  });

  const readOnly = $derived(!!own?.file);
  const changed = $derived(whole ? !!written || !!moved || name !== whole.task.name || description !== (whole.task.description || "") : !!model && JSON.stringify(toTask(model)) !== saved);
  const problem = $derived.by(() => {
    if (whole) return name.trim() ? "" : t("Give the task a name.");
    const m = model && missing(model);
    switch (m?.what) {
      case "name": return t("Give the task a name.");
      case "steps": return t("Add at least one step.");
      case "label": return t("Write each question.");
      case "questions": return t("A task can ask at most 12 questions.");
      case "gone": return t("Step {n} cannot run here: remove it, or add its system again.", { n: m.step });
      case "systems": return t("Choose where step {n} runs.", { n: m.step });
      case "each": return t("Step {n}: choose what it goes through.", { n: m.step });
      case "where": return t("Step {n}: fill in each condition.", { n: m.step });
      case "item": return t("Step {n}: take at least one detail from each one.", { n: m.step });
      case "detail": return t("Step {n}: say where {detail} comes from.", { n: m.step, detail: m.label });
    }
    return "";
  });

  async function pick(form: string) {
    if (!model) return;
    busy = true;
    error = "";
    try {
      const f = await get<TaskForm>(`/api/tasks/${encodeURIComponent(form)}`);
      addStep(model, f);
      picking = false;
      await tick();
      document.getElementById("step-" + model.steps.length)?.focus();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  /** save keeps the task as one of the person's own; place is the id of the one whose place it takes. */
  async function save(place = "") {
    if (!model && !whole || problem) return;
    busy = true;
    error = "";
    try {
      const k = await post<OwnTask>("/api/own-tasks", { id: place || id, written, task: whole ? { ...(moved || whole).task, name, description } : toTask($state.snapshot(model) as Model) });
      toast(t("Saved."));
      location.hash = to(place ? "beside" : "task", "own:" + k.id);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  /** source has a table read from another place; the page says so before it is saved. */
  function source(key: string, place: Place, names: Record<string, string>, title: string) {
    const now = moved || { task: whole!.task, look: whole!.look! };
    const task = readFrom(now.task, key, place, names);
    const at = now.task.tables!.findIndex((x) => x.key === key);
    const kept = (now.task.inputs || []).map((i) => !!task.inputs?.some((x) => x.key === i.key));
    moved = {
      task,
      look: {
        ...now.look,
        questions: now.look.questions.filter((_, i) => kept[i] !== false),
        tables: now.look.tables?.map((x, i) => (i === at ? { label: x.label, columns: x.columns, from: t("{action} in {system}", { action: title, system: place.name }) } : x)),
      },
    };
  }
  /** The name of the system that a table is read from, as it is here. */
  function systemOf(key = ""): string {
    return (moved || whole)?.task.systems?.[key]?.name || whole?.look?.systems.find((x) => x.key === key)?.chosen || "";
  }
  async function share() {
    busy = true;
    error = "";
    try {
      shared = await post<OwnTaskShared>(path + "/share", {});
      await tick();
      shareBox?.focus({ preventScroll: true });
      shareBox?.scrollIntoView({ block: "nearest" });
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  function saveShared() {
    if (!shared) return;
    saveText(shared.name, shared.text, "application/json");
    toast(t("Saved in Downloads: {name}", { name: shared.name }));
    shared = undefined;
  }
  async function drop() {
    busy = true;
    try {
      await api("DELETE", path);
      toast(t("{name} is deleted.", { name: own?.task.name || "" }));
      location.hash = "#tasks";
    } catch (e) {
      error = (e as Error).message;
      deleting = false;
    } finally {
      busy = false;
    }
  }
</script>

{#snippet saves(same: boolean)}
  {#if over}
    <Button kind="primary" disabled={busy || !!problem} onclick={() => save(over?.id)}>{t("Save over {name}", { name: over.name })}</Button>
    <Button disabled={busy || !!problem} onclick={() => save()}>{t("Save as another task")}</Button>
  {:else}
    <Button kind="primary" disabled={busy || !!problem || same} onclick={() => save()}>{t("Save")}</Button>
  {/if}
{/snippet}


{#if model || whole}
  <PageHeader back={id || written ? { href: id ? to("task", "own:" + id) : to("task", arg), label: t("Back") } : undefined} title={id ? own?.task.name || t("Your task") : t("New task")}
    line={readOnly ? t("This task is written in a file on this computer. Change it there.") : t("Put together what your systems can do, step after step. Nothing runs until you run it.")} />

  {#if id}
    <div class="buttons">
      {#if !own?.problem}<Button disabled={busy || (changed && !readOnly)} onclick={share}>{t("Save to a file")}</Button>{/if}
      {#if !readOnly}<Button kind="quiet" onclick={() => (deleting = true)}>{t("Delete")}</Button>{/if}
      {#if changed && !readOnly && !own?.problem}<span class="quiet">{t("Save your changes before you save it to a file.")}</span>{/if}
    </div>
    {#if own?.problem}<p class="problem"><Dot state="bad" />{own.problem}</p>{/if}
    {#if deleting}
      <div class="confirm" role="group" aria-label={t("Delete")}>
        <p>{t("Delete {name}? What it did stays in Activity.", { name: own?.task.name || "" })}</p>
        <div class="buttons"><Button onclick={() => (deleting = false)}>{t("Keep it")}</Button><Button kind="primary" disabled={busy} onclick={drop}>{t("Delete it")}</Button></div>
      </div>
    {/if}
    {#if shared}
      <section class="confirm" tabindex="-1" bind:this={shareBox} aria-labelledby="share">
        <h2 id="share">{t("This is all the file will hold")}</h2>
        <p>{t("Anyone you give it to can add this task and run it on their own systems. It names none of your systems and holds no passwords.")}</p>
        {#if shared.asked.length}<p>{t("These hold something of yours, so whoever opens the file is asked for them: {details}.", { details: shared.asked.join(", ") })}</p>{/if}
        {#if shared.reworded}<p>{t("Names and addresses in the task's texts are replaced.")}</p>{/if}
        <TaskLook look={shared.look} />
        <div class="buttons"><Button onclick={() => (shared = undefined)}>{t("Cancel")}</Button><Button kind="primary" onclick={saveShared}>{t("Save the file")}</Button></div>
      </section>
    {/if}
  {/if}

  {#if error}<ErrorBox text={error} />{/if}

  {#if whole?.look}
    <fieldset class="editor" disabled={readOnly}>
      <div class="panel">
        <label class="name" for="name">{t("Name")}</label>
        <input class="in" id="name" maxlength="60" autocomplete="off" bind:value={name} />
        <label class="name" for="about">{t("Description")}<span class="tag">{" · "}{t("optional")}</span></label>
        <input class="in" id="about" maxlength="300" autocomplete="off" bind:value={description} />
      </div>
      <section class="panel" aria-labelledby="what">
        <h2 id="what">{t("What it does")}</h2>
        <TaskLook look={moved?.look || whole.look} />
        <p class="quiet">{t("Its steps work things out, so they cannot be changed here. Save the task to a file to change them.")}</p>
      </section>
      {#if !readOnly && whole.task.tables?.length}
        <section class="panel" aria-labelledby="reads">
          <h2 id="reads">{t("Where its rows come from")}</h2>
          {#each (moved || whole).task.tables || [] as table, i (table.key)}
            <SourcePick {table} words={(moved?.look || whole.look).tables?.[i]?.from} system={systemOf(table.from?.system)} onuse={(place, names, title) => source(table.key, place, names, title)} />
          {/each}
        </section>
      {/if}
      {#if !readOnly}
        <div class="buttons">
          {@render saves(!changed)}
          {#if problem}<span class="quiet">{problem}</span>{/if}
        </div>
      {/if}
    </fieldset>
  {:else if model}
  <fieldset class="editor" disabled={readOnly}>
    <div class="panel">
      <label class="name" for="name">{t("Name")}</label>
      <input class="in" id="name" maxlength="60" autocomplete="off" bind:value={model.name} placeholder={t("Such as Friday clean-up")} />
      <label class="name" for="about">{t("Description")}<span class="tag">{" · "}{t("optional")}</span></label>
      <input class="in" id="about" maxlength="300" autocomplete="off" bind:value={model.description} />
    </div>

    {#if lost.length}
      <div class="panel" role="status">
        {#each lost as l, i (i)}<p class="problem"><Dot state="warn" />{l.label
          ? t("{detail} in “{step}” came from a step that no longer runs before it. Choose again where it comes from.", { detail: l.label, step: l.step })
          : t("What “{step}” goes through came from a step that no longer runs before it. Choose it again.", { step: l.step })}</p>{/each}
      </div>
    {/if}

    {#each model.steps as step, n (step.key)}
      <section class="panel" aria-labelledby={"step-" + (n + 1)}>
        <div class="step-head">
          <h2 id={"step-" + (n + 1)} tabindex="-1"><Slab state={step.form ? "done" : "wait"} /><span class="n">{n + 1}</span>{step.form?.title || step.base?.action || step.base?.task || step.base?.recipe}</h2>
          <div class="buttons">
            <Button kind="quiet" disabled={n === 0} onclick={() => (lost = move(model!, n, -1))}>{t("Move up")}</Button>
            <Button kind="quiet" disabled={n === model.steps.length - 1} onclick={() => (lost = move(model!, n, 1))}>{t("Move down")}</Button>
            <Button kind="quiet" onclick={() => (lost = remove(model!, n))}>{t("Remove")}</Button>
          </div>
        </div>
        {#if step.form}
          {@const names = Object.keys(step.systems)}
          {@const inputs = step.form.inputs}
          {@const parts = step.form.steps_by_system.map((s) => ({ ...s, steps: s.steps.filter((st) => st.optional && !st.admin) })).filter((s) => s.steps.length && step.systems[s.system])}
          <p class="quiet">{names.length === 1 ? names[0] + " · " : ""}{step.form.changes ? t("Makes a change") : t("Only looks")}</p>
          {#if names.length > 1}
            <fieldset class="checks">
              <legend>{t("Where it runs")}</legend>
              {#each names as name (name)}<label><input type="checkbox" bind:checked={step.systems[name]} />{name}</label>{/each}
            </fieldset>
          {/if}
          <StepEach bind:model {n} />
          {#each inputs.filter((i) => !i.more || i.required) as input (input.key)}<StepDetail bind:model {n} {input} />{/each}
          {#if inputs.some((i) => i.more && !i.required)}
            <details class="fold more" open={inputs.some((i) => i.more && !i.required && step.details[i.key])}>
              <summary>{t("More options")}</summary>
              <div class="inner">{#each inputs.filter((i) => i.more && !i.required) as input (input.key)}<StepDetail bind:model {n} {input} />{/each}</div>
            </details>
          {/if}
          {#if parts.length}
            <fieldset class="checks">
              <legend>{t("What it includes")}</legend>
              {#each parts as p (p.system)}{#each p.steps as st (st.id)}
                <label><input type="checkbox" bind:checked={step.choices[st.id]} />{parts.length > 1 ? p.system + " · " : ""}{st.title}</label>
              {/each}{/each}
            </fieldset>
          {/if}
        {:else}
          <p class="problem"><Dot state="bad" />{t("This step cannot run here: its system is gone, or no longer offers it.")}</p>
        {/if}
        <div class="checks">
          <label><input type="checkbox" bind:checked={step.optional} onchange={() => (step.off = false)} />{t("Can be left out when you run it")}</label>
          {#if step.optional}<label><input type="checkbox" bind:checked={step.off} />{t("Leave it out unless I turn it on")}</label>{/if}
        </div>
      </section>
    {/each}

    {#if !readOnly}
      {#if picking}
        <section class="panel" aria-labelledby="add">
          <h2 id="add">{model.steps.length ? t("What should happen next?") : t("What should happen first?")}</h2>
          <PickStep onpick={pick} onclose={model.steps.length ? () => (picking = false) : undefined} />
        </section>
      {:else if model.steps.length < MOST_STEPS}
        <div class="buttons"><Button onclick={() => (picking = true)}>{t("Add a step")}</Button></div>
      {/if}
      <div class="buttons">
        {@render saves(!!id && !changed)}
        {#if problem}<span class="quiet">{problem}</span>{/if}
      </div>
    {/if}
  </fieldset>
  {/if}
{:else if error}
  <PageHeader title={t("This task is not here")} line={t("It may have been deleted.")} />
  <ErrorBox text={error} />
{/if}

<style>
  #name{max-width:560px}
  .editor{display:flex;flex-direction:column;gap:20px;margin:0;padding:0;border:0;min-width:0}
  .editor:disabled{opacity:.75}
  h2{display:flex;align-items:center;gap:9px}
  h2:focus{outline:none}
  .n{color:var(--t3);font-weight:400}
  .name{font-weight:500}
  .tag{color:var(--t2);font-weight:400}
  .step-head{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px 12px}
  .checks{display:flex;flex-direction:column;gap:7px;margin:0;padding:0;border:0}
  .checks legend{margin-bottom:6px;font-weight:500}
  .checks label{display:flex;align-items:center;gap:8px;cursor:pointer}
  .more .inner{display:flex;flex-direction:column;gap:12px;padding-top:6px}
  .confirm:focus{outline:none}
</style>
