<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // One change that waits for a person's OK: what it does, the values now and after, why it was
  // asked for, and Approve or Decline. Compact, it shows one line and a Review button.
  import { approvalsOnly } from "../lib/target.svelte";
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { decide, forWhom, minutesLeft, sentence, who, type Approval, type ApprovalDetail } from "../lib/approvals";
  import { t, tn, locale } from "../lib/i18n";
  import { split } from "../places/tasks";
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
    if (!compact) load();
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
  const undo = $derived(detail?.preview?.undo_how || "");

  async function choose(choice: "approve" | "reject") {
    busy = true;
    try {
      const [r] = await decide([change.id], choice, choice === "reject" ? reason : "");
      if (r && !r.error) {
        if (choice === "approve")
          result = change.routine
            ? t("Approved. The routine goes ahead now.")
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
    <span class="pill"><span class="dot" aria-hidden="true"></span>{t("Waiting for you")}</span>
    <span class="quiet">
      {t("{tool} asked at {time}", { tool: name, time: clock(change.requested) })} ·
      {left ? tn(left, "it waits {n} more minute", "it waits {n} more minutes") : t("time is up")}
    </span>
  </div>
  <h2 id={"ap-" + change.id}>{sentence(shown)}</h2>
  {#if forWhom(change)}<p class="whom">{forWhom(change)}</p>{/if}

  {#if compact && !open}
    <div class="buttons"><button type="button" class="second" onclick={() => ((open = true), load())}>{t("Review")}</button></div>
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
    {#if undo}
      <p class="quiet">{detail?.preview?.undo === "yes" ? t("Can be undone: {undo}", { undo }) : undo}</p>
    {/if}

    {#if result}
      <p role="status" class="result">{result}</p>
    {:else if declining}
      <label class="reason">
        <span>{t("Why not? Your AI tool reads this. You can leave it empty.")}</span>
        <textarea rows="3" maxlength="500" bind:value={reason} placeholder={t("For example: not this person, the other one.")}></textarea>
      </label>
      <div class="buttons">
        <button type="button" class="second big" disabled={busy} onclick={() => choose("reject")}>{t("Decline")}</button>
        <button type="button" class="link" onclick={() => ((declining = false), (reason = ""))}>{t("Keep it waiting")}</button>
      </div>
    {:else}
      <div class="buttons">
        <button type="button" class="first big" disabled={busy || !left} onclick={() => choose("approve")}>{t("Approve")}</button>
        <button type="button" class="second big" disabled={busy || !left} onclick={() => (declining = true)}>{t("Decline")}</button>
        {#if !approvalsOnly()}<a class="link" href={"#approvals/" + encodeURIComponent(change.id)}>{t("See the details")}</a>{/if}
      </div>
    {/if}
  {/if}
</article>

<style>
  .card{display:flex;flex-direction:column;gap:16px;padding:24px;background:var(--surface);border:1px solid var(--border-strong);border-radius:18px}
  .card.compact{gap:10px;padding:18px 24px}
  .top{display:flex;flex-wrap:wrap;align-items:center;gap:8px 14px}
  .pill{display:inline-flex;align-items:center;gap:8px;height:30px;padding:0 12px;border-radius:15px;background:var(--surface-2);font-size:14px;font-weight:500}
  .dot{width:8px;height:8px;border-radius:50%;background:var(--warn)}
  .quiet{font-size:14px;color:var(--text-2)}
  h2{margin:0;font-size:21px;font-weight:600}
  .compact h2{font-size:18px}
  .whom{margin:0;font-size:17px;font-weight:600;overflow-wrap:anywhere}
  .boxes{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:10px}
  .box{padding:14px 16px;background:var(--ground);border-radius:12px;display:flex;flex-direction:column;gap:4px;min-width:0}
  .label{font-size:13px;color:var(--text-2)}
  .value{font-size:17px;font-weight:600;overflow-wrap:anywhere}
  .why{font-size:15px;overflow-wrap:anywhere}
  .buttons{display:flex;gap:12px;flex-wrap:wrap;align-items:center}
  button{font:inherit;cursor:pointer;border-radius:14px}
  button:disabled{opacity:.5;cursor:default}
  .big{height:56px;padding:0 28px;font-size:17px}
  .first{border:0;background:var(--primary);color:var(--on-primary);font-weight:600}
  .second{border:1px solid var(--border-strong);background:transparent;color:var(--text);font-weight:500;min-height:42px;padding:0 16px;font-size:15px;border-radius:10px}
  .second.big{border-radius:14px;padding:0 26px;font-size:17px}
  .link{display:inline-flex;align-items:center;min-height:44px;padding:0 8px;border:0;background:none;color:var(--text-2);font-size:15px}
  .reason{display:flex;flex-direction:column;gap:6px;font-size:15px}
  textarea{font:inherit;padding:10px 12px;border:1px solid var(--border-strong);border-radius:10px;background:var(--ground);color:var(--text)}
  .result{margin:0;font-size:16px;font-weight:500}
</style>
