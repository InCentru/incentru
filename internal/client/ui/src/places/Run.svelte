<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, post } from "../lib/api";
  import { t, tn, locale } from "../lib/i18n";
  import { setMade } from "../lib/draft";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import type { OwnTask, UndoThings } from "../lib/types";
  import { when } from "../lib/when";
  import { keeps } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import LeftOut from "../parts/LeftOut.svelte";
  import MadePasswords from "../parts/MadePasswords.svelte";
  import { takeBack } from "./doing.svelte";
  import { follow } from "./follow.svelte";
  import RunSteps from "../parts/RunSteps.svelte";
  import RunThings from "../parts/RunThings.svelte";
  import Shown from "../parts/Shown.svelte";
  import UndoLeft from "../parts/UndoLeft.svelte";
  import UndoPlan from "../parts/UndoPlan.svelte";
  import Welcome from "../parts/Welcome.svelte";
  import { dot, foundAfter, lists, over, ownId, runState, runWords, wentWrong } from "./tasks";
  import Wait from "../parts/Wait.svelte";

  const id = app.route.arg || "";
  const path = `/api/runs/${encodeURIComponent(id)}`;
  const progress = follow(message => error = message);
  const run = $derived(progress.run);
  let error = $state("");
  let busy = $state(false);
  const revert = takeBack(progress, (message) => (error = message));
  let undoThings = $state.raw<UndoThings>();
  const goesThrough = $derived(!!run && lists(run.systems).length > 0);
  /** What did not work, over everything else on the page. */
  const wrong = $derived(run && !progress.working ? wentWrong(run.systems) : []);
  onMount(() => progress.open(path));
  $effect(() => {
    if (run) app.title = run.title;
  });
  const at = (iso?: string) => (iso ? new Date(iso).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" }) : "");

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
      await progress.open(path);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>


{#if run}
  <PageHeader title={run.title} />
  {#if !progress.working && run.summary}<p class="key">{run.summary}</p>{/if}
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
  <LeftOut of={run} />
  {#if wrong.length}
    <section class="wrong" aria-labelledby="wrong">
      <h2 id="wrong">{t("What went wrong")}</h2>
      <ul>
        {#each wrong.slice(0, 5) as w, i (i)}<li><Dot state="bad" /><span>{w.does} <span class="quiet">{[w.system, w.why].filter(Boolean).join(" · ")}</span></span></li>{/each}
      </ul>
      {#if wrong.length > 5}<p class="quiet">{tn(wrong.length - 5, "and {n} more", "and {n} more")}</p>{/if}
    </section>
  {/if}
  {#if goesThrough}<RunThings {run} bind:undo={undoThings} onrun={progress.start} />{/if}
  <span class="sr" role="status">{progress.speech}</span>
  <RunSteps live={progress.live} systems={run.systems} onundo={!progress.working && run.can_undo && !goesThrough ? (s) => revert.ask([s]) : undefined}
    onundothings={over(run) || run.state === "paused" ? (what) => (undoThings = what) : undefined} />
  <!-- A task made of steps shows what each step found with the step. -->
  {#each /^(own|written):/.test(run.task || "") ? [] : foundAfter(run) as r, i (i)}<section class="panel"><Shown shown={r} /></section>{/each}

  {#if run.welcome}<Welcome welcome={run.welcome} id={run.id} />{/if}

  {#if revert.asked && run.state !== "undoing"}
    <div class="confirm" role="group" aria-label={t("Undo")}>
      <UndoPlan undo={revert.asked.answer} />
      <div class="buttons">
        <Button onclick={revert.keep}>{t("Keep the changes")}</Button>
        <Button kind="primary" disabled={revert.busy} onclick={revert.go}>{t("Undo them")}</Button>
      </div>
    </div>
  {/if}
  <!-- The steps above already say which were undone: only what was not is repeated here. -->
  <UndoLeft undone={revert.done} />

  {#if !progress.working}
    <div class="buttons">
      {#if run.can_undo && !revert.asked && !goesThrough}<Button disabled={revert.busy} onclick={() => revert.ask()}>{t("Undo all")}</Button>{/if}
      {#if run.state === "scheduled" || run.state === "asked"}<Button disabled={busy} onclick={cancel}>{t("Don't run it")}</Button>{/if}
      {#if run.task}<Button href={"#task/" + encodeURIComponent(run.task)}>{t("Run it again")}</Button>{/if}
      {#if run.task?.startsWith("written:") && keeps()}<Button href={to("own-task", run.task)}>{t("Save it as your task")}</Button>
      {:else if run.task && over(run) && !ownId(run.task) && keeps()}<Button disabled={busy} onclick={keep}>{t("Save as a task")}</Button>{/if}
    </div>
  {/if}
{:else if error}
  <PageHeader title={t("This run is not here")} line={t("Runs are kept for 30 days.")} />
  <ErrorBox text={error} />
{/if}

<Wait on={!run && !error} what={t("Reading what this task did")} />

<style>
  .key{max-width:760px;font-size:var(--f-k);font-weight:500;line-height:1.35;letter-spacing:-.005em;text-wrap:balance}
  .wrong{display:flex;flex-direction:column;gap:8px;max-width:760px;padding:12px 14px;border-radius:8px;background:var(--wa-w)}
  .wrong h2{font-weight:500}
  .wrong li{display:flex;align-items:baseline;gap:8px;overflow-wrap:anywhere}
  .facts{display:flex;flex-wrap:wrap;gap:8px 32px}
  .facts div{display:flex;flex-direction:column}
  dt{color:var(--t3);font-size:var(--f-2)}
  dd{display:flex;align-items:center;gap:6px}
</style>
