<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // One change that waits for a person's OK: what it does, the values now and after, why it was
  // asked for, and Approve or Decline. Compact, it shows one line and a Review button.
  import { approvalsOnly } from "../lib/target.svelte";
  import { kept, yours } from "../lib/own";
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { decide, forWhom, minutesLeft, sentence, who, type Approval, type ApprovalDetail } from "../lib/approvals";
  import { t, tn, locale } from "../lib/i18n";
  import { split } from "../places/changes";
  import Dot from "./Dot.svelte";
  import Button from "./Button.svelte";
  import ChangeFields from "./ChangeFields.svelte";
  import { toast } from "../lib/store.svelte";

  let { change, compact = false, ondone }: { change: Approval; compact?: boolean; ondone?: () => void } = $props();

  let detail = $state.raw<ApprovalDetail>();
  let declining = $state(false);
  let reason = $state("");
  let busy = $state(false);
  let result = $state("");
  let open = $state(false);
  const SHOWN = 3;

  onMount(() => {
    if (!compact && !change.stopped) load();
  });
  async function load() {
    try {
      detail = await get<ApprovalDetail>("/api/approvals/" + encodeURIComponent(change.id));
    } catch {
      /* the summary line is enough to decide on */
    }
  }

  const clock = (iso: string) => new Date(iso).toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit" });
  const name = $derived(who(change));
  const left = $derived(minutesLeft(change.expires));
  const shown = $derived(detail || change);
  const fields = $derived(split(detail?.preview?.rows));
  const read = $derived(fields.read);
  const why = $derived(detail?.why || change.why || "");
  const warnings = $derived([...new Set([detail?.preview, ...(detail?.steps || [])].flatMap((p) => (p?.warnings || []).map((w) => w.value || "")))]);
  const undo = $derived(detail?.preview?.undo_how || "");

  async function choose(choice: "approve" | "reject") {
    busy = true;
    try {
      const [r] = await decide([change.id], choice, choice === "reject" ? reason : "");
      if (r && !r.error) {
        if (choice === "approve")
          result = change.routine
            ? t("Approved. The routine goes ahead now.")
            : change.tool === "add_action" ? kept()
            : t("Approved. {tool} can make this change once, in the next 10 minutes.", { tool: name });
        else result = change.routine ? t("Declined. Nothing changed.") : t("Declined. {tool} was told no; nothing changed.", { tool: name });
        ondone?.();
      }
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }
</script>

<article class="card" class:compact={compact && !open} aria-labelledby={"ap-" + change.id}>
  <div class="top">
    <span class="pill"><Dot state="warn" />{t("Waiting for you")}</span>
    <span class="quiet">
      {t("{tool} asked at {time}", { tool: name, time: clock(change.requested) })} ·
      {left ? tn(left, "it waits {n} more minute", "it waits {n} more minutes") : t("time is up")}
    </span>
  </div>
  <h2 id={"ap-" + change.id}>{change.stopped || sentence(shown)}</h2>
  {#if forWhom(change)}<p class="whom">{forWhom(change)}</p>{/if}
  {#if change.own}<p class="quiet">{yours()}</p>{/if}

  {#if change.stopped}
    <div class="buttons"><Button href={"#approvals/" + encodeURIComponent(change.id)}>{t("Review")}</Button></div>
  {:else if compact && !open}
    <div class="buttons"><Button onclick={() => ((open = true), load())}>{t("Review")}</Button></div>
  {:else}
    {#if read.length || why || detail?.steps?.length}
      <div class="boxes">
        {#each read.slice(0, SHOWN) as r, i (i)}
          <div class="box"><span class="label">{t("{field} now", { field: r.field })}</span><span class="value">{r.before || t("nothing")}</span></div>
          <div class="box"><span class="label">{t("After the change")}</span><span class="value">{r.after || t("nothing")}</span></div>
        {/each}
        {#each (detail?.steps || []).slice(0, SHOWN) as s, i (i)}
          <div class="box"><span class="label">{detail?.task ? t("Step {n}", { n: i + 1 }) : t("Change {n}", { n: i + 1 })}</span><span class="value">{s.summary}</span></div>
        {/each}
        {#if why}<div class="box"><span class="label">{change.routine ? t("Why the routine asked") : t("Why your AI tool asked")}</span><span class="why">{why}</span></div>{/if}
      </div>
    {/if}
    <ChangeFields rows={fields.sent} />
    {#if read.length > SHOWN || (detail?.steps?.length || 0) > SHOWN}
      <a class="quiet" href={"#approvals/" + encodeURIComponent(change.id)}>{tn(Math.max(read.length, detail?.steps?.length || 0) - SHOWN, "and {n} more", "and {n} more")}</a>
    {/if}
    {#each warnings as w (w)}<p>{w}</p>{/each}
    {#if undo}
      <p class="quiet">{detail?.preview?.undo === "yes" ? t("Can be undone: {undo}", { undo }) : undo}</p>
    {/if}

    {#if result}
      <p role="status" class="result">{result}</p>
    {:else if declining}
      <label class="reason">
        <span>{t("Why not? Your AI tool reads this. You can leave it empty.")}</span>
        <textarea class="in" rows="3" maxlength="500" bind:value={reason} placeholder={t("For example: not this person, the other one.")}></textarea>
      </label>
      <div class="buttons">
        <Button disabled={busy} onclick={() => choose("reject")}>{t("Decline")}</Button>
        <Button kind="quiet" onclick={() => ((declining = false), (reason = ""))}>{t("Keep it waiting")}</Button>
      </div>
    {:else}
      <div class="buttons">
        <Button kind="primary" disabled={busy || !left} onclick={() => choose("approve")}>{t("Approve")}</Button>
        <Button disabled={busy || !left} onclick={() => (declining = true)}>{t("Decline")}</Button>
        {#if !approvalsOnly()}<Button kind="quiet" href={"#approvals/" + encodeURIComponent(change.id)}>{t("See the details")}</Button>{/if}
      </div>
    {/if}
  {/if}
</article>

<style>
  .card{display:flex;flex-direction:column;gap:10px;margin:0 calc(-1 * var(--gut));padding:14px var(--gut);background:var(--wa-w)}
  .card.compact{gap:6px;padding-block:10px}
  .top{display:flex;flex-wrap:wrap;align-items:baseline;gap:3px 12px}
  .pill{display:inline-flex;align-items:baseline;gap:7px;color:var(--wa);font-weight:500}
  .quiet{color:var(--t2);font-size:var(--f-2)}
  h2{font-size:var(--f-t);font-weight:600}
  .whom{font-weight:500;overflow-wrap:anywhere}
  .boxes{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(220px,100%),1fr));gap:10px 24px}
  .box{display:flex;flex-direction:column;gap:1px;min-width:0}
  .label{color:var(--t3);font-size:var(--f-2)}
  .value{font-weight:500;overflow-wrap:anywhere}
  .why{overflow-wrap:anywhere}
  .reason{display:flex;flex-direction:column;gap:4px;max-width:560px}
  .result{font-weight:500}
</style>
