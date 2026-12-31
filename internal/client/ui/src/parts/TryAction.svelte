<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { type ApiError, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import type { Trial } from "../lib/ownactions";
  import { filled, sent } from "../lib/picked";
  import type { TaskPlan, TaskRun } from "../lib/types";
  import { changes } from "../places/changes";
  import { isOld, takeBack } from "../places/doing.svelte";
  import { follow } from "../places/follow.svelte";
  import { over } from "../places/tasks";
  import Button from "./Button.svelte";
  import ChangeLines from "./ChangeLines.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Input from "./Input.svelte";
  import RunSteps from "./RunSteps.svelte";
  import Shown from "./Shown.svelte";
  import UndoPlan from "./UndoPlan.svelte";
  import Wait from "./Wait.svelte";

  /**
   * Runs an action once before it is kept. One that only looks shows what it finds. One that changes
   * something shows the change first, and makes it after a yes; it can be taken back here.
   */
  let { what, system, values = $bindable({}), ontried, onagain }: {
    /** The action: the form it is made with, or the change it waits in. */
    what: object;
    system: string;
    /** What is filled in, kept for the next try. */
    values?: Record<string, unknown>;
    ontried: () => void;
    /** Draws this part anew. */
    onagain: () => void;
  } = $props();

  let trial = $state.raw<Trial>();
  let plan = $state.raw<TaskPlan>();
  let error = $state("");
  let busy = $state(false);
  const progress = follow((message) => (error = message));
  const revert = takeBack(progress, (message) => (error = message));
  const run = $derived(progress.run);
  const looks = $derived(!!trial && !trial.form.changes);
  const ready = $derived(!!trial && trial.form.inputs.every((i) => !i.required || filled(values[i.key]) || i.default !== undefined));

  async function doing(work: () => Promise<void>) {
    busy = true;
    error = "";
    try {
      await work();
    } catch (e) {
      error = (e as Error).message;
    }
    busy = false;
  }
  const start = async () => {
    trial = await post<Trial>("/api/own-actions/try", what);
  };
  onMount(() => void doing(start));

  /** ask sends something about the trial, and begins a new one when it was over. */
  async function ask<T>(path: string, body: object, again: boolean): Promise<T> {
    try {
      return await post<T>(`/api/own-actions/try/${trial!.id}/${path}`, body);
    } catch (e) {
      if (!again || (e as ApiError).status !== 410) throw e;
      await start();
      return post<T>(`/api/own-actions/try/${trial!.id}/${path}`, body);
    }
  }
  const check = () => doing(async () => {
    plan = undefined;
    const inputs = Object.fromEntries(trial!.form.inputs.filter((i) => filled(values[i.key])).map((i) => [i.key, sent(i, values[i.key])]));
    plan = await ask<TaskPlan>("preview", { inputs }, true);
    if (looks && !failed(plan)) ontried();
  });
  const go = () => doing(async () => {
    if (isOld(plan!)) {
      plan = undefined;
      throw new Error(t("This was worked out too long ago. Check it again."));
    }
    const brake = !!plan!.brake;
    progress.start(await ask<TaskRun>("run", { plan: plan!.id, over_brake: brake || undefined }, false));
    plan = undefined;
  });
  const failed = (p: TaskPlan) => (p.systems || []).some((s) => (s.steps || []).some((k) => k.state === "failed"));
  $effect(() => {
    if (run && over(run) && !run.failed) ontried();
  });
</script>

<div class="try">
  {#if trial && !run}
    {#each trial.form.inputs as i (i.key)}
      <Input input={i} {system} id={"try-" + i.key} onchange={() => (plan = undefined)} bind:value={values[i.key]} />
    {/each}
    {#if !plan}
      <div class="buttons">
        <Button kind="primary" disabled={busy || !ready} onclick={check}>{busy ? t("Working…") : looks ? t("Look now") : t("See what it would change")}</Button>
      </div>
    {/if}
  {/if}
  {#if plan}
    {#each plan.blocked || [] as b, i (i)}<p class="problem"><Dot state="warn" />{b}</p>{/each}
    {#if looks || failed(plan)}
      {#if failed(plan)}<RunSteps systems={plan.systems} />
      {:else}{#each plan.results || [] as r, i (i)}<Shown shown={r} named={false} />{:else}<p class="note">{t("It found nothing.")}</p>{/each}{/if}
      <div class="buttons"><Button disabled={busy} onclick={check}>{t("Look again")}</Button></div>
    {:else}
      {#if plan.brake}<p class="problem"><Dot state="warn" />{plan.brake}</p>{/if}
      <ChangeLines rows={changes(plan.systems)} label={t("What changes")} />
      <p class="note">{t("This changes {system} for real. Nothing has changed yet.", { system })}</p>
      <div class="buttons">
        <Button kind="primary" disabled={busy || !!plan.blocked?.length} onclick={go}>{busy ? t("Working…") : t("Yes, do it")}</Button>
        <Button kind="quiet" disabled={busy} onclick={() => (plan = undefined)}>{t("Not now")}</Button>
      </div>
    {/if}
  {/if}
  <Wait on={busy && !run} what={plan ? t("Changing it in {system}", { system }) : t("Asking {system}. Nothing changes yet.", { system })} kinds={["plan", "task", "call"]} />
  {#if run}
    <p class="said" role="status">
      <Dot state={run.failed ? "bad" : over(run) ? "ok" : "none"} />
      {#if run.failed}{t("It didn't work.")}{:else if run.state === "undone"}{t("It worked, and it is taken back.")}{:else if over(run)}{t("It worked.")}{:else}{t("Working…")}{/if}
    </p>
    <RunSteps systems={run.systems} live={progress.live} />
    {#if revert.asked}
      <UndoPlan undo={revert.asked.answer} />
      <div class="buttons">
        <Button disabled={revert.busy} onclick={revert.go}>{t("Yes, take it back")}</Button>
        <Button kind="quiet" disabled={revert.busy} onclick={revert.keep}>{t("Leave it")}</Button>
      </div>
    {:else if over(run)}
      <div class="buttons">
        {#if run.can_undo}<Button disabled={revert.busy} onclick={() => revert.ask()}>{t("Take back")}</Button>{/if}
        <Button onclick={onagain}>{t("Try again")}</Button>
      </div>
    {/if}
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
</div>

<style>
  .try{display:flex;flex-direction:column;gap:12px}
  .said,.problem{display:flex;align-items:center;gap:7px;font-weight:500}
  .note{font-size:var(--f-2);color:var(--t2)}
</style>
