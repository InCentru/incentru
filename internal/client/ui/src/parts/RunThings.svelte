<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy } from "svelte";
  import { get, post } from "../lib/api";
  import { t, tn, locale } from "../lib/i18n";
  import type { TaskRun, TaskUndo, UndoThings } from "../lib/types";
  import { lists, over, reached } from "../places/tasks";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  /** How far a run that goes through a list is, with what stops it, goes on with it or undoes it. */
  let { run, onrun, undo = $bindable() }: {
    run: TaskRun;
    /** Takes the run as it is after one of the buttons. */
    onrun: (run: TaskRun) => void;
    /** What is to be undone, until the person says yes. */
    undo?: UndoThings;
  } = $props();

  let error = $state("");
  let busy = $state(false);
  let stopping = $state(false);
  let gone = false;
  onDestroy(() => (gone = true));
  const path = $derived(`/api/runs/${encodeURIComponent(run.id)}`);
  const far = $derived(reached(run));
  const n = (x: number) => x.toLocaleString(locale());
  $effect(() => {
    if (!run.can_stop) stopping = false;
  });
  /** How many things the undo that is asked for is about, when the counts say it. */
  const many = $derived.by(() => {
    if (!undo) return 0;
    if (undo.things) return undo.things.length;
    const states = undo.outcome ? [undo.outcome] : ["made", "changed"];
    return lists(run.systems).filter((s) => undo!.of === "all" || s.stage === undo!.of).flatMap((s) => s.things!.counts).filter((c) => states.includes(c.state)).reduce((sum, c) => sum + c.n, 0);
  });

  async function does(what: () => Promise<TaskRun>) {
    busy = true;
    error = "";
    try {
      const got = await what();
      if (!gone) onrun(got);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function stop() {
    stopping = true;
    await does(() => post<TaskRun>(`${path}/stop`, {}));
    if (error) stopping = false;
  }
  const goOn = () => does(() => post<TaskRun>(`${path}/go-on`, {}));
  const doUndo = () => does(async () => {
    const got = await post<TaskUndo>(`${path}/undo`, undo);
    undo = undefined;
    return got.run || (await get<TaskRun>(path));
  });
</script>

{#if !over(run) && run.state !== "scheduled"}
  <div class="far" role="status">
    <progress max={far.of} value={far.done} aria-label={t("Progress")}></progress>
    <p class="quiet">{t("{n} of {of} finished", { n: n(far.done), of: n(far.of) })}</p>
  </div>
{/if}
{#if run.state === "paused"}
  <p class="problem"><Dot state="warn" /><span>{run.why || t("You stopped it. What is finished stays, and the others have not changed.")} {t("It can go on within 24 hours of its start.")}</span></p>
{/if}
{#if error}<ErrorBox text={error} />{/if}
{#if undo}
  <div class="confirm" role="group" aria-label={t("Undo")}>
    <p>{many ? tn(many, "Undo what changed for 1 thing? What can't be undone stays as it is.", "Undo what changed for {n} things? What can't be undone stays as it is.") : t("Undo what changed? What can't be undone stays as it is.")}</p>
    <div class="buttons">
      <Button onclick={() => (undo = undefined)}>{t("Keep the changes")}</Button>
      <Button kind="primary" disabled={busy} onclick={doUndo}>{t("Undo them")}</Button>
    </div>
  </div>
{/if}
<div class="buttons">
  {#if run.can_stop}<Button disabled={busy || stopping} onclick={stop}>{stopping ? t("Stopping…") : t("Stop")}</Button>{/if}
  {#if run.state === "paused"}<Button kind="primary" disabled={busy} onclick={goOn}>{t("Go on")}</Button>{/if}
  {#if run.can_undo && !undo && (over(run) || run.state === "paused")}<Button disabled={busy} onclick={() => (undo = { of: "all" })}>{t("Undo all")}</Button>{/if}
</div>

<style>
  .far{display:flex;flex-direction:column;gap:8px}
  progress{width:100%;height:8px;accent-color:var(--primary)}
  .problem{display:flex;align-items:baseline;gap:8px}
  .confirm{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border-strong);border-radius:14px;background:var(--surface-2)}
</style>
