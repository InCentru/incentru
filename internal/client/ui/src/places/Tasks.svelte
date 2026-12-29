<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { setMade } from "../lib/draft";
  import { t, tn, locale } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, refreshOverview, shownSystems, waitingNow } from "../lib/store.svelte";
  import type { OwnTask, RoutineSummary, TaskRun, WrittenTask } from "../lib/types";
  import { when } from "../lib/when";
  import { narrow } from "../lib/clients";
  import { isTheirs, keeps, manages, onServer } from "../lib/target.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import OfferCard from "../parts/OfferCard.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";
  import StartHere from "../parts/StartHere.svelte";
  import Strip from "../parts/Strip.svelte";
  import { unfinished } from "./waiting";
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
    ask("connections", "/api/connections").catch(() => {});
    if (isTheirs()) ask("offer", "/api/ai-job-offer").catch(() => {});
    try {
      await ask("tasks", "/api/tasks");
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
    if (manages() && !onServer()) get<{ connections: boolean }>("/api/demo").then((d) => (demo = d.connections), () => {});
    performance.mark("tasks");
  });
  const waiting = $derived(waitingNow());
  // The systems of the made-up company are here.
  let demo = $state(false);
  const offer = $derived(narrow(answers(), shownSystems()).offer);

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

<PageHeader title={t("Tasks")}>
  {#if !system}
    <ClientPick />
    {#if keeps()}
      <Button kind="quiet" href="#open-task">{t("Open a task from a file")}</Button>
      <Button href={to("own-task", "new")}>{t("Make a task")}</Button>
      {#if !onServer() && !none}<Button kind="primary" href="#script">{t("Start from a script")}</Button>{/if}
    {/if}
  {/if}
</PageHeader>

{#if waiting && !system}
  <Strip>
    <strong>{tn(waiting, "{n} thing waits for you.", "{n} things wait for you.")}</strong>
    {#snippet buttons()}<a class="look" href="#approvals">{t("Look")}</a>{/snippet}
  </Strip>
{/if}
{#if demo && !system}
  <Strip state="none" role="note">
    {t("Example Org is an invented company on this computer. Nothing in it is real.")}
    {#snippet buttons()}<a class="look" href="#start">{t("Look after my own systems")}</a>{/snippet}
  </Strip>
{/if}
{#if error}<ErrorBox text={error} />{/if}

{#if !system && keeps() && !none}
  <ul class="lines one">
    <li><a class="whole tile" href="#checkups">
      <span class="name">{t("Check-up")}</span>
      <span class="line">{t("See what to fix on a website or in a system")}</span>
      <Icon name="chevron" />
    </a></li>
    <li><a class="whole tile" href="#copy">
      <span class="name">{t("Copy safely")}</span>
      <span class="line">{t("Text for any AI chat, email or forum, without names")}</span>
      <Icon name="chevron" />
    </a></li>
  </ul>
{/if}
{#if !system && !demo && unfinished(answers()) && manages() && !onServer()}<p class="quiet"><a href="#start">{t("Finish setup")}</a></p>{/if}
{#if none && manages() && !system}
  <StartHere />
{:else if none}
  <Empty icon="task" title={t("Tasks will appear here")}>
    {t("Each system you add brings its own tasks, such as turning off an account or refunding an order. Each one shows what will change before it does anything.")}
    {#snippet buttons()}{#if keeps() && !onServer()}<Button kind="primary" href="#script">{t("Start from a script")}</Button>{/if}{#if manages()}<Button href="#connect">{t("Add a system")}</Button>{/if}{/snippet}
  </Empty>
{:else}
  {#if system}
    <p class="filter">{t("Tasks for {system}", { system })} · <a href="#tasks">{t("Show all")}</a></p>
  {/if}
  {#if !system && offer}{#key offer.key}<OfferCard from={offer} />{/key}{/if}
  {#if !system && written.length}
    <section class="group" aria-labelledby="g-written">
      <h2 id="g-written">{t("Written by your AI tool")}</h2>
      <p class="quiet">{t("Save one to run it again without an AI tool. The others go after 30 days.")}</p>
      <ul class="runs lines one">
        {#each written as w (w.id)}
          <li class="written">
            <a class="whole" href={to("task", w.id)}>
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
      <ul class="lines one">
        {#each group.tasks as task (task.id)}
          <li>{#if task.on}
            <button type="button" class="whole tile" aria-expanded={openRow === task.id} onclick={() => (openRow = openRow === task.id ? "" : task.id)}>
              <span class="name">{task.title}</span><span class="line">{task.line}</span><Icon name="chevron" />
            </button>
          {:else}<a class="whole tile" href={task.problem ? to("own-task", ownId(task.id)) : to("task", task.id)}>
            <span class="name">{task.title}</span>
            {#if task.line}<span class="line">{#if task.problem}<Dot state="bad" />{/if}{task.line}</span>{/if}
            <Icon name="chevron" />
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
  <p class="quiet">{t("Everyday jobs in a few clicks, no AI needed. Each one shows what will change and waits for your OK.")}</p>
  {#if answers().overview?.ai_used}<p class="quiet">{t("Your AI tool can run these tasks too, under the same approvals.")}</p>{/if}
{/if}

{#if runs.length}
  <Section id="lately" title={t("Done lately")}>
    {#if picking}<p class="quiet">{t("Tick what the task should do. It runs them in the order you did them.")}</p>{/if}
    <ul class="runs lines one">
      {#each listed as r (r.id)}
        <li>{#if picking}
          <label class="whole tick">
            <input type="checkbox" value={r.id} bind:group={picked} />
            <span class="what"><span class="name">{r.title}</span><span class="line">{[r.summary, runLine(r)].filter(Boolean).join(" · ")}</span></span>
          </label>
        {:else}<a class="whole" href={runHref(r)}>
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
  .look{color:var(--acl);font-weight:500;text-decoration:none}
  .look:hover{text-decoration:underline}
  .group{display:flex;flex-direction:column;gap:6px}
  .on{display:block;padding-block:8px 10px}
  .on ul{display:grid;gap:0 16px;grid-template-columns:repeat(auto-fill,minmax(min(220px,100%),1fr));max-height:300px;margin-top:4px;overflow-y:auto}
  .on a{display:block;padding:5px 0;overflow-wrap:anywhere}
  .tile :global(svg){width:14px;height:14px;margin-left:auto;color:var(--t3)}
  .name{flex:0 1 340px;min-width:0;font-weight:500;overflow-wrap:anywhere}
  .line{flex:1 1 240px;display:flex;align-items:center;gap:7px;min-width:0;color:var(--t2)}
  .written a{flex:1 1 280px}
  .written .buttons{padding:5px var(--gut)}
  .what{display:contents}
</style>
