<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { setMade } from "../lib/draft";
  import { t, locale } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, refreshOverview, shownSystems } from "../lib/store.svelte";
  import type { OwnTask, RoutineSummary, TaskRun, WrittenTask } from "../lib/types";
  import { when } from "../lib/when";
  import { narrow } from "../lib/clients";
  import { keeps, manages } from "../lib/target.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";
  import { dot, groups, line, listLine, over, ownId, runHref, runState, runWords } from "./tasks";

  const LATELY = 5;
  const TO_PICK = 30;
  let runs = $state.raw<TaskRun[]>([]);
  let error = $state("");
  let loaded = $state(false);
  onMount(async () => {
    refreshOverview().catch(() => {});
    get<RoutineSummary[] | null>("/api/routines").then((r) => (app.routinesOn = (r || []).filter((x) => x.on).length), () => {});
    get<TaskRun[] | null>("/api/runs").then((r) => (runs = r || []), () => {});
    if (keeps()) get<WrittenTask[] | null>("/api/written-tasks").then((w) => (written = w || []), () => {});
    try {
      await ask("tasks", "/api/tasks");
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
  });

  // The tasks an AI tool wrote, until the person saves them or says no.
  let written = $state.raw<WrittenTask[]>([]);
  async function dismiss(w: WrittenTask) {
    problem = "";
    try {
      await api("DELETE", `/api/written-tasks/${encodeURIComponent(w.id.slice("written:".length))}`);
      written = written.filter((x) => x.id !== w.id);
    } catch (e) {
      problem = (e as Error).message;
    }
  }

  // Several things done lately can become one task, in the order they were done.
  let picking = $state(false);
  let picked = $state<string[]>([]);
  let problem = $state("");
  let busy = $state(false);
  const listed = $derived(picking ? runs.filter((r) => over(r) && r.task && !r.list).slice(0, TO_PICK) : runs.slice(0, LATELY));
  async function make() {
    busy = true;
    problem = "";
    try {
      setMade(await post<OwnTask>("/api/own-tasks/from-runs", { runs: picked }));
      location.hash = to("own-task", "new");
    } catch (e) {
      problem = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  const system = $derived(app.route.arg);
  const shown = $derived(groups(narrow(answers(), system ? null : shownSystems()).tasks || [], system));
  /** The task whose systems are open to choose from. */
  let openRow = $state("");
  const none = $derived(answers().overview?.connections === 0);
  const runLine = (r: TaskRun) =>
    r.state === "scheduled" && r.at ? t("Runs {when}", { when: new Date(r.at).toLocaleString(locale()) }) : [runWords(r), listLine(r), when(r.finished || r.started)].filter(Boolean).join(" · ");
</script>

<PageHeader title={t("Tasks")} line={t("Everyday jobs in a few clicks, no AI needed. Each one shows what will change and waits for your OK.")}>{#if !system}<ClientPick />{/if}</PageHeader>

{#if error}<ErrorBox text={error} />{/if}

{#if !system && keeps()}
  <ul class="tiles">
    <li><a class="tile" href="#checkups">
      <span class="name">{t("Check-up")}</span>
      <span class="line">{t("See what to fix on a website or in a system")}</span>
      <Icon name="start" size={18} />
    </a></li>
  </ul>
{/if}
{#if none}
  <Empty icon="task" title={t("Tasks will appear here")}>
    {t("Each system you add brings its own tasks, such as turning off an account or refunding an order. Each one shows what will change before it does anything.")}
    {#snippet buttons()}{#if manages()}<Button kind="primary" size="large" href="#connect">{t("Add a system")}</Button>{/if}{/snippet}
  </Empty>
{:else}
  {#if system}
    <p class="filter">{t("Tasks for {system}", { system })} · <a href="#tasks">{t("Show all")}</a></p>
  {/if}
  {#if !system && keeps()}
    <div class="buttons">
      <Button href={to("own-task", "new")}>{t("Make a task")}</Button>
      <Button kind="quiet" href="#open-task">{t("Open a task from a file")}</Button>
    </div>
  {/if}
  {#if !system && written.length}
    <section class="group" aria-labelledby="g-written">
      <h2 id="g-written">{t("Written by your AI tool")}</h2>
      <p class="quiet">{t("Save one to run it again without an AI tool. The others go after 30 days.")}</p>
      <ul class="runs">
        {#each written as w (w.id)}
          <li class="written">
            <a href={to("task", w.id)}>
              <span class="name">{w.title}</span>
              <span class="line">{#if w.problem}<Dot state="bad" />{w.problem}{:else}{[w.ai_tool, when(w.time), line(w)].filter(Boolean).join(" · ")}{/if}</span>
            </a>
            <div class="buttons">
              <Button href={to("own-task", w.id)} label={t("Save {name}", { name: w.title })}>{t("Save")}</Button>
              <Button kind="quiet" label={t("No thanks to {name}", { name: w.title })} onclick={() => dismiss(w)}>{t("No thanks")}</Button>
            </div>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
  {#each shown as group (group.key)}
    <section class="group" aria-labelledby={"g-" + group.key}>
      <h2 id={"g-" + group.key}>{group.title}</h2>
      <ul class="tiles">
        {#each group.tasks as task (task.id)}
          <li>{#if task.on}
            <button type="button" class="tile" aria-expanded={openRow === task.id} onclick={() => (openRow = openRow === task.id ? "" : task.id)}>
              <span class="name">{task.title}</span><span class="line">{task.line}</span><Icon name="start" size={18} />
            </button>
          {:else}<a class="tile" href={task.problem ? to("own-task", ownId(task.id)) : to("task", task.id)}>
            <span class="name">{task.title}</span>
            {#if task.line}<span class="line">{#if task.problem}<Dot state="bad" />{/if}{task.line}</span>{/if}
            <Icon name="start" size={18} />
          </a>{/if}</li>
          {#if task.on && openRow === task.id}
            <li class="on">
              <p class="quiet">{t("Choose a system")}</p>
              <ul>{#each task.on as o (o.id)}<li><a href={to("task", o.id)}>{o.system}</a></li>{/each}</ul>
            </li>
          {/if}
        {/each}
      </ul>
    </section>
  {:else}
    {#if loaded && !error}<p class="quiet">{system ? t("{system} offers no tasks yet.", { system }) : t("Your systems offer no tasks yet.")}</p>{/if}
  {/each}
  {#if manages()}<p class="quiet">{t("Each system you add brings its own tasks.")} <a href="#connect">{t("Add a system")}</a></p>{/if}
  {#if answers().overview?.ai_used}<p class="quiet">{t("Your AI tool can run these tasks too, under the same approvals.")}</p>{/if}
{/if}

{#if runs.length}
  <Section id="lately" title={t("Done lately")}>
    {#if picking}<p class="quiet">{t("Tick what the task should do. It runs them in the order you did them.")}</p>{/if}
    <ul class="runs">
      {#each listed as r (r.id)}
        <li>{#if picking}
          <label class="tick">
            <input type="checkbox" value={r.id} bind:group={picked} />
            <span class="what"><span class="name">{r.title}</span><span class="line">{[r.summary, runLine(r)].filter(Boolean).join(" · ")}</span></span>
          </label>
        {:else}<a href={runHref(r)}>
          <span class="name">{r.title}</span>
          <span class="line"><Dot state={dot(runState(r))} />{runLine(r)}</span>
        </a>{/if}</li>
      {/each}
    </ul>
    {#if problem}<ErrorBox text={problem} />{/if}
    <div class="buttons">
      {#if picking}
        <Button onclick={() => { picking = false; picked = []; problem = ""; }}>{t("Cancel")}</Button>
        <Button kind="primary" disabled={busy || !picked.length} onclick={make}>{t("Make a task")}</Button>
      {:else if runs.some((r) => over(r) && r.task && !r.list)}
        <Button onclick={() => (picking = true)}>{t("Save as a task")}</Button>
      {/if}
    </div>
  </Section>
{/if}

<style>
  .filter{font-size:16px}
  .group{display:flex;flex-direction:column;gap:12px}
  h2{font-size:20px;font-weight:600}
  .tiles{display:grid;gap:12px;grid-template-columns:repeat(auto-fill,minmax(min(300px,100%),1fr))}
  .tile{position:relative;display:flex;flex-direction:column;justify-content:center;gap:4px;height:100%;min-height:76px;padding:14px 48px 14px 20px;border:1px solid var(--border);border-radius:14px;background:var(--surface);color:var(--text);text-decoration:none}
  button.tile{width:100%;font:inherit;text-align:left;cursor:pointer}
  .on{grid-column:1/-1;padding:14px 20px;border:1px solid var(--border);border-radius:14px;background:var(--surface)}
  .on ul{display:grid;gap:0 24px;grid-template-columns:repeat(auto-fill,minmax(min(220px,100%),1fr));max-height:360px;overflow-y:auto}
  .on a{display:block;padding:10px 0;overflow-wrap:anywhere}
  .tile:hover{border-color:var(--border-strong);background:var(--tile-over)}
  .tile :global(svg){position:absolute;right:18px;top:50%;translate:0 -50%;color:var(--text-2)}
  .name{font-size:17px;font-weight:500}
  .line{display:flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px}
  .runs{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .runs li + li{border-top:1px solid var(--border)}
  .runs a{display:flex;flex-direction:column;gap:2px;min-height:64px;justify-content:center;padding:12px 24px;color:var(--text);text-decoration:none}
  .written{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 16px;padding-right:20px}
  .written a{flex:1 1 280px}
  .written .buttons{padding:0 0 12px 24px}
  @media (min-width:640px){.written .buttons{padding:0}}
  .tick{display:flex;align-items:center;gap:16px;min-height:64px;padding:12px 24px;cursor:pointer}
  .tick:hover{background:var(--tile-over)}
  .what{display:flex;flex-direction:column;gap:2px;min-width:0}
  .runs a:hover{background:var(--tile-over)}
</style>
