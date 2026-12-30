<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /**
   * The answers to a task that stopped because it would change more than it may: what its last
   * runs did, reading the list again, leaving it, or doing it anyway.
   */
  import type { ApprovalDetail } from "../lib/approvals";
  import { onDestroy } from "svelte";
  import { get, post } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { sure } from "../lib/sure.svelte";
  import { approvalsOnly } from "../lib/target.svelte";
  import type { RoutineRun } from "../lib/types";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import LastRuns from "./LastRuns.svelte";

  let { of, busy = false, may, onanswer, onread }: {
    of: ApprovalDetail;
    busy?: boolean;
    /** The person's yes counts. */
    may: boolean;
    onanswer: (choice: "approve" | "reject") => void;
    /** The list was read again, and another request may wait now. */
    onread: () => void;
  } = $props();

  // The things it would make or change now.
  const all = $derived((of.lists || []).reduce((sum, l) => sum + l.counts.filter((c) => c.state === "will_make" || c.state === "will_change").reduce((k, c) => k + c.n, 0), 0));

  let reading = $state(false);
  let error = $state("");
  let read = $state("");
  let gone = false;
  onDestroy(() => (gone = true));
  async function again() {
    reading = true;
    error = "";
    try {
      let run = await post<RoutineRun>(`/api/routines/${encodeURIComponent(of.routine_id || "")}/run`);
      // It reads in the background, and what it asks is there only once it is done.
      for (const until = Date.now() + 120_000; run?.state === "running" && !gone && Date.now() < until; ) {
        await new Promise((next) => setTimeout(next, 500));
        run = await get<RoutineRun>(`/api/routine-runs/${encodeURIComponent(run.id)}`);
      }
      if (gone) return;
      read = run?.headline || t("The list was read again.");
      onread();
    } catch (e) {
      error = (e as Error).message;
    }
    reading = false;
  }
  async function anyway() {
    const text = all
      ? tn(all, "Do it anyway? This makes {n} change.", "Do it anyway? This makes {n} changes.")
      : t("Do it anyway? {why}", { why: of.stopped || "" });
    if (await sure(text, t("Do it anyway"))) onanswer("approve");
  }
</script>

<LastRuns runs={of.runs} />

{#if error}<ErrorBox text={error} />{/if}
<p class="quiet" aria-live="polite" hidden={!read}>{read}</p>
<div class="buttons">
  {#if of.routine_id && !approvalsOnly()}<Button kind="primary" disabled={busy || reading} onclick={again}>{reading ? t("Reading…") : t("Read the list again")}</Button>{/if}
  <Button disabled={busy || reading} onclick={() => onanswer("reject")}>{t("Leave it this time")}</Button>
  {#if may}<Button kind="quiet" disabled={busy || reading} onclick={anyway}>{t("Do it anyway")}</Button>{/if}
</div>
