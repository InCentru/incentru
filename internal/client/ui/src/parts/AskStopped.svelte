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
  import { post } from "../lib/api";
  import { locale, t, tn } from "../lib/i18n";
  import { sure } from "../lib/sure.svelte";
  import { approvalsOnly } from "../lib/target.svelte";
  import type { RoutineRun } from "../lib/types";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  let { of, busy = false, may, onanswer, onread }: {
    of: ApprovalDetail;
    busy?: boolean;
    /** The person's yes counts. */
    may: boolean;
    onanswer: (choice: "approve" | "reject") => void;
    /** The list was read again, and another request may wait now. */
    onread: () => void;
  } = $props();

  const n = (x: number) => x.toLocaleString(locale());
  const at = (iso: string) => new Date(iso).toLocaleString(locale(), { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  // The things it would make or change now.
  const all = $derived((of.lists || []).reduce((sum, l) => sum + l.counts.filter((c) => c.state === "will_make" || c.state === "will_change").reduce((k, c) => k + c.n, 0), 0));

  const SHOWN = 7;
  const runs = $derived((of.runs || []).slice(0, SHOWN));

  let reading = $state(false);
  let error = $state("");
  let read = $state("");
  async function again() {
    reading = true;
    error = "";
    try {
      const run = await post<RoutineRun>(`/api/routines/${encodeURIComponent(of.routine_id || "")}/run`);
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

{#if runs.length}
  <div class="scroll">
    <table class="t stack">
      <caption class="sr">{t("What its last runs were to change")}</caption>
      <thead><tr><th>{t("When")}</th><th class="n">{t("Added")}</th><th class="n">{t("Changed")}</th><th class="n">{t("Turned off")}</th><th class="n">{t("Removed")}</th><th class="n">{t("In the list")}</th></tr></thead>
      <tbody>
        {#each runs as r (r.at)}
          <tr>
            <td data-label={t("When")}><span>{at(r.at)}</span></td>
            <td class="n" data-label={t("Added")}><span>{n(r.made)}</span></td>
            <td class="n" data-label={t("Changed")}><span>{n(r.changed)}</span></td>
            <td class="n" data-label={t("Turned off")}><span>{n(r.turned_off)}</span></td>
            <td class="n" data-label={t("Removed")}><span>{n(r.removed)}</span></td>
            <td class="n" data-label={t("In the list")}><span>{n(r.read)}</span></td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

{#if error}<ErrorBox text={error} />{/if}
<p class="quiet" aria-live="polite" hidden={!read}>{read}</p>
<div class="buttons">
  {#if of.routine_id && !approvalsOnly()}<Button kind="primary" disabled={busy || reading} onclick={again}>{reading ? t("Reading…") : t("Read the list again")}</Button>{/if}
  <Button disabled={busy || reading} onclick={() => onanswer("reject")}>{t("Leave it this time")}</Button>
  {#if may}<Button kind="quiet" disabled={busy || reading} onclick={anyway}>{t("Do it anyway")}</Button>{/if}
</div>

<style>
  .t{width:100%;border-collapse:collapse;border-top:1px solid var(--ln)}
  @media (min-width:641px){.n{text-align:right}}
</style>
