<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /**
   * A task that stopped because it would change more than it may: how that compares with its last
   * runs, then reading the list again, leaving it, changing the brake or doing it anyway.
   */
  import type { ApprovalDetail } from "../lib/approvals";
  import { onDestroy } from "svelte";
  import { get, post } from "../lib/api";
  import { allWords } from "../lib/brake";
  import { locale, t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { sure } from "../lib/sure.svelte";
  import { approvalsOnly, keeps } from "../lib/target.svelte";
  import type { RoutineRun, TaskPlan } from "../lib/types";
  import { planOf } from "../places/doing.svelte";
  import { count } from "../places/tasks";
  import Button from "./Button.svelte";
  import ChangeBrake from "./ChangeBrake.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import RunChart from "./RunChart.svelte";
  import Wait from "./Wait.svelte";

  let { of, busy = false, may, onanswer, onread }: {
    of: ApprovalDetail;
    busy?: boolean;
    /** The person's yes counts. */
    may: boolean;
    onanswer: (choice: "approve" | "reject") => void;
    /** The routine ran again, and another request may wait now. */
    onread: () => void;
  } = $props();

  const now = $derived(of.runs?.[0]?.stopped ? of.runs[0] : undefined);
  const earlier = $derived(now ? of.runs!.slice(1) : of.runs || []);
  const last = $derived(earlier.find((r) => !r.stopped && r.read));
  // The things it would make or change now.
  const all = $derived((of.lists || []).reduce((sum, l) => sum + l.counts.filter((c) => c.state === "will_make" || c.state === "will_change").reduce((k, c) => k + c.n, 0), 0));
  const n = (x: number) => x.toLocaleString(locale());

  let working = $state<"" | "read" | "run">("");
  let error = $state("");
  let said = $state("");
  /** The list was read again, so the routine can run on it. */
  let ready = $state(false);
  let changing = $state(false);
  let gone = false;
  onDestroy(() => (gone = true));
  const path = $derived(`/api/routines/${encodeURIComponent(of.routine_id || "")}`);

  async function doing(what: "read" | "run", f: () => Promise<void>) {
    working = what;
    error = "";
    try {
      await f();
    } catch (e) {
      error = (e as Error).message;
    }
    working = "";
  }
  /** again looks at what the routine would do now, and changes nothing. */
  const again = () => doing("read", async () => {
    ready = false;
    said = "";
    const plan = await planOf(await post<TaskPlan>(`${path}/check`, {}), () => {}, () => gone);
    if (!plan) return;
    if (plan.brake) said = t("The list was read again, and it is still too much. {why}", { why: plan.brake });
    else if (plan.blocked?.length) said = plan.blocked.join(" ");
    else {
      said = plan.changes ? t("The list was read again, and it is under the brake now. {what}", { what: plan.summary || count(plan) }) : t("The list was read again, and nothing needs to change.");
      ready = true;
    }
  });
  const run = () => doing("run", async () => {
    let r = await post<RoutineRun>(`${path}/run`);
    // It runs in the background, and what it asks is there only once it is done.
    for (const until = Date.now() + 120_000; r?.state === "running" && !gone && Date.now() < until; ) {
      await new Promise((next) => setTimeout(next, 500));
      r = await get<RoutineRun>(`/api/routine-runs/${encodeURIComponent(r.id)}`);
    }
    if (gone) return;
    ready = false;
    said = r?.headline || "";
    onread();
    // A routine that asks before it changes anything has a new question now.
    if (r?.state === "waiting" && r.approval_id) location.hash = to("approvals", r.approval_id);
  });
  async function anyway() {
    const text = all
      ? tn(all, "Do it anyway? This makes {n} change.", "Do it anyway? This makes {n} changes.")
      : t("Do it anyway? {why}", { why: of.stopped || "" });
    if (await sure(text, t("Do it anyway"))) onanswer("approve");
  }
  function changed(saved: boolean) {
    changing = false;
    if (saved) said = t("The brake is changed. Read the list again to see what it does now.");
    if (saved) ready = false;
  }
</script>

{#if now?.stopped}
  <RunChart over={now.stopped} {earlier} />
  {#if now.read}
    <p class="fact"><strong>{n(now.read)}</strong><span>{tn(now.read, "row in the list.", "rows in the list.")} {last ? t("The run before had {n}.", { n: n(last.read) }) : ""}</span></p>
  {/if}
{/if}

{#if error}<ErrorBox text={error} />{/if}
<p class="said" role="status" hidden={!said}>{said}</p>
{#if changing && of.routine_id && of.stopped_task}<ChangeBrake routine={of.routine_id} task={of.stopped_task} onclose={changed} />
{:else}
  <div class="buttons">
    {#if of.routine_id && !approvalsOnly()}
      {#if ready || working === "run"}<Button kind="primary" disabled={busy || !!working} onclick={run}>{working ? t("Running…") : t("Run it now")}</Button>
      {:else}<Button kind="primary" disabled={busy || !!working} onclick={again}>{working ? t("Reading…") : t("Read the list again")}</Button>{/if}
    {/if}
    <Button disabled={busy || !!working} onclick={() => onanswer("reject")}>{t("Leave it this time")}</Button>
    {#if of.routine_id && of.stopped_task && keeps() && !approvalsOnly()}<Button disabled={busy || !!working} onclick={() => (changing = true)}>{t("Change the brake")}</Button>{/if}
    {#if may && !ready}<Button kind="quiet" disabled={busy || !!working} onclick={anyway}>{now?.stopped ? allWords(now.stopped) : t("Do it anyway")}</Button>{/if}
  </div>
  <Wait on={!!working} what={working === "run" ? t("Running it now") : t("Reading the list again. Nothing changes yet.")} kinds={["plan", "task", "list"]} />
{/if}

<style>
  .fact{display:flex;gap:10px;max-width:344px;padding-top:10px;border-top:1px solid var(--ln);color:var(--t2)}
  .fact strong{min-width:44px;color:var(--t1);font-size:var(--f-t);font-weight:600;font-variant-numeric:tabular-nums}
  .said{font-weight:500}
</style>
