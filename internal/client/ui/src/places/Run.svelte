<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { t, locale } from "../lib/i18n";
  import { setMade } from "../lib/draft";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import type { OwnTask, TaskRun, TaskUndo, UndoThings } from "../lib/types";
  import { when } from "../lib/when";
  import { keeps } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import MadePasswords from "../parts/MadePasswords.svelte";
  import RunSteps from "../parts/RunSteps.svelte";
  import RunThings from "../parts/RunThings.svelte";
  import Shown from "../parts/Shown.svelte";
  import UndoLeft from "../parts/UndoLeft.svelte";
  import UndoPlan from "../parts/UndoPlan.svelte";
  import Welcome from "../parts/Welcome.svelte";
  import { dot, foundAfter, lists, over, ownId, runState, runWords } from "./tasks";

  const id = app.route.arg || "";
  const path = `/api/runs/${encodeURIComponent(id)}`;
  let run = $state.raw<TaskRun>();
  let error = $state("");
  let busy = $state(false);
  let undo = $state.raw<{ steps: string[]; answer: TaskUndo }>();
  let undone = $state.raw<TaskUndo>();
  let undoThings = $state.raw<UndoThings>();
  const goesThrough = $derived(!!run && lists(run.systems).length > 0);
  let timer: ReturnType<typeof setTimeout> | undefined;

  async function read() {
    try {
      run = await get<TaskRun>(path);
      app.title = run.title;
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
    follow();
  }
  function follow() {
    clearTimeout(timer);
    if (run && !over(run) && run.state !== "scheduled") timer = setTimeout(read, ["waiting", "paused", "asked"].includes(run.state) ? 5000 : 1500);
  }
  onMount(read);
  onDestroy(() => clearTimeout(timer));

  const at = (iso?: string) => (iso ? new Date(iso).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" }) : "");

  async function askUndo(steps: string[] = []) {
    busy = true;
    try {
      undo = { steps, answer: await post<TaskUndo>(`${path}/undo`, { steps, preview: true }) };
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function doUndo() {
    if (!undo) return;
    busy = true;
    try {
      undone = await post<TaskUndo>(`${path}/undo`, { steps: undo.steps });
      run = undone.run;
      undo = undefined;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function keep() {
    busy = true;
    try {
      setMade(await post<OwnTask>("/api/own-tasks/from-runs", { runs: [id] }));
      location.hash = to("own-task", "new");
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function cancel() {
    busy = true;
    try {
      await api("DELETE", path);
      toast(t("It won't run."));
      await read();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<a class="back" href="#tasks"><Icon name="back" size={18} />{t("All tasks")}</a>

{#if run}
  <PageHeader title={run.title} line={run.summary} />
  <dl class="facts">
    <div><dt>{t("State")}</dt><dd><Dot state={dot(runState(run))} />{runWords(run)}</dd></div>
    <div><dt>{t("Started by")}</dt><dd>{run.by}</dd></div>
    {#if run.state === "scheduled" && run.at}<div><dt>{t("Runs on")}</dt><dd>{at(run.at)}</dd></div>{/if}
    {#if run.started}<div><dt>{t("Started")}</dt><dd>{at(run.started)} · {when(run.started)}</dd></div>{/if}
    {#if run.finished}<div><dt>{t("Finished")}</dt><dd>{at(run.finished)}</dd></div>{/if}
  </dl>
  {#if run.late}<p class="quiet">{t("It started later than planned, because incentru wasn't running at the time.")}</p>{/if}
  {#if run.waits_for}<p class="quiet">{t("It starts after an OK from: {who}.", { who: run.waits_for })}</p>{/if}
  {#if run.why && !goesThrough}<p class="quiet">{run.why}</p>{/if}
  {#if error}<ErrorBox text={error} />{/if}

  {#if run.passwords && run.state !== "undone"}<MadePasswords {run} />{/if}
  {#each run.cut || [] as c, i (i)}<p class="problem"><Dot state="warn" />{c}</p>{/each}
  {#if goesThrough}<RunThings {run} bind:undo={undoThings} onrun={(r) => { run = r; follow(); }} />{/if}
  <RunSteps systems={run.systems} onundo={run.can_undo && !goesThrough ? (s) => askUndo([s]) : undefined}
    onundothings={over(run) || run.state === "paused" ? (what) => (undoThings = what) : undefined} />
  <!-- A task made of steps shows what each step found with the step. -->
  {#each /^(own|written):/.test(run.task || "") ? [] : foundAfter(run) as r, i (i)}<section class="panel"><Shown shown={r} /></section>{/each}

  {#if run.welcome}<Welcome welcome={run.welcome} id={run.id} />{/if}

  {#if undo}
    <div class="confirm" role="group" aria-label={t("Undo")}>
      <UndoPlan undo={undo.answer} />
      <div class="buttons">
        <Button onclick={() => (undo = undefined)}>{t("Keep the changes")}</Button>
        <Button kind="primary" disabled={busy} onclick={doUndo}>{t("Undo them")}</Button>
      </div>
    </div>
  {/if}
  <!-- The steps above already say which were undone: only what was not is repeated here. -->
  <UndoLeft {undone} />

  <div class="buttons">
    {#if run.can_undo && !undo && !goesThrough}<Button disabled={busy} onclick={() => askUndo()}>{t("Undo all")}</Button>{/if}
    {#if run.state === "scheduled" || run.state === "asked"}<Button disabled={busy} onclick={cancel}>{t("Don't run it")}</Button>{/if}
    {#if run.task}<Button href={"#task/" + encodeURIComponent(run.task)}>{t("Run it again")}</Button>{/if}
    {#if run.task?.startsWith("written:") && keeps()}<Button href={to("own-task", run.task)}>{t("Save it as your task")}</Button>
    {:else if run.task && over(run) && !ownId(run.task) && keeps()}<Button disabled={busy} onclick={keep}>{t("Save as a task")}</Button>{/if}
  </div>
{:else if error}
  <PageHeader title={t("This run is not here")} line={t("Runs are kept for 30 days.")} />
  <ErrorBox text={error} />
{/if}

<style>
  .problem{display:flex;align-items:center;gap:8px;color:var(--text-2);font-size:14px}
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  .facts{display:grid;gap:10px 32px;grid-template-columns:repeat(auto-fill,minmax(min(220px,100%),1fr));margin:0}
  .facts div{display:flex;flex-direction:column;gap:2px}
  dt{color:var(--text-2);font-size:14px}
  dd{display:flex;align-items:center;gap:8px;margin:0}
  .confirm{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border-strong);border-radius:14px;background:var(--surface-2)}
</style>
